package controller

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAstraAgentParseChatStreamDeltasAndLiveEvents(t *testing.T) {
	const taskId = 777
	astraAgentLiveClear(taskId)
	defer astraAgentLiveClear(taskId)
	ch, _, unsub := astraAgentLiveSubscribe(taskId)
	defer unsub()
	meta := &astraAgentModelStreamMeta{TaskID: taskId, Step: 2}
	astraAgentLiveModelStart(taskId, 2, "vision-model")
	stream := strings.Join([]string{
		`data: {"choices":[{"delta":{"reasoning_content":"先看"}}]}`,
		`data: {"choices":[{"delta":{"reasoning":"文件"}}]}`,
		`data: {"choices":[{"delta":{"content":"你好"}}]}`,
		`data: {"choices":[{"delta":{"content":"世界"}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"read_file","arguments":"{\"path\":\""}}]}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"a.txt\"}"}}]}}]}`,
		`data: {"choices":[],"usage":{"prompt_tokens":100,"completion_tokens":20,"prompt_tokens_details":{"cached_tokens":30}}}`,
		`data: [DONE]`,
	}, "\n") + "\n"
	resp, err := astraAgentParseChatStream(context.Background(), meta, "vision-model", strings.NewReader(stream))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "你好世界" || resp.Reasoning != "先看文件" {
		t.Fatalf("content/reasoning wrong: %+v", resp)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "read_file" || resp.ToolCalls[0].Arguments != `{"path":"a.txt"}` || resp.ToolCalls[0].Id != "call_1" {
		t.Fatalf("tool calls wrong: %+v", resp.ToolCalls)
	}
	if resp.Usage.PromptTokens != 100 || resp.Usage.CompletionTokens != 20 || resp.Usage.CachedTokens != 30 {
		t.Fatalf("usage wrong: %+v", resp.Usage)
	}
	// 验证 live 增量事件按序发出且字段完整
	var events []astraAgentLiveEvent
	for {
		select {
		case ev := <-ch:
			events = append(events, ev)
			continue
		default:
		}
		break
	}
	var reasoning, content, tool string
	for i, ev := range events {
		if i > 0 && ev.Seq <= events[i-1].Seq {
			t.Fatalf("seq not increasing: %+v", events)
		}
		if ev.Type == "delta" && ev.Channel == "reasoning" {
			reasoning += ev.Text
		}
		if ev.Type == "delta" && ev.Channel == "content" {
			content += ev.Text
		}
		if ev.Type == "delta" && ev.Channel == "tool" {
			tool += ev.Text
			if ev.ToolName != "read_file" || ev.ToolID != "call_1" || ev.ToolIndex != 0 {
				t.Fatalf("tool delta metadata wrong: %+v", ev)
			}
		}
	}
	if reasoning != "先看文件" || content != "你好世界" || tool != `{"path":"a.txt"}` {
		t.Fatalf("live deltas mismatch: reasoning=%q content=%q tool=%q events=%+v", reasoning, content, tool, events)
	}
	_, snap, unsub2 := astraAgentLiveSubscribe(taskId)
	defer unsub2()
	if snap == nil || snap.Step != 2 || snap.Model != "vision-model" || snap.Content != "你好世界" || snap.Reasoning != "先看文件" {
		t.Fatalf("live snapshot wrong: %+v", snap)
	}
	if tool := snap.Tools[0]; tool == nil || tool.Name != "read_file" || tool.Arguments != `{"path":"a.txt"}` {
		t.Fatalf("live snapshot tool wrong: %+v", snap.Tools)
	}
	// 验证模型响应可还原成 raw JSON 并被既有协议解析器接受
	raw, err := astraAgentModelResponseToRaw(resp)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := astraAgentParseModelResponse(raw)
	if err != nil || parsed.Content != "你好世界" || len(parsed.ToolCalls) != 1 {
		t.Fatalf("raw roundtrip failed: %+v %v %s", parsed, err, raw)
	}
}

func TestAstraAgentPostChatStreamingAndStreamOptionsFallback(t *testing.T) {
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		bodies = append(bodies, body)
		if len(bodies) == 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"unknown field stream_options"}}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"想\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"stream-ok\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()
	old := astraAgentHTTPBaseOverride
	astraAgentHTTPBaseOverride = srv.URL
	defer func() { astraAgentHTTPBaseOverride = old }()
	const taskId = 888
	astraAgentLiveClear(taskId)
	defer astraAgentLiveClear(taskId)
	ctx := astraAgentWithModelStream(context.Background(), taskId, 1)
	resp, err := astraAgentCallModel(ctx, "tok", "m", "default", "build", []map[string]any{{"role": "user", "content": "hi"}})
	if err != nil || resp.Content != "stream-ok" || resp.Reasoning != "想" {
		t.Fatalf("streaming call failed: %+v, %v", resp, err)
	}
	if len(bodies) != 2 {
		t.Fatalf("want 2 requests (fallback without stream_options), got %d", len(bodies))
	}
	for i, b := range bodies {
		if b["stream"] != true {
			t.Fatalf("request %d stream != true: %v", i, b)
		}
	}
	if _, ok := bodies[0]["stream_options"]; !ok {
		t.Fatalf("first request should include stream_options")
	}
	if _, ok := bodies[1]["stream_options"]; ok {
		t.Fatalf("second request should omit stream_options")
	}
	_, snap, unsub := astraAgentLiveSubscribe(taskId)
	defer unsub()
	if snap == nil || !snap.Done || snap.Content != "stream-ok" || snap.Reasoning != "想" {
		t.Fatalf("live state after done wrong: %+v", snap)
	}
}

func TestAstraAgentStreamingChatHTTPJSONFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"json-fallback"}}]}`))
	}))
	defer srv.Close()
	const taskId = 999
	astraAgentLiveClear(taskId)
	defer astraAgentLiveClear(taskId)
	meta := &astraAgentModelStreamMeta{TaskID: taskId, Step: 1}
	req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(`{"stream":true}`))
	raw, status, err := astraAgentStreamingChatHTTP(srv.Client(), req, meta, "m")
	if err != nil || status != 200 {
		t.Fatalf("json fallback failed: status=%d err=%v", status, err)
	}
	parsed, err := astraAgentParseModelResponse(raw)
	if err != nil || parsed.Content != "json-fallback" {
		t.Fatalf("json fallback parse: %+v %v", parsed, err)
	}
	_, snap, unsub := astraAgentLiveSubscribe(taskId)
	defer unsub()
	if snap == nil || snap.Content != "json-fallback" || !snap.Done {
		t.Fatalf("json fallback live state: %+v", snap)
	}
}
