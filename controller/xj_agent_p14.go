package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// P14：公平调度权重、Worker 心跳注册、审查门禁提交状态回写与生产治理告警。

const (
	xjAgentQueueWeightInteractive = 30
	xjAgentQueueWeightFix         = 20
	xjAgentQueueWeightCI          = 20
	xjAgentQueueWeightReview      = 15
	xjAgentQueueWeightMCP         = 15
	xjAgentQueueWeightWebhook     = 10
	xjAgentQueueWeightSchedule    = 1
	xjAgentGateContext            = "xingji/review"
)

// xjAgentHeartbeatWorker 刷新当前 Worker 心跳；数据库错误只记录日志，不影响调度循环。
func xjAgentHeartbeatWorker(now int64) {
	if xjAgentWorkerID == "" {
		return
	}
	host, _ := os.Hostname()
	if strings.TrimSpace(host) == "" {
		host = "unknown"
	}
	if err := model.HeartbeatXjAgentWorker(xjAgentWorkerID, host, os.Getpid(), now); err != nil {
		common.SysError("xj agent worker heartbeat failed: " + err.Error())
	}
}

// xjAgentQueueAlertSeconds 可配置的排队超时告警阈值（环境变量 XJ_AGENT_QUEUE_ALERT_SECONDS，默认 120 秒，合法范围 5–86400）。
func xjAgentQueueAlertSeconds() int64 {
	const def = int64(120)
	raw := strings.TrimSpace(os.Getenv("XJ_AGENT_QUEUE_ALERT_SECONDS"))
	if raw == "" {
		return def
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 5 || v > 86400 {
		return def
	}
	return v
}

// xjAgentQueueAlerts 根据队列与 Worker 统计生成可执行的治理告警（前端/接口直接用）。
// 结构化告警项与通知通道共用 xjAgentQueueAlertItems（P16）。
func xjAgentQueueAlerts(stats *model.XjAgentQueueStats) []string {
	items := xjAgentQueueAlertItems(stats)
	alerts := make([]string, 0, len(items))
	for _, it := range items {
		alerts = append(alerts, it.Message)
	}
	return alerts
}

func xjAgentReviewGateStateForVerdict(verdict string) string {
	if strings.EqualFold(strings.TrimSpace(verdict), "block") {
		return "failure"
	}
	return "success"
}

// xjAgentReviewPostGateStatus 把审查门禁结果回写到 PR/MR 的源提交状态，供分支保护/合并检查读取。
func xjAgentReviewPostGateStatus(h *model.XjAgentGitHook, review *model.XjAgentReview) (*xjAgentP13RemotePR, error) {
	if h == nil || review == nil || review.Number <= 0 {
		return nil, errors.New("缺少仓库自动化配置或审查编号")
	}
	base := xjAgentReviewProviderBase(h)
	repo := strings.Trim(strings.TrimSpace(h.Repo), "/")
	if base == "" || repo == "" {
		return nil, errors.New("仓库或 API 地址为空")
	}
	pr, err := xjAgentP13FetchPRSource(h, review.Number)
	if err != nil {
		return nil, fmt.Errorf("读取 PR/MR 源提交失败：%v", err)
	}
	sha := strings.TrimSpace(pr.HeadSHA)
	if sha == "" {
		return nil, errors.New("PR/MR 未返回源提交 SHA")
	}
	findings := []xjAgentReviewFinding{}
	if strings.TrimSpace(review.FindingsJson) != "" {
		_ = json.Unmarshal([]byte(review.FindingsJson), &findings)
	}
	state := xjAgentReviewGateStateForVerdict(review.Verdict)
	desc := fmt.Sprintf("Xingji review: %s (%d findings)", strings.ToUpper(strings.TrimSpace(review.Verdict)), len(findings))
	if desc == "" {
		desc = "Xingji review completed"
	}
	desc = xjAgentTruncateRunes(desc, 140)
	switch h.Provider {
	case "github":
		if mode, ok := xjAgentNormalizeGateMode(h.GateMode); ok && mode == "check_run" {
			if err := xjAgentReviewPostGitHubCheckRun(h, review, findings, state, desc, pr); err == nil {
				return pr, nil
			} else {
				common.SysError("GitHub Check Run 回写失败，回退 Commit Status：" + err.Error())
			}
		}
		token, err := xjAgentGitHubAuthToken(h)
		if err != nil {
			return nil, err
		}
		endpoint := fmt.Sprintf("%s/repos/%s/statuses/%s", base, repo, url.PathEscape(sha))
		payload := map[string]any{"state": state, "context": xjAgentGateContext, "description": desc}
		if link := xjAgentReviewGateTargetURL(h, repo, review.Number); link != "" {
			payload["target_url"] = link
		}
		headers := map[string]string{
			"Authorization":        "Bearer " + token,
			"Accept":               "application/vnd.github+json",
			"X-GitHub-Api-Version": "2022-11-28",
		}
		if err := xjAgentReviewPostJSON(http.MethodPost, endpoint, headers, payload); err != nil {
			return nil, fmt.Errorf("GitHub 提交状态回写失败：%v", err)
		}
		return pr, nil
	case "gitlab":
		glState := "success"
		if state == "failure" {
			glState = "failed"
		}
		endpoint := fmt.Sprintf("%s/api/v4/projects/%s/statuses/%s", base, url.PathEscape(repo), url.PathEscape(sha))
		payload := map[string]any{"state": glState, "name": xjAgentGateContext, "description": desc}
		if strings.TrimSpace(h.APIBase) == "" {
			payload["target_url"] = fmt.Sprintf("https://gitlab.com/%s/-/merge_requests/%d", repo, review.Number)
		}
		if err := xjAgentReviewPostJSON(http.MethodPost, endpoint, map[string]string{"PRIVATE-TOKEN": h.AccessToken}, payload); err != nil {
			return nil, fmt.Errorf("GitLab 提交状态回写失败：%v", err)
		}
		return pr, nil
	default:
		return nil, fmt.Errorf("%s 暂不支持提交状态回写", h.Provider)
	}
}
