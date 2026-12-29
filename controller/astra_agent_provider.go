package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/badhope/astra/model"
)

type astraProviderConfigDTO struct {
	BaseURL string   `json:"base_url"`
	Model   string   `json:"model"`
	Models  []string `json:"models"`
	HasKey  bool     `json:"has_key"`
	KeyHint string   `json:"key_hint"`
	OK      bool     `json:"ok"`
}

// astraProviderNormalizeBase 规范化用户填写的中转地址，兼容只填域名或填到 /chat/completions 的情况。
func astraProviderNormalizeBase(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("请填写接口地址（Base URL）")
	}
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", errors.New("接口地址格式不正确")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return "", errors.New("接口地址不能指向本机或内网")
	}
	p := strings.TrimRight(u.Path, "/")
	p = strings.TrimSuffix(p, "/chat/completions")
	p = strings.TrimSuffix(p, "/models")
	if p == "" {
		p = "/v1"
	}
	u.Path = p
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/"), nil
}

func astraProviderHTTPClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, ip := range ips {
				a := ip.IP
				if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a.IsUnspecified() {
					return nil, fmt.Errorf("接口地址不能指向内网或本机")
				}
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("无法解析接口地址")
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 180 * time.Second,
		IdleConnTimeout:       60 * time.Second,
	}
	return &http.Client{Transport: tr, Timeout: timeout}
}

func astraProviderLoadConfig(userId int) (base string, apiKey string, cfg *model.AstraAgentProvider, err error) {
	p, e := model.GetAstraAgentProvider(userId)
	if e != nil || p == nil {
		return "", "", nil, errors.New("还没有配置模型接入，请先填写接口地址和 API Key")
	}
	key, e := model.DecryptAstraAgentProviderField(p.APIKeyEnc)
	if e != nil || strings.TrimSpace(key) == "" {
		return "", "", nil, errors.New("API Key 无法读取，请重新填写")
	}
	return strings.TrimRight(p.BaseURL, "/"), key, p, nil
}

func astraProviderFetchModels(base, apiKey string) ([]string, error) {
	req, err := http.NewRequest(http.MethodGet, base+"/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Accept", "application/json")
	client := astraProviderHTTPClient(30 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接失败：%v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("读取模型列表失败：%v", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("上游返回 HTTP %d：%s", resp.StatusCode, astraTruncate(strings.TrimSpace(string(raw)), 240))
	}
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Models []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, errors.New("上游返回的模型列表格式无法识别")
	}
	seen := map[string]bool{}
	out := make([]string, 0)
	for _, m := range parsed.Data {
		id := strings.TrimSpace(m.ID)
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, m := range parsed.Models {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			id = strings.TrimSpace(m.Name)
		}
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("连接成功，但上游没有返回任何可用模型")
	}
	sort.Strings(out)
	return out, nil
}

func astraProviderKeyHint(key string) string {
	k := strings.TrimSpace(key)
	if len(k) <= 4 {
		return "****"
	}
	return "****" + k[len(k)-4:]
}

func astraProviderDTO(p *model.AstraAgentProvider, key string, models []string) astraProviderConfigDTO {
	d := astraProviderConfigDTO{Models: models, OK: true}
	if d.Models == nil {
		d.Models = []string{}
	}
	if p != nil {
		d.BaseURL = p.BaseURL
		d.Model = p.Model
		d.HasKey = strings.TrimSpace(key) != ""
		if d.HasKey {
			d.KeyHint = astraProviderKeyHint(key)
		}
	}
	return d
}

// AstraAgentGetProvider 读取当前用户自己的模型接入配置（不返回明文密钥）。
func AstraAgentGetProvider(c *gin.Context) {
	userId := c.GetInt("id")
	p, err := model.GetAstraAgentProvider(userId)
	if err != nil || p == nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": astraProviderDTO(nil, "", nil)})
		return
	}
	key, _ := model.DecryptAstraAgentProviderField(p.APIKeyEnc)
	var models []string
	_ = json.Unmarshal([]byte(p.ModelsJson), &models)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraProviderDTO(p, key, models)})
}

// AstraAgentSaveProvider 保存接口地址/API Key 并立即识别可用模型；key 留空表示沿用已保存的密钥。
func AstraAgentSaveProvider(c *gin.Context) {
	userId := c.GetInt("id")
	var req struct {
		BaseURL string `json:"base_url"`
		APIKey  string `json:"api_key"`
		Model   string `json:"model"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	base, err := astraProviderNormalizeBase(req.BaseURL)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	var existing *model.AstraAgentProvider
	if old, e := model.GetAstraAgentProvider(userId); e == nil {
		existing = old
	}
	apiKey := strings.TrimSpace(req.APIKey)
	if apiKey == "" && existing != nil {
		apiKey, _ = model.DecryptAstraAgentProviderField(existing.APIKeyEnc)
	}
	if apiKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请填写中转站提供的 API Key"})
		return
	}
	if len(apiKey) > 512 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "API Key 过长"})
		return
	}
	models, err := astraProviderFetchModels(base, apiKey)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"success": false, "message": "识别模型失败：" + err.Error()})
		return
	}
	enc, err := model.EncryptAstraAgentProviderField(apiKey)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存密钥失败"})
		return
	}
	chosen := strings.TrimSpace(req.Model)
	if chosen == "" && existing != nil {
		chosen = strings.TrimSpace(existing.Model)
	}
	found := false
	if chosen != "" {
		for _, m := range models {
			if m == chosen {
				found = true
				break
			}
		}
	}
	if !found {
		chosen = models[0]
	}
	mj, _ := json.Marshal(models)
	p := &model.AstraAgentProvider{UserId: userId, BaseURL: base, APIKeyEnc: enc, Model: chosen, ModelsJson: string(mj)}
	if err := model.SaveAstraAgentProvider(p); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存配置失败：" + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraProviderDTO(p, apiKey, models)})
}

// AstraAgentSetProviderModel 保存用户从识别结果中选择的默认模型。
func AstraAgentSetProviderModel(c *gin.Context) {
	userId := c.GetInt("id")
	var req struct {
		Model string `json:"model"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	p, err := model.GetAstraAgentProvider(userId)
	if err != nil || p == nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请先配置模型接入"})
		return
	}
	chosen := strings.TrimSpace(req.Model)
	if chosen == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请选择模型"})
		return
	}
	var models []string
	_ = json.Unmarshal([]byte(p.ModelsJson), &models)
	ok := false
	for _, m := range models {
		if m == chosen {
			ok = true
			break
		}
	}
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "该模型不在已识别的模型列表中，请重新识别"})
		return
	}
	p.Model = chosen
	if err := model.SaveAstraAgentProvider(p); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存失败"})
		return
	}
	key, _ := model.DecryptAstraAgentProviderField(p.APIKeyEnc)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraProviderDTO(p, key, models)})
}

// AstraAgentDeleteProvider 清除当前用户自己的接入配置。
func AstraAgentDeleteProvider(c *gin.Context) {
	userId := c.GetInt("id")
	_ = model.DeleteAstraAgentProvider(userId)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraProviderDTO(nil, "", nil)})
}

// AstraAgentProviderChat 用用户自己配置的中转 Key 代理纯聊天（流式原样转发）。
func AstraAgentProviderChat(c *gin.Context) {
	userId := c.GetInt("id")
	base, apiKey, p, err := astraProviderLoadConfig(userId)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 4<<20))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求读取失败"})
		return
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式不正确"})
		return
	}
	delete(payload, "group")
	if m, _ := payload["model"].(string); strings.TrimSpace(m) == "" {
		payload["model"] = p.Model
	}
	if strings.TrimSpace(p.Model) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "还没有选择模型，请先在模型接入中识别并选择模型"})
		return
	}
	out, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, base+"/chat/completions", bytes.NewReader(out))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "构造请求失败"})
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream, application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)
	client := astraProviderHTTPClient(0)
	resp, err := client.Do(req)
	if err != nil {
		if c.Request.Context().Err() != nil {
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"success": false, "message": "连接中转接口失败：" + err.Error()})
		return
	}
	defer resp.Body.Close()
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/json"
	}
	c.Header("Content-Type", ct)
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	c.Status(resp.StatusCode)
	flusher, _ := c.Writer.(http.Flusher)
	buf := make([]byte, 32*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := c.Writer.Write(buf[:n]); werr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if rerr != nil {
			return
		}
	}
}

// astraAgentPostProviderChat 供 Agent Worker 直接调用用户自己的中转（支持真流式，带工具定义）。
func astraAgentPostProviderChat(ctx context.Context, baseURL, apiKey, modelName string, messages []map[string]any, tools []map[string]any) ([]byte, int, error) {
	meta := astraAgentModelStreamMetaFromContext(ctx)
	includeUsage := true
	for {
		body := map[string]any{"model": modelName, "messages": messages, "stream": meta != nil}
		if meta != nil && includeUsage {
			body["stream_options"] = map[string]any{"include_usage": true}
		}
		if len(tools) > 0 {
			body["tools"] = tools
		}
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, fmt.Errorf("请求编码失败：%w", err)
		}
		callCtx, cancel := context.WithTimeout(ctx, time.Duration(astraAgentModelTimeoutSecs)*time.Second)
		req, err := http.NewRequestWithContext(callCtx, http.MethodPost, strings.TrimRight(baseURL, "/")+"/chat/completions", bytes.NewReader(b))
		if err != nil {
			cancel()
			return nil, 0, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+apiKey)
		client := astraProviderHTTPClient(0)
		if meta != nil {
			raw, status, err := astraAgentStreamingChatHTTP(client, req, meta, modelName)
			cancel()
			if err != nil {
				return nil, status, err
			}
			if includeUsage && status != http.StatusOK && (status == http.StatusBadRequest || status == http.StatusUnprocessableEntity) &&
				strings.Contains(strings.ToLower(string(raw)), "stream_options") {
				includeUsage = false
				continue
			}
			return raw, status, nil
		}
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			return nil, 0, fmt.Errorf("连接用户配置的中转接口失败：%v", err)
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
		_ = resp.Body.Close()
		cancel()
		if readErr != nil {
			return nil, resp.StatusCode, fmt.Errorf("读取模型响应失败：%w", readErr)
		}
		if len(raw) > 4<<20 {
			return nil, resp.StatusCode, fmt.Errorf("模型响应过大")
		}
		return raw, resp.StatusCode, nil
	}
}

// astraAgentCallProviderModel 用用户自己的中转凭证执行一步 Agent 模型调用（含不支持 tools 时的回退）。
func astraAgentCallProviderModel(ctx context.Context, baseURL, apiKey, modelName, mode string, messages []map[string]any) (*astraAgentModelResponse, error) {
	mode, ok := astraAgentNormalizePermissionMode(mode)
	if !ok {
		return nil, fmt.Errorf("权限模式无效：%s", mode)
	}
	tools := astraAgentToolDefinitionsForMode(mode)
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if err := astraAgentRetryBackoff(ctx, attempt); err != nil {
			return nil, err
		}
		raw, status, err := astraAgentPostProviderChat(ctx, baseURL, apiKey, modelName, messages, tools)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil || !astraAgentRetryableError(err) {
				return nil, err
			}
			continue
		}
		if status != http.StatusOK {
			msg := astraTruncate(strings.TrimSpace(string(raw)), 300)
			lower := strings.ToLower(msg)
			toolsUnsupported := len(tools) > 0 && (status == http.StatusBadRequest || status == http.StatusUnprocessableEntity) &&
				(strings.Contains(lower, "tool") || strings.Contains(lower, "function") || strings.Contains(lower, "parameter") ||
					strings.Contains(msg, "工具") || strings.Contains(msg, "函数") || strings.Contains(msg, "参数"))
			if toolsUnsupported {
				raw, status, err = astraAgentPostProviderChat(ctx, baseURL, apiKey, modelName, messages, nil)
				if err != nil {
					lastErr = err
					if ctx.Err() != nil || !astraAgentRetryableError(err) {
						return nil, err
					}
					continue
				}
				if status == http.StatusOK {
					if resp, perr := astraAgentParseModelResponse(raw); perr == nil {
						return resp, nil
					} else {
						lastErr = perr
						continue
					}
				}
				msg = astraTruncate(strings.TrimSpace(string(raw)), 300)
			}
			callErr := fmt.Errorf("模型调用失败（HTTP %d）：%s", status, msg)
			lastErr = callErr
			if !astraAgentRetryableStatus(status, msg) {
				return nil, callErr
			}
			continue
		}
		resp, perr := astraAgentParseModelResponse(raw)
		if perr != nil {
			lastErr = perr
			continue
		}
		return resp, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("模型调用失败")
	}
	return nil, fmt.Errorf("%v（已自动重试 3 次）", lastErr)
}
