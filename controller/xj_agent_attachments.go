package controller

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// xjAgentAttachment 是 Agent 任务随消息携带的附件（图片走视觉模型 image_url，文档在浏览器本地解析成文本）。
// 附件持久化在 xj_agent_tasks.attachments_json 中；FollowupIndex=0 表示首次任务，1..N 对应第 N 条追加要求。
type xjAgentAttachment struct {
	ID            string `json:"id,omitempty"`
	Kind          string `json:"kind"` // image / text
	Name          string `json:"name"`
	DataUrl       string `json:"data_url,omitempty"`
	Text          string `json:"text,omitempty"`
	Size          int64  `json:"size,omitempty"`
	FollowupIndex int    `json:"followup_index,omitempty"`
}

const (
	xjAgentAttachmentDirName        = "attachments"
	xjAgentMaxAttachmentsPerMessage = 4
	xjAgentMaxImageBytes            = int64(8 << 20)
	xjAgentMaxImageBytesTotal       = int64(16 << 20)
	// 文本附件允许带到 30 万字符以完整落盘到任务工作区；真正送进模型的消息仍按下方预算截断，
	// 避免大 CSV/长文档把上下文撑爆，由 Agent 用 read_file/run_python 按需读取完整文件。
	xjAgentMaxTextCharsPerAtt    = 300000
	xjAgentMaxTextCharsTotal     = 600000
	xjAgentPromptTextCharsPerAtt = 15000
	xjAgentPromptTextCharsTotal  = 30000
	xjAgentMaxRequestBytes       = int64(24 << 20)
)

// xjAgentBindJSONLimited 限制 Agent 创建/追问请求体大小，防止异常超大 JSON 占用内存。
func xjAgentBindJSONLimited(c *gin.Context, dst any) error {
	if c.Request.Body != nil {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, xjAgentMaxRequestBytes)
	}
	return c.ShouldBindJSON(dst)
}

func xjAgentBindErrorMessage(err error) string {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return "请求内容过大：图片总大小不能超过 16MB，请压缩图片或精简附件后重试"
	}
	return "请求格式错误"
}

func xjAgentTruncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + "…（内容过长已截断）"
}

// xjAgentTruncateRunesExact 截断后总长度严格不超过 max（截断提示也计入上限）。
func xjAgentTruncateRunesExact(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	note := []rune("…（内容过长已截断）")
	if max <= len(note)+8 {
		return string(r[:max])
	}
	return string(r[:max-len(note)]) + string(note)
}

func xjAgentSanitizeAttachments(in []xjAgentAttachment, followupIndex int) ([]xjAgentAttachment, error) {
	if len(in) == 0 {
		return []xjAgentAttachment{}, nil
	}
	if len(in) > xjAgentMaxAttachmentsPerMessage {
		return nil, fmt.Errorf("单次最多附带 %d 个文件或图片", xjAgentMaxAttachmentsPerMessage)
	}
	out := make([]xjAgentAttachment, 0, len(in))
	var totalImageBytes int64
	var totalTextChars int
	nowNano := time.Now().UnixNano()
	for i, raw := range in {
		a := raw
		a.Kind = strings.ToLower(strings.TrimSpace(a.Kind))
		a.Name = strings.TrimSpace(a.Name)
		if a.Name == "" {
			if a.Kind == "image" {
				a.Name = "图片"
			} else {
				a.Name = "附件"
			}
		}
		if utf8.RuneCountInString(a.Name) > 120 {
			a.Name = string([]rune(a.Name)[:120])
		}
		if a.ID == "" {
			a.ID = fmt.Sprintf("att-%d-%d", nowNano, i+1)
		}
		switch a.Kind {
		case "image":
			du := strings.TrimSpace(a.DataUrl)
			if !strings.HasPrefix(du, "data:image/") {
				return nil, fmt.Errorf("图片附件「%s」格式无效，请重新选择图片", a.Name)
			}
			comma := strings.Index(du, ";base64,")
			if comma <= len("data:image/") {
				return nil, fmt.Errorf("图片附件「%s」缺少 base64 数据，请重新选择图片", a.Name)
			}
			mime := strings.ToLower(strings.TrimSpace(du[len("data:"):comma]))
			switch mime {
			case "image/jpeg", "image/jpg", "image/png", "image/webp", "image/gif":
			default:
				return nil, fmt.Errorf("图片附件「%s」类型不支持（仅支持 JPG / PNG / WebP / GIF）", a.Name)
			}
			payload := strings.NewReplacer("\n", "", "\r", "", " ", "", "\t", "").Replace(du[comma+len(";base64,"):])
			// 先按 base64 编码长度预检，避免超大 dataURL 在 DecodeString 时分配过大内存。
			if len(payload) > base64.StdEncoding.EncodedLen(int(xjAgentMaxImageBytes))+8 {
				return nil, fmt.Errorf("图片「%s」超过 8MB，请压缩后再上传", a.Name)
			}
			decoded, err := base64.StdEncoding.DecodeString(payload)
			if err != nil || len(decoded) == 0 {
				return nil, fmt.Errorf("图片附件「%s」数据损坏，请重新选择图片", a.Name)
			}
			size := int64(len(decoded))
			if size > xjAgentMaxImageBytes {
				return nil, fmt.Errorf("图片「%s」超过 8MB，请压缩后再上传", a.Name)
			}
			totalImageBytes += size
			if totalImageBytes > xjAgentMaxImageBytesTotal {
				return nil, fmt.Errorf("单次附带的图片总大小不能超过 16MB")
			}
			a.DataUrl = du
			a.Text = ""
			a.Size = size
		case "text":
			txt := strings.ReplaceAll(a.Text, "\x00", "")
			txt = strings.TrimSpace(strings.ReplaceAll(txt, "\r\n", "\n"))
			if txt == "" {
				return nil, fmt.Errorf("附件「%s」没有可读取的文字内容", a.Name)
			}
			txt = xjAgentTruncateRunesExact(txt, xjAgentMaxTextCharsPerAtt)
			if totalTextChars+utf8.RuneCountInString(txt) > xjAgentMaxTextCharsTotal {
				remain := xjAgentMaxTextCharsTotal - totalTextChars
				if remain <= 0 {
					return nil, fmt.Errorf("单次附带的文本内容总计不能超过 %d 字", xjAgentMaxTextCharsTotal)
				}
				txt = xjAgentTruncateRunesExact(txt, remain)
			}
			totalTextChars += utf8.RuneCountInString(txt)
			a.DataUrl = ""
			a.Text = txt
			if a.Size <= 0 {
				a.Size = int64(len(txt))
			}
		default:
			return nil, fmt.Errorf("不支持的附件类型：%s", a.Kind)
		}
		a.FollowupIndex = followupIndex
		out = append(out, a)
	}
	return out, nil
}

func xjAgentTaskAttachments(task *model.XjAgentTask) []xjAgentAttachment {
	if task == nil || strings.TrimSpace(task.AttachmentsJson) == "" {
		return nil
	}
	var atts []xjAgentAttachment
	if err := json.Unmarshal([]byte(task.AttachmentsJson), &atts); err != nil {
		return nil
	}
	return atts
}

// xjAgentAttachmentMetaDTO 仅返回附件元信息，避免把 base64 图片和全文在任务接口里反复传输。
func xjAgentAttachmentMetaDTO(atts []xjAgentAttachment) []gin.H {
	out := make([]gin.H, 0, len(atts))
	for _, a := range atts {
		out = append(out, gin.H{
			"id":             a.ID,
			"kind":           a.Kind,
			"name":           a.Name,
			"size":           a.Size,
			"followup_index": a.FollowupIndex,
		})
	}
	return out
}

// xjAgentBuildUserContent 把文本附件/图片附件合并成模型可读的 user content。
// 文本附件只在消息里放前 1.5 万字（总量 3 万字），完整内容保存在工作区 attachments/ 供文件工具读取。
// 无图片时返回纯字符串，兼容只支持文本的模型；有图片时返回 OpenAI 多模态 content 数组。
func xjAgentBuildUserContent(base string, atts []xjAgentAttachment, followupIndex int) any {
	text := base
	images := make([]xjAgentAttachment, 0, 2)
	imageNames := make([]string, 0, 2)
	promptTextBudget := xjAgentPromptTextCharsTotal
	for _, a := range atts {
		if a.FollowupIndex != followupIndex {
			continue
		}
		switch a.Kind {
		case "text":
			raw := strings.TrimSpace(a.Text)
			if raw == "" {
				continue
			}
			runes := utf8.RuneCountInString(raw)
			limit := xjAgentPromptTextCharsPerAtt
			if promptTextBudget <= 0 {
				limit = 400
			} else if limit > promptTextBudget {
				limit = promptTextBudget
			}
			shown := raw
			truncated := false
			if runes > limit {
				shown = xjAgentTruncateRunesExact(raw, limit)
				truncated = true
			}
			used := runes
			if used > limit {
				used = limit
			}
			promptTextBudget -= used
			note := ""
			if truncated {
				note = "\n（附件较长，仅展示前部分内容；完整文件已保存到工作区 attachments/ 目录，请用 read_file / run_python 读取处理）"
			}
			text += "\n\n【附件：" + a.Name + "】\n" + shown + note
		case "image":
			if strings.TrimSpace(a.DataUrl) != "" {
				images = append(images, a)
				imageNames = append(imageNames, a.Name)
			}
		}
	}
	if len(images) == 0 {
		return text
	}
	if len(imageNames) > 0 {
		text += "\n\n【随消息附带的图片：" + strings.Join(imageNames, "、") + "，请结合图片内容完成任务】"
	}
	parts := make([]any, 0, len(images)+1)
	parts = append(parts, map[string]any{"type": "text", "text": text})
	for _, im := range images {
		parts = append(parts, map[string]any{
			"type":      "image_url",
			"image_url": map[string]any{"url": im.DataUrl},
		})
	}
	return parts
}
