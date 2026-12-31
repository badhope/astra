package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func astraAgentParseModelResponse(raw []byte) (*astraAgentModelResponse, error) {
	var j struct {
		Choices []struct {
			Message struct {
				Content          any    `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				Reasoning        string `json:"reasoning"`
				ToolCalls        []struct {
					Id       string `json:"id"`
					Type     string `json:"type"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
				FunctionCall *struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function_call"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Usage struct {
			PromptTokens        int `json:"prompt_tokens"`
			CompletionTokens    int `json:"completion_tokens"`
			PromptTokensDetails struct {
				CachedTokens int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
			PromptCacheHitTokens int `json:"prompt_cache_hit_tokens"`
			CacheReadInputTokens int `json:"cache_read_input_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &j); err != nil {
		return nil, fmt.Errorf("模型返回无法解析")
	}
	if j.Error != nil && j.Error.Message != "" {
		return nil, fmt.Errorf("%s", j.Error.Message)
	}
	if len(j.Choices) == 0 {
		return nil, fmt.Errorf("模型返回为空")
	}
	msg := j.Choices[0].Message
	cached := j.Usage.PromptTokensDetails.CachedTokens
	if cached == 0 {
		cached = j.Usage.PromptCacheHitTokens
	}
	if cached == 0 {
		cached = j.Usage.CacheReadInputTokens
	}
	resp := &astraAgentModelResponse{
		Content:   astraAgentAnyText(msg.Content),
		Reasoning: msg.ReasoningContent,
		Usage: astraAgentUsage{
			PromptTokens:     j.Usage.PromptTokens,
			CompletionTokens: j.Usage.CompletionTokens,
			CachedTokens:     cached,
		},
	}
	if resp.Reasoning == "" {
		resp.Reasoning = msg.Reasoning
	}
	for i, tc := range msg.ToolCalls {
		name := strings.TrimSpace(tc.Function.Name)
		if name == "" {
			continue
		}
		id := strings.TrimSpace(tc.Id)
		if id == "" {
			id = fmt.Sprintf("call_%d", i+1)
		}
		resp.ToolCalls = append(resp.ToolCalls, astraAgentNativeToolCall{
			Id: id, Name: name, Arguments: tc.Function.Arguments,
		})
	}
	if msg.FunctionCall != nil && strings.TrimSpace(msg.FunctionCall.Name) != "" {
		resp.ToolCalls = append(resp.ToolCalls, astraAgentNativeToolCall{
			Id: "call_function_1", Name: msg.FunctionCall.Name, Arguments: msg.FunctionCall.Arguments,
		})
	}
	if len(resp.ToolCalls) == 0 && strings.TrimSpace(resp.Content) == "" && strings.TrimSpace(resp.Reasoning) == "" {
		return nil, fmt.Errorf("模型返回为空")
	}
	return resp, nil
}

func astraAgentStringArg(args map[string]any, keys ...string) string {
	for _, k := range keys {
		v, ok := args[k]
		if !ok || v == nil {
			continue
		}
		if s, ok := v.(string); ok {
			return s
		}
		return astraAgentInputString(v)
	}
	return ""
}

// astraAgentNativeToolToCall 把原生 tool_calls 参数转换成内部统一工具调用结构；错误会反馈给模型重试。
func astraAgentNativeToolToCall(nc astraAgentNativeToolCall) (*astraAgentToolCall, error) {
	name := strings.ToLower(strings.TrimSpace(nc.Name))
	args := map[string]any{}
	rawArgs := strings.TrimSpace(nc.Arguments)
	if rawArgs != "" {
		if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
			return nil, fmt.Errorf("工具 %s 参数不是合法 JSON：%v", name, err)
		}
	}
	tc := &astraAgentToolCall{Action: name}
	switch name {
	case "web_search":
		tc.Input = astraAgentStringArg(args, "query", "q", "input")
		if strings.TrimSpace(astraAgentInputString(tc.Input)) == "" {
			return nil, fmt.Errorf("web_search 需要 query 参数")
		}
	case "fetch_url":
		tc.Input = astraAgentStringArg(args, "url", "input")
		if strings.TrimSpace(astraAgentInputString(tc.Input)) == "" {
			return nil, fmt.Errorf("fetch_url 需要 url 参数")
		}
	case "run_python":
		tc.Input = astraAgentStringArg(args, "code", "input")
		if strings.TrimSpace(astraAgentInputString(tc.Input)) == "" {
			return nil, fmt.Errorf("run_python 需要 code 参数")
		}
	case "run_command":
		tc.Input = astraAgentStringArg(args, "command", "cmd", "input")
		if strings.TrimSpace(astraAgentInputString(tc.Input)) == "" {
			return nil, fmt.Errorf("run_command 需要 command 参数")
		}
	case "list_files":
		b, _ := json.Marshal(args)
		tc.Input = string(b)
	case "repo_map":
		b, _ := json.Marshal(args)
		tc.Input = string(b)
	case "find_symbol", "find_references":
		if strings.TrimSpace(astraAgentStringArg(args, "query", "symbol", "name", "q")) == "" {
			return nil, fmt.Errorf("%s 需要 query 参数", name)
		}
		b, _ := json.Marshal(args)
		tc.Input = string(b)
	case "remember_project":
		b, _ := json.Marshal(args)
		tc.Input = string(b)
	case "read_file":
		if strings.TrimSpace(astraAgentStringArg(args, "path", "file", "filename")) == "" {
			return nil, fmt.Errorf("read_file 需要 path 参数")
		}
		b, _ := json.Marshal(args)
		tc.Input = string(b)
	case "search_files":
		if strings.TrimSpace(astraAgentStringArg(args, "query", "pattern", "q")) == "" {
			return nil, fmt.Errorf("search_files 需要 query 参数")
		}
		b, _ := json.Marshal(args)
		tc.Input = string(b)
	case "write_file":
		tc.Name = astraAgentStringArg(args, "name", "filename")
		tc.Content = astraAgentStringArg(args, "content", "text")
		b, _ := json.Marshal(args)
		tc.Input = string(b)
		if strings.TrimSpace(tc.Name) == "" {
			return nil, fmt.Errorf("write_file 需要 name 参数")
		}
	case "load_skill":
		tc.Input = astraAgentStringArg(args, "name", "skill", "input")
		if strings.TrimSpace(astraAgentInputString(tc.Input)) == "" {
			return nil, fmt.Errorf("load_skill 需要 name 参数")
		}
	case "read_skill_file":
		if strings.TrimSpace(astraAgentStringArg(args, "name", "skill")) == "" || strings.TrimSpace(astraAgentStringArg(args, "path", "file")) == "" {
			return nil, fmt.Errorf("read_skill_file 需要 name 和 path 参数")
		}
		b, _ := json.Marshal(map[string]any{"name": astraAgentStringArg(args, "name", "skill"), "path": astraAgentStringArg(args, "path", "file")})
		tc.Input = string(b)
	case "spawn_subagent":
		if task := astraAgentStringArg(args, "task", "prompt", "input"); task != "" {
			b, _ := json.Marshal(args)
			tc.Input = string(b)
		}
		if strings.TrimSpace(astraAgentInputString(tc.Input)) == "" {
			return nil, fmt.Errorf("spawn_subagent 需要 task 参数")
		}
	case "finish":
		tc.Input = astraAgentStringArg(args, "answer", "input", "result", "content")
		if strings.TrimSpace(astraAgentInputString(tc.Input)) == "" {
			return nil, fmt.Errorf("finish 需要 answer 参数")
		}
	default:
		// MCP 动态工具：沿用通用 JSON 参数透传，交给统一执行入口按工具名分发。
		if _, ok := astraAgentToolSpecByName(name); ok {
			b, _ := json.Marshal(args)
			tc.Input = string(b)
			return tc, nil
		}
		return nil, fmt.Errorf("未知工具：%s", name)
	}
	return tc, nil
}

// astraAgentRetryableStatus 判断模型上游错误是否属于可自动重试的瞬时故障（网络抖动、限流、上游 5xx）。
// 鉴权失败、余额不足、参数错误等确定性错误不重试，避免无意义消耗。
func astraAgentRetryableStatus(status int, msg string) bool {
	switch status {
	case http.StatusRequestTimeout, http.StatusConflict, http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	lower := strings.ToLower(msg)
	for _, k := range []string{"timeout", "timed out", "connection reset", "connection refused", "unexpected eof", "temporarily unavailable", "overloaded", "rate limit", "too many requests", "bad gateway", "service unavailable", "gateway timeout", "超时", "上游繁忙", "负载已饱和"} {
		if strings.Contains(lower, k) {
			return true
		}
	}
	return false
}

// astraAgentModelFallbackAllowed 判断模型调用错误是否值得自动切换其他模型重试：
// 上游 5xx/超时/模型不可用可以切；用户余额、任务金额上限、令牌无效等确定性错误切模型也没有意义。
func astraAgentModelFallbackAllowed(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	lower := strings.ToLower(err.Error())
	for _, k := range []string{
		"token quota is not enough", "insufficient_quota", "insufficient quota",
		"余额不足", "点数不足", "额度不足", "已达到单任务金额上限",
		"invalid token", "invalid_api_key", "invalid api key", "令牌无效", "令牌不正确", "令牌已被禁用", "未提供令牌",
	} {
		if strings.Contains(lower, k) {
			return false
		}
	}
	return true
}

func astraAgentRetryableError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	lower := strings.ToLower(err.Error())
	for _, k := range []string{"timeout", "timed out", "connection reset", "connection refused", "unexpected eof", "temporary", "i/o timeout", "eof", "超时"} {
		if strings.Contains(lower, k) {
			return true
		}
	}
	return false
}

func astraAgentRetryBackoff(ctx context.Context, attempt int) error {
	if attempt <= 0 {
		return nil
	}
	d := time.Duration(700*(1<<(attempt-1))) * time.Millisecond
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// astraAgentLoopGuard 检测连续重复工具调用与连续工具错误，及时注入纠错提示或中止死循环。
type astraAgentLoopGuard struct {
	lastSig           string
	repeat            int
	consecutiveErrors int
}

func astraAgentNormalizeSigText(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 600 {
		s = s[:600]
	}
	return s
}

func astraAgentOutputHash(s string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return strconv.FormatUint(h.Sum64(), 16)
}

func astraAgentStepSignature(action, input, output string) string {
	return strings.ToLower(strings.TrimSpace(action)) + "|" + astraAgentNormalizeSigText(input) + "|" + astraAgentOutputHash(strings.TrimSpace(output))
}

// Observe 返回 (纠错提示, 是否中止, 中止原因)。
func (g *astraAgentLoopGuard) Observe(action, input, output string, isErr bool) (string, bool, string) {
	if g == nil || action == "finish" {
		return "", false, ""
	}
	sig := astraAgentStepSignature(action, input, output)
	if sig == g.lastSig {
		g.repeat++
	} else {
		g.lastSig = sig
		g.repeat = 1
	}
	if isErr {
		g.consecutiveErrors++
	} else {
		g.consecutiveErrors = 0
	}
	if g.repeat >= 5 {
		return "", true, fmt.Sprintf("检测到工具调用循环：%s 连续 %d 次相同输入且结果相同，任务已自动停止。请拆分任务或更换模型后重试。", action, g.repeat)
	}
	if g.repeat >= 3 {
		return fmt.Sprintf("[系统纠错] 已连续 %d 次重复同一工具调用（%s，输入与结果相同）。禁止再次原样重试：请分析上一步结果，改用不同参数或工具，必要时先调用 update_plan 调整方案。", g.repeat, action), false, ""
	}
	if g.consecutiveErrors >= 3 {
		g.consecutiveErrors = 0
		return "[系统纠错] 已连续多次工具调用失败。停止盲目重试：先调用 update_plan 重新规划，分析失败原因，并换一种可验证的做法（缩小范围、修正参数或换工具）。", false, ""
	}
	return "", false, ""
}

func astraAgentPostChat(ctx context.Context, tokenKey, modelName, group string, messages []map[string]any, tools []map[string]any) ([]byte, int, error) {
	meta := astraAgentModelStreamMetaFromContext(ctx)
	includeUsage := true
	for {
		body := map[string]any{
			"model":    modelName,
			"messages": messages,
			"stream":   meta != nil,
		}
		if meta != nil && includeUsage {
			body["stream_options"] = map[string]any{"include_usage": true}
		}
		if group != "" {
			body["group"] = group
		}
		if len(tools) > 0 {
			body["tools"] = tools
		}
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, fmt.Errorf("请求编码失败：%w", err)
		}
		callCtx, cancel := context.WithTimeout(ctx, time.Duration(astraAgentModelTimeoutSecs)*time.Second)
		req, err := http.NewRequestWithContext(callCtx, http.MethodPost, astraAgentHTTPBase()+"/v1/chat/completions", bytes.NewReader(b))
		if err != nil {
			cancel()
			return nil, 0, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer sk-"+tokenKey)
		client := &http.Client{}
		if meta != nil {
			raw, status, err := astraAgentStreamingChatHTTP(client, req, meta, modelName)
			cancel()
			if err != nil {
				return nil, status, err
			}
			if includeUsage && status != http.StatusOK && (status == http.StatusBadRequest || status == http.StatusUnprocessableEntity) &&
				strings.Contains(strings.ToLower(string(raw)), "stream_options") {
				// 少数旧中转不认识 stream_options：去掉后重试同一请求。
				includeUsage = false
				continue
			}
			return raw, status, nil
		}
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			return nil, 0, err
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

func astraAgentCallModel(ctx context.Context, tokenKey, modelName, group, mode string, messages []map[string]any) (*astraAgentModelResponse, error) {
	resp, err := astraAgentCallModelRaw(ctx, tokenKey, modelName, group, mode, messages)
	if err != nil {
		astraAgentNoteFreeModelFailure(modelName, group, err.Error())
	} else {
		astraAgentNoteFreeModelSuccess(modelName, group)
	}
	return resp, err
}

func astraAgentCallModelRaw(ctx context.Context, tokenKey, modelName, group, mode string, messages []map[string]any) (*astraAgentModelResponse, error) {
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
		raw, status, err := astraAgentPostChat(ctx, tokenKey, modelName, group, messages, tools)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil || !astraAgentRetryableError(err) {
				return nil, err
			}
			// 单次调用已经等满模型超时，不再对同一模型重复等三轮，立即交给上层切换兜底模型。
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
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
				// 部分旧模型/上游不认识 tools 参数：退回纯 JSON 提示协议，不中断任务。
				raw, status, err = astraAgentPostChat(ctx, tokenKey, modelName, group, messages, nil)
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
