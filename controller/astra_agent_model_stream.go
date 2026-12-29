package controller

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// astraAgentModelStreamMeta 通过 context 传到模型调用层，用于把上游增量实时写入 SSE live 总线。
// 不放进函数签名，避免影响规划/回退/子 Agent 等既有调用链与测试。
type astraAgentModelStreamMeta struct {
	TaskID int
	Step   int
}

type astraAgentModelStreamCtxKey struct{}

func astraAgentWithModelStream(ctx context.Context, taskId, step int) context.Context {
	if taskId <= 0 {
		return ctx
	}
	return context.WithValue(ctx, astraAgentModelStreamCtxKey{}, &astraAgentModelStreamMeta{TaskID: taskId, Step: step})
}

func astraAgentModelStreamMetaFromContext(ctx context.Context) *astraAgentModelStreamMeta {
	if ctx == nil {
		return nil
	}
	if meta, ok := ctx.Value(astraAgentModelStreamCtxKey{}).(*astraAgentModelStreamMeta); ok && meta != nil && meta.TaskID > 0 {
		return meta
	}
	return nil
}

// astraAgentStreamingChatHTTP 统一处理流式（上游 SSE）与非流式响应：
// - 上游返回 text/event-stream：逐块解析 content / reasoning_content / tool_calls 增量，边收边推 live 事件；
// - 上游忽略 stream 参数返回普通 JSON：完整解析后一次性推送 live 增量，兼容旧中转；
// - HTTP 非 200：原样返回响应体，交给上层既有 tools 回退/重试/兜底逻辑。
func astraAgentStreamingChatHTTP(client *http.Client, req *http.Request, meta *astraAgentModelStreamMeta, modelName string) ([]byte, int, error) {
	req.Header.Set("Accept", "text/event-stream, application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if rerr != nil {
			return nil, resp.StatusCode, rerr
		}
		return raw, resp.StatusCode, nil
	}
	started := time.Now()
	astraAgentLiveModelStart(meta.TaskID, meta.Step, modelName)
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if !strings.Contains(ct, "text/event-stream") {
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
		if rerr != nil {
			return nil, resp.StatusCode, fmt.Errorf("读取模型响应失败：%w", rerr)
		}
		if len(raw) > 4<<20 {
			return nil, resp.StatusCode, fmt.Errorf("模型响应过大")
		}
		if parsed, perr := astraAgentParseModelResponse(raw); perr == nil {
			astraAgentLiveEmitComplete(meta, modelName, parsed, time.Since(started).Milliseconds())
		}
		return raw, resp.StatusCode, nil
	}
	parsed, err := astraAgentParseChatStream(req.Context(), meta, modelName, resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	raw, err := astraAgentModelResponseToRaw(parsed)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	astraAgentLiveModelDone(meta.TaskID, meta.Step, modelName, parsed, time.Since(started).Milliseconds())
	return raw, resp.StatusCode, nil
}

func astraAgentLiveEmitComplete(meta *astraAgentModelStreamMeta, modelName string, resp *astraAgentModelResponse, durationMs int64) {
	if meta == nil || resp == nil {
		return
	}
	if resp.Reasoning != "" {
		astraAgentLiveDelta(meta.TaskID, meta.Step, "reasoning", resp.Reasoning, 0, "", "")
	}
	if resp.Content != "" {
		astraAgentLiveDelta(meta.TaskID, meta.Step, "content", resp.Content, 0, "", "")
	}
	for i, tc := range resp.ToolCalls {
		astraAgentLiveDelta(meta.TaskID, meta.Step, "tool", tc.Arguments, i, tc.Name, tc.Id)
	}
	astraAgentLiveModelDone(meta.TaskID, meta.Step, modelName, resp, durationMs)
}

func astraAgentModelResponseToRaw(resp *astraAgentModelResponse) ([]byte, error) {
	msg := map[string]any{"content": resp.Content}
	if resp.Reasoning != "" {
		msg["reasoning_content"] = resp.Reasoning
	}
	if len(resp.ToolCalls) > 0 {
		tcs := make([]map[string]any, 0, len(resp.ToolCalls))
		for _, tc := range resp.ToolCalls {
			tcs = append(tcs, map[string]any{
				"id": tc.Id, "type": "function",
				"function": map[string]any{"name": tc.Name, "arguments": tc.Arguments},
			})
		}
		msg["tool_calls"] = tcs
	}
	payload := map[string]any{
		"choices": []map[string]any{{"message": msg}},
		"usage": map[string]any{
			"prompt_tokens":         resp.Usage.PromptTokens,
			"completion_tokens":     resp.Usage.CompletionTokens,
			"prompt_tokens_details": map[string]any{"cached_tokens": resp.Usage.CachedTokens},
		},
	}
	return json.Marshal(payload)
}

type astraAgentStreamToolAcc struct {
	Index int
	ID    string
	Name  strings.Builder
	Args  strings.Builder
}

// astraAgentParseChatStream 解析 OpenAI 兼容 /chat/completions 的 SSE 增量流。
func astraAgentParseChatStream(ctx context.Context, meta *astraAgentModelStreamMeta, modelName string, r io.Reader) (*astraAgentModelResponse, error) {
	_ = modelName
	emit := func(channel, text string, toolIndex int, toolName, toolID string) {
		if meta != nil && meta.TaskID > 0 {
			astraAgentLiveDelta(meta.TaskID, meta.Step, channel, text, toolIndex, toolName, toolID)
		}
	}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var content, reasoning strings.Builder
	tools := map[int]*astraAgentStreamToolAcc{}
	var usage astraAgentUsage
	gotEvent := false
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") || strings.HasPrefix(line, "event:") || strings.HasPrefix(line, "id:") || strings.HasPrefix(line, "retry:") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content          any    `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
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
				} `json:"delta"`
				FinishReason any `json:"finish_reason"`
			} `json:"choices"`
			Usage struct {
				PromptTokens        int `json:"prompt_tokens"`
				CompletionTokens    int `json:"completion_tokens"`
				PromptTokensDetails struct {
					CachedTokens int `json:"cached_tokens"`
				} `json:"prompt_tokens_details"`
				PromptCacheHitTokens int `json:"prompt_cache_hit_tokens"`
				CacheReadInputTokens int `json:"cache_read_input_tokens"`
			} `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			// 部分中转夹杂心跳/非 JSON 行，跳过不中断整条流。
			continue
		}
		if chunk.Error != nil && strings.TrimSpace(chunk.Error.Message) != "" {
			return nil, fmt.Errorf("%s", chunk.Error.Message)
		}
		if chunk.Usage.PromptTokens != 0 || chunk.Usage.CompletionTokens != 0 ||
			chunk.Usage.PromptTokensDetails.CachedTokens != 0 || chunk.Usage.PromptCacheHitTokens != 0 || chunk.Usage.CacheReadInputTokens != 0 {
			usage.PromptTokens = chunk.Usage.PromptTokens
			usage.CompletionTokens = chunk.Usage.CompletionTokens
			cached := chunk.Usage.PromptTokensDetails.CachedTokens
			if cached == 0 {
				cached = chunk.Usage.PromptCacheHitTokens
			}
			if cached == 0 {
				cached = chunk.Usage.CacheReadInputTokens
			}
			usage.CachedTokens = cached
		}
		for _, ch := range chunk.Choices {
			text := astraAgentAnyText(ch.Delta.Content)
			if text != "" {
				content.WriteString(text)
				emit("content", text, 0, "", "")
			}
			reason := ch.Delta.ReasoningContent
			if reason == "" {
				reason = ch.Delta.Reasoning
			}
			if reason != "" {
				reasoning.WriteString(reason)
				emit("reasoning", reason, 0, "", "")
			}
			for _, tc := range ch.Delta.ToolCalls {
				idx := tc.Index
				if idx < 0 {
					idx = 0
				}
				acc := tools[idx]
				if acc == nil {
					acc = &astraAgentStreamToolAcc{Index: idx}
					tools[idx] = acc
				}
				if id := strings.TrimSpace(tc.ID); id != "" {
					acc.ID = id
				}
				name := tc.Function.Name
				if name != "" {
					acc.Name.WriteString(name)
				}
				args := tc.Function.Arguments
				if args != "" {
					acc.Args.WriteString(args)
				}
				if name != "" || args != "" {
					emit("tool", args, idx, acc.Name.String(), acc.ID)
				}
				gotEvent = true
			}
			if fc := ch.Delta.FunctionCall; fc != nil {
				acc := tools[0]
				if acc == nil {
					acc = &astraAgentStreamToolAcc{Index: 0}
					tools[0] = acc
				}
				if fc.Name != "" {
					acc.Name.WriteString(fc.Name)
				}
				if fc.Arguments != "" {
					acc.Args.WriteString(fc.Arguments)
				}
				if fc.Name != "" || fc.Arguments != "" {
					emit("tool", fc.Arguments, 0, acc.Name.String(), acc.ID)
				}
				gotEvent = true
			}
			if len(chunk.Choices) > 0 {
				gotEvent = true
			}
		}
	}
	if err := scanner.Err(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("读取模型流式响应失败：%w", err)
	}
	if !gotEvent && content.Len() == 0 && reasoning.Len() == 0 && len(tools) == 0 {
		return nil, fmt.Errorf("模型返回为空")
	}
	resp := &astraAgentModelResponse{
		Content:   content.String(),
		Reasoning: reasoning.String(),
		Usage:     usage,
	}
	if len(tools) > 0 {
		idxs := make([]int, 0, len(tools))
		for idx := range tools {
			idxs = append(idxs, idx)
		}
		sort.Ints(idxs)
		for i, idx := range idxs {
			acc := tools[idx]
			name := strings.TrimSpace(acc.Name.String())
			if name == "" {
				continue
			}
			id := strings.TrimSpace(acc.ID)
			if id == "" {
				id = fmt.Sprintf("call_%d", i+1)
			}
			resp.ToolCalls = append(resp.ToolCalls, astraAgentNativeToolCall{
				Id: id, Name: name, Arguments: acc.Args.String(),
			})
		}
	}
	if strings.TrimSpace(resp.Content) == "" && strings.TrimSpace(resp.Reasoning) == "" && len(resp.ToolCalls) == 0 {
		return nil, fmt.Errorf("模型返回为空")
	}
	return resp, nil
}

// astraAgentParseChatStreamLive 解析 SSE 并把每个增量写到 live 总线。拆开便于单测（无需全局状态时也可直接测 parser）。
func astraAgentParseChatStreamLive(ctx context.Context, meta *astraAgentModelStreamMeta, r io.Reader) (*astraAgentModelResponse, error) {
	resp, err := astraAgentParseChatStream(ctx, meta, "", r)
	if err != nil {
		return nil, err
	}
	_ = meta
	return resp, nil
}
