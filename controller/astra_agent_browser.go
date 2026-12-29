package controller

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/badhope/astra/common"
)

const astraAgentBrowserDefaultURL = "http://127.0.0.1:8093/action"

func astraAgentBrowserBaseURL() string {
	if u := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_BROWSER_URL")); u != "" {
		return u
	}
	return astraAgentBrowserDefaultURL
}

func astraAgentBrowserSanitizeSession(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "default"
	}
	if len(s) > 24 {
		s = s[:24]
	}
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return "default"
	}
	return string(out)
}

type astraAgentBrowserResponse struct {
	OK            bool   `json:"ok"`
	Text          string `json:"text"`
	ScreenshotB64 string `json:"screenshot_b64"`
	Error         string `json:"error"`
}

// astraAgentBrowserAction 通过本机受控浏览器服务执行真实浏览操作（对标 ZCode browser-use）：
// 支持 open / snapshot / click / fill / scroll / screenshot / close；浏览器服务负责公网 URL 校验与请求拦截，
// 沙箱本身仍保持无外网。截图会直接保存为任务产物。
func astraAgentBrowserAction(ctx context.Context, taskId int, action, inputStr string, step int) (string, []astraAgentArtifact, error) {
	action = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(action)), "browser_")
	args, raw := astraAgentWorkspaceArgs(inputStr)
	session := astraAgentBrowserSanitizeSession(astraAgentArgString(args, "", "session", "tab", "page"))
	payload := map[string]any{"action": action, "task_id": taskId, "session": session}
	switch action {
	case "open":
		u := strings.TrimSpace(astraAgentArgString(args, raw, "url", "href"))
		if u == "" {
			return "", nil, fmt.Errorf("browser_open 需要 url 参数")
		}
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			u = "https://" + u
		}
		parsed, perr := url.Parse(u)
		if perr != nil {
			return "", nil, fmt.Errorf("网址无效，只支持 http/https")
		}
		if verr := astraValidateFetchURL(ctx, parsed); verr != nil {
			return "", nil, verr
		}
		payload["url"] = u
	case "snapshot":
	case "click":
		ref := astraAgentArgString(args, raw, "ref", "selector", "id")
		if ref == "" {
			return "", nil, fmt.Errorf("browser_click 需要 ref 参数（来自 browser_open/snapshot 返回的编号，如 \"3\"）")
		}
		payload["ref"] = ref
	case "fill":
		ref := astraAgentArgString(args, raw, "ref", "selector", "id")
		if ref == "" {
			return "", nil, fmt.Errorf("browser_fill 需要 ref 参数（来自快照中的输入框编号）")
		}
		text := astraAgentArgString(args, "", "text", "value")
		payload["ref"] = ref
		payload["text"] = text
		payload["submit"] = astraAgentArgBool(args, false, "submit", "enter")
	case "scroll":
		dir := strings.ToLower(astraAgentArgString(args, raw, "direction", "dir", "to"))
		if dir == "" {
			dir = "down"
		}
		payload["direction"] = dir
		payload["pages"] = astraAgentArgInt(args, 1, 1, 3, "pages", "times")
	case "screenshot":
		payload["full_page"] = astraAgentArgBool(args, false, "full_page", "full")
	case "close":
	default:
		return "", nil, fmt.Errorf("不支持的浏览器动作：%s", action)
	}
	body, _ := json.Marshal(payload)
	reqCtx, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, astraAgentBrowserBaseURL(), bytes.NewReader(body))
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 58 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", nil, fmt.Errorf("浏览器服务不可用：%v", err)
	}
	defer resp.Body.Close()
	rawResp, readErr := io.ReadAll(io.LimitReader(resp.Body, 24<<20))
	if readErr != nil {
		return "", nil, fmt.Errorf("读取浏览器响应失败：%v", readErr)
	}
	var br astraAgentBrowserResponse
	if err := json.Unmarshal(rawResp, &br); err != nil {
		return "", nil, fmt.Errorf("浏览器服务返回异常（HTTP %d）", resp.StatusCode)
	}
	if !br.OK {
		msg := strings.TrimSpace(br.Error)
		if msg == "" {
			msg = fmt.Sprintf("浏览器操作失败（HTTP %d）", resp.StatusCode)
		}
		return "", nil, fmt.Errorf("%s", msg)
	}
	out := strings.TrimSpace(br.Text)
	var arts []astraAgentArtifact
	if strings.TrimSpace(br.ScreenshotB64) != "" {
		data, derr := base64.StdEncoding.DecodeString(br.ScreenshotB64)
		if derr != nil {
			return "", nil, fmt.Errorf("浏览器截图数据无效：%v", derr)
		}
		name := fmt.Sprintf("browser-%s-%d.png", session, step)
		a, aerr := astraAgentSaveArtifact(taskId, name, data)
		if aerr != nil {
			out += "\n[截图保存失败：" + aerr.Error() + "]"
		} else {
			a.Step = step
			arts = append(arts, a)
			out += fmt.Sprintf("\n[已保存产物：%s（%s）]", a.Name, astraAgentFriendlySize(int64(len(data))))
		}
	}
	if !utf8.ValidString(out) {
		out = strings.ToValidUTF8(out, "")
	}
	if out == "" {
		out = "（浏览器操作完成，页面无文本输出）"
	}
	return astraTruncate(out, 7000), arts, nil
}
