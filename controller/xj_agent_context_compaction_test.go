package controller

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/model"
)

func xjTestContextText(msgs []map[string]any) string {
	var b strings.Builder
	for _, m := range msgs {
		switch v := m["content"].(type) {
		case string:
			b.WriteString(v)
			b.WriteByte('\n')
		case []any:
			for _, part := range v {
				if pm, ok := part.(map[string]any); ok {
					if txt, ok := pm["text"].(string); ok {
						b.WriteString(txt)
						b.WriteByte('\n')
					}
				}
			}
		}
	}
	return b.String()
}

func xjTestCountImageParts(msgs []map[string]any) int {
	n := 0
	for _, m := range msgs {
		if parts, ok := m["content"].([]any); ok {
			for _, part := range parts {
				if pm, ok := part.(map[string]any); ok {
					if typ, _ := pm["type"].(string); typ == "image_url" {
						n++
					}
				}
			}
		}
	}
	return n
}

func TestXjAgentContextCompactionHardBudget(t *testing.T) {
	const latestAnchor = "最新追加要求锚点-LATEST-7Q2Z"
	followups := make([]string, 0, 60)
	for i := 1; i <= 60; i++ {
		body := strings.Repeat("追加要求正文", 600) // ~3600 字符
		if i == 60 {
			body += "\n" + latestAnchor
		}
		followups = append(followups, fmt.Sprintf("第%d次追加：%s", i, body))
	}
	promptParts := append([]string{strings.Repeat("初始任务说明", 600)}, followups...)
	prompt := strings.Join(promptParts, xjAgentFollowupMarker)

	atts := []xjAgentAttachment{
		{ID: "a0", Kind: "text", Name: "initial-notes.txt", Text: strings.Repeat("初始附件", 3000), FollowupIndex: 0},
		{ID: "a1", Kind: "image", Name: "initial-ref.png", DataUrl: "data:image/png;base64," + strings.Repeat("A", 600*1024), FollowupIndex: 0},
	}
	for i := 1; i <= 10; i++ {
		idx := 54 + (i-1)/2
		kind := "image"
		name := fmt.Sprintf("history-%d.png", i)
		if i%2 == 0 {
			kind = "text"
			name = fmt.Sprintf("history-%d.md", i)
		}
		atts = append(atts, xjAgentAttachment{
			ID:            fmt.Sprintf("h%d", i),
			Kind:          kind,
			Name:          name,
			DataUrl:       "data:image/png;base64," + strings.Repeat("H", 200*1024),
			Text:          strings.Repeat("历史附件正文", 500),
			FollowupIndex: idx,
		})
	}
	// 最新一条追加要求附带长文本（尾部是模型必须看到的关键词）和图片。
	latestText := strings.Repeat("最新附件正文", 5000) + "\nLATEST-ATT-TAIL-4M9X"
	atts = append(atts,
		xjAgentAttachment{ID: "latest-text", Kind: "text", Name: "latest-notes.txt", Text: latestText, FollowupIndex: 60},
		xjAgentAttachment{ID: "latest-img", Kind: "image", Name: "latest-screen.png", DataUrl: "data:image/png;base64," + strings.Repeat("L", 300*1024), FollowupIndex: 60},
	)
	attRaw, _ := json.Marshal(atts)
	artRaw, _ := json.Marshal([]xjAgentArtifact{
		{Name: "final-report.md", Size: 2048, Step: 58},
		{Name: "data.csv", Size: 1024, Step: 59},
	})

	steps := make([]xjAgentStep, 0, 60)
	for i := 1; i <= 60; i++ {
		out := strings.Repeat("工具输出日志", 400)
		if i == 60 {
			out += "\nLAST-STEP-ANCHOR-92K"
		}
		steps = append(steps, xjAgentStep{
			Index: i, Thought: strings.Repeat("思考内容", 100), Action: "run_python",
			Input: strings.Repeat("print(123)", 100), Output: out,
		})
	}

	task := &model.XjAgentTask{
		Id: 9001, Prompt: prompt, AttachmentsJson: string(attRaw), ArtifactsJson: string(artRaw),
	}
	systemPrompt := strings.Repeat("系统规则与工具说明", 400)
	msgs := xjAgentBuildStepMessages(task, steps, systemPrompt)

	if got := xjAgentMessagesChars(msgs); got > xjAgentMaxContextChars {
		t.Fatalf("context still over budget: %d > %d", got, xjAgentMaxContextChars)
	}
	if len(msgs) > 0 {
		if role, _ := msgs[0]["role"].(string); role != "system" {
			t.Fatalf("system message must stay first, got %q", role)
		}
	}
	all := xjTestContextText(msgs)
	for _, want := range []string{latestAnchor, "LATEST-ATT-TAIL-4M9X", "latest-notes.txt", "final-report.md", "LAST-STEP-ANCHOR-92K", "较早追加要求"} {
		if !strings.Contains(all, want) {
			t.Fatalf("compacted context lost required content %q (weight=%d)", want, xjAgentMessagesChars(msgs))
		}
	}
	if imgs := xjTestCountImageParts(msgs); imgs > xjAgentMaxImagesInContext {
		t.Fatalf("too many images kept in context: %d", imgs)
	}
	if imgs := xjTestCountImageParts(msgs); imgs == 0 {
		t.Fatal("latest image attachment should be kept")
	}
}

func TestXjAgentContextWeightIgnoresBase64AndClampPreservesEnds(t *testing.T) {
	hugeBase64 := "data:image/png;base64," + strings.Repeat("A", 2*1024*1024)
	imgMsgs := []map[string]any{{
		"role": "user",
		"content": []any{
			map[string]any{"type": "text", "text": "hello"},
			map[string]any{"type": "image_url", "image_url": map[string]any{"url": hugeBase64}},
		},
	}}
	if got := xjAgentMessagesChars(imgMsgs); got > 5000 {
		t.Fatalf("base64 must not inflate context weight: %d", got)
	}

	long := "HEAD-ANCHOR-1" + strings.Repeat("中", 40000) + "TAIL-ANCHOR-2"
	msgs := []map[string]any{
		{"role": "system", "content": "system"},
		{"role": "user", "content": long},
	}
	clamped := xjAgentClampContextMessages(msgs, xjAgentMaxContextChars)
	if got := xjAgentMessagesChars(clamped); got > xjAgentMaxContextChars {
		t.Fatalf("clamp failed: %d > %d", got, xjAgentMaxContextChars)
	}
	got := xjTestContextText(clamped)
	if !strings.Contains(got, "HEAD-ANCHOR-1") || !strings.Contains(got, "TAIL-ANCHOR-2") {
		t.Fatalf("clamp should preserve both ends, got %q", got[:120])
	}
}
