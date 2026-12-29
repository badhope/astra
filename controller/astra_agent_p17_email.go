package controller

import (
	"context"
	"errors"
	"html"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/badhope/astra/common"
)

// P17：邮件通知通道。复用站点已有 SMTP / Resend 配置（common.SendEmail），
// 通道 URL 字段保存收件人列表（逗号/分号/空白分隔，最多 10 个）。

func astraAgentNormalizeEmailList(raw string) (string, bool) {
	fields := strings.FieldsFunc(strings.TrimSpace(raw), func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r' || r == ' ' || r == '\t'
	})
	if len(fields) == 0 || len(fields) > 10 {
		return "", false
	}
	out := make([]string, 0, len(fields))
	seen := map[string]bool{}
	for _, f := range fields {
		addr := strings.TrimSpace(f)
		if addr == "" || utf8.RuneCountInString(addr) > 254 {
			return "", false
		}
		parsed, err := mail.ParseAddress(addr)
		if err != nil || parsed.Address == "" || !strings.Contains(parsed.Address, "@") || parsed.Address != addr {
			return "", false
		}
		lower := strings.ToLower(parsed.Address)
		if seen[lower] {
			continue
		}
		seen[lower] = true
		out = append(out, parsed.Address)
	}
	if len(out) == 0 {
		return "", false
	}
	return strings.Join(out, ";"), true
}

func astraAgentEmailHTML(text string) string {
	escaped := html.EscapeString(strings.TrimSpace(text))
	return `<div style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,'Helvetica Neue',Arial,'PingFang SC','Microsoft YaHei',sans-serif;font-size:14px;line-height:1.65;color:#111827;white-space:pre-wrap">` + escaped + `</div>`
}

func astraAgentSendEmailChannel(ctx context.Context, receiverList, subject, text string) error {
	normalized, ok := astraAgentNormalizeEmailList(receiverList)
	if !ok {
		return errors.New("邮件收件人地址无效（最多 10 个，分号/逗号分隔）")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	subject = astraAgentTruncateRunes(strings.TrimSpace(subject), 120)
	if subject == "" {
		subject = "Astra Agent 通知"
	}
	done := make(chan error, 1)
	go func() {
		done <- common.SendEmail(subject, normalized, astraAgentEmailHTML(text))
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
