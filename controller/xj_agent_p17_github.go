package controller

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/model"
)

// P17：GitHub App 鉴权与 Check Run 富摘要门禁。
// GitHub Check Runs API 需要 GitHub App installation token；PAT 无法直接创建 Check Run。
// 当门禁模式为 check_run 且回写失败时，保留 Commit Status 兼容回退。

func xjAgentNormalizeGateMode(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "status", "commit_status":
		return "status", true
	case "check_run", "checkrun", "checks":
		return "check_run", true
	default:
		return "", false
	}
}

func xjAgentGitHubAppConfigured(h *model.XjAgentGitHook) bool {
	if h == nil {
		return false
	}
	return h.GitHubAppId > 0 && h.GitHubInstallationId > 0 && strings.TrimSpace(h.GitHubAppPrivateKey) != ""
}

func xjAgentGitHubWriteReady(h *model.XjAgentGitHook) bool {
	if h == nil {
		return false
	}
	if strings.TrimSpace(h.AccessToken) != "" {
		return true
	}
	return h.Provider == "github" && xjAgentGitHubAppConfigured(h)
}

func xjAgentParseGitHubAppPrivateKey(raw string) (*rsa.PrivateKey, error) {
	keyText := strings.TrimSpace(strings.ReplaceAll(raw, "\\n", "\n"))
	if keyText == "" {
		return nil, errors.New("Private Key 为空")
	}
	block, _ := pem.Decode([]byte(keyText))
	if block == nil {
		return nil, errors.New("PEM 格式无效")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("需要 RSA 私钥（PKCS#1 或 PKCS#8 PEM）")
	}
	k, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("私钥不是 RSA 类型")
	}
	return k, nil
}

func xjAgentValidateGitHubAppPrivateKey(raw string) error {
	_, err := xjAgentParseGitHubAppPrivateKey(raw)
	return err
}

func xjAgentGitHubAppJWT(appId int64, key *rsa.PrivateKey, now time.Time) (string, error) {
	if appId <= 0 || key == nil {
		return "", errors.New("缺少 GitHub App ID 或私钥")
	}
	header := map[string]any{"alg": "RS256", "typ": "JWT"}
	payload := map[string]any{
		"iat": now.Add(-60 * time.Second).Unix(),
		"exp": now.Add(9 * time.Minute).Unix(),
		"iss": appId,
	}
	hb, err := json.Marshal(header)
	if err != nil {
		return "", err
	}
	pb, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	signingInput := enc.EncodeToString(hb) + "." + enc.EncodeToString(pb)
	sum := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signingInput + "." + enc.EncodeToString(sig), nil
}

type xjAgentGitHubTokenCacheEntry struct {
	Token     string
	ExpiresAt int64
}

var (
	xjAgentGitHubTokenMu    sync.Mutex
	xjAgentGitHubTokenCache = map[string]xjAgentGitHubTokenCacheEntry{}
)

func xjAgentGitHubTokenCacheKey(h *model.XjAgentGitHook, base string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(h.GitHubAppPrivateKey)))
	return fmt.Sprintf("%s|%d|%d|%s", base, h.GitHubAppId, h.GitHubInstallationId, hex.EncodeToString(sum[:8]))
}

// xjAgentGitHubInstallationToken 用 App JWT 换取 installation access token（缓存到过期前 60 秒）。
func xjAgentGitHubInstallationToken(h *model.XjAgentGitHook, base string) (string, error) {
	if h == nil {
		return "", errors.New("缺少仓库自动化配置")
	}
	if !xjAgentGitHubAppConfigured(h) {
		return "", errors.New("未配置 GitHub App（App ID / Installation ID / Private Key）")
	}
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = "https://api.github.com"
	}
	cacheKey := xjAgentGitHubTokenCacheKey(h, base)
	now := time.Now()
	xjAgentGitHubTokenMu.Lock()
	if ent, ok := xjAgentGitHubTokenCache[cacheKey]; ok && ent.Token != "" && ent.ExpiresAt-60 > now.Unix() {
		xjAgentGitHubTokenMu.Unlock()
		return ent.Token, nil
	}
	xjAgentGitHubTokenMu.Unlock()

	priv, err := xjAgentParseGitHubAppPrivateKey(h.GitHubAppPrivateKey)
	if err != nil {
		return "", fmt.Errorf("解析 GitHub App 私钥失败：%v", err)
	}
	jwt, err := xjAgentGitHubAppJWT(h.GitHubAppId, priv, now)
	if err != nil {
		return "", fmt.Errorf("生成 GitHub App JWT 失败：%v", err)
	}
	endpoint := fmt.Sprintf("%s/app/installations/%d/access_tokens", base, h.GitHubInstallationId)
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader([]byte("{}")))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+jwt)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "xingji-agent-review")
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return "", fmt.Errorf("请求 GitHub installation token 失败：%v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("GitHub installation token HTTP %d：%s", resp.StatusCode, xjAgentTruncateRunes(strings.TrimSpace(string(raw)), 200))
	}
	var out struct {
		Token     string `json:"token"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("解析 GitHub installation token 失败：%v", err)
	}
	if strings.TrimSpace(out.Token) == "" {
		return "", errors.New("GitHub 未返回 installation token")
	}
	exp := now.Add(50 * time.Minute).Unix()
	if t, err := time.Parse(time.RFC3339, strings.TrimSpace(out.ExpiresAt)); err == nil {
		exp = t.Unix()
	}
	xjAgentGitHubTokenMu.Lock()
	xjAgentGitHubTokenCache[cacheKey] = xjAgentGitHubTokenCacheEntry{Token: out.Token, ExpiresAt: exp}
	xjAgentGitHubTokenMu.Unlock()
	return out.Token, nil
}

// xjAgentGitHubOptionalBearer 优先使用仓库配置的访问令牌；没有时尝试 GitHub App installation token。
// 未配置任何凭据时返回空字符串（公开仓库可以匿名读取）。
func xjAgentGitHubOptionalBearer(h *model.XjAgentGitHook) string {
	if h == nil || h.Provider != "github" {
		return ""
	}
	if tok := strings.TrimSpace(h.AccessToken); tok != "" {
		return tok
	}
	if tok, err := xjAgentGitHubInstallationToken(h, xjAgentReviewProviderBase(h)); err == nil {
		return tok
	}
	return ""
}

// xjAgentGitHubAuthToken 用于必须鉴权的 GitHub 写操作：PAT 优先，否则使用 App installation token。
func xjAgentGitHubAuthToken(h *model.XjAgentGitHook) (string, error) {
	if h == nil {
		return "", errors.New("缺少仓库自动化配置")
	}
	if tok := strings.TrimSpace(h.AccessToken); tok != "" {
		return tok, nil
	}
	if h.Provider == "github" {
		return xjAgentGitHubInstallationToken(h, xjAgentReviewProviderBase(h))
	}
	return "", errors.New("未配置访问令牌")
}

func xjAgentGitHubAnnotationLevel(severity string) string {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "critical", "high":
		return "failure"
	case "medium":
		return "warning"
	default:
		return "notice"
	}
}

func xjAgentReviewGateTargetURL(h *model.XjAgentGitHook, repo string, number int) string {
	if h == nil || strings.TrimSpace(h.APIBase) != "" || number <= 0 {
		return ""
	}
	switch h.Provider {
	case "github":
		return fmt.Sprintf("https://github.com/%s/pull/%d", repo, number)
	case "gitlab":
		return fmt.Sprintf("https://gitlab.com/%s/-/merge_requests/%d", repo, number)
	default:
		return ""
	}
}

func xjAgentGitHubCheckRunOutput(review *model.XjAgentReview, findings []xjAgentReviewFinding, verdict, desc, link string) map[string]any {
	title := fmt.Sprintf("Xingji review: %s (%d findings)", strings.ToUpper(strings.TrimSpace(verdict)), len(findings))
	summary := strings.TrimSpace(review.Summary)
	if summary == "" {
		summary = desc
	}
	var b strings.Builder
	b.WriteString("### Xingji review · " + strings.ToUpper(strings.TrimSpace(verdict)) + "\n\n")
	b.WriteString(summary + "\n\n")
	b.WriteString(fmt.Sprintf("- 阻断阈值：`%s`\n- 发现数量：%d 条\n", review.BlockOn, len(findings)))
	if link != "" {
		b.WriteString("- 详情：" + link + "\n")
	}
	if len(findings) > 0 {
		b.WriteString("\n### 发现明细\n")
		for i, f := range findings {
			if i >= 20 {
				b.WriteString(fmt.Sprintf("\n- 其余 %d 条见 PR 汇总评论。\n", len(findings)-i))
				break
			}
			loc := ""
			if f.Path != "" {
				loc = f.Path
				if f.Line > 0 {
					loc += fmt.Sprintf(":%d", f.Line)
				}
			}
			b.WriteString(fmt.Sprintf("\n- **[%s] %s**", strings.ToUpper(f.Severity), xjAgentTruncateRunes(f.Title, 160)))
			if loc != "" {
				b.WriteString(" — `" + loc + "`")
			}
			if body := strings.TrimSpace(f.Body); body != "" {
				b.WriteString("\n  " + xjAgentTruncateRunes(strings.ReplaceAll(body, "\n", " "), 360))
			}
		}
	}
	summary = xjAgentTruncateRunes(strings.TrimSpace(b.String()), 60000)
	annotations := make([]map[string]any, 0, 10)
	for _, f := range findings {
		path := strings.TrimSpace(f.Path)
		if path == "" || f.Line <= 0 {
			continue
		}
		if len(annotations) >= 50 {
			break
		}
		msg := fmt.Sprintf("[%s] %s", strings.ToUpper(f.Severity), strings.TrimSpace(f.Title))
		if body := strings.TrimSpace(f.Body); body != "" {
			msg += "\n" + body
		}
		if f.Rule != "" {
			msg += "\n规则：" + f.Rule
		}
		annotations = append(annotations, map[string]any{
			"path":             path,
			"start_line":       f.Line,
			"end_line":         f.Line,
			"annotation_level": xjAgentGitHubAnnotationLevel(f.Severity),
			"message":          xjAgentTruncateRunes(msg, 2000),
			"title":            xjAgentTruncateRunes(f.Title, 120),
		})
	}
	out := map[string]any{"title": title, "summary": summary}
	if len(annotations) > 0 {
		out["annotations"] = annotations
	}
	return out
}

func xjAgentReviewPostGitHubCheckRun(h *model.XjAgentGitHook, review *model.XjAgentReview, findings []xjAgentReviewFinding, state, desc string, pr *xjAgentP13RemotePR) error {
	if h == nil || review == nil || pr == nil || strings.TrimSpace(pr.HeadSHA) == "" {
		return errors.New("缺少审查记录或 PR 源提交 SHA")
	}
	base := xjAgentReviewProviderBase(h)
	repo := strings.Trim(strings.TrimSpace(h.Repo), "/")
	if base == "" || repo == "" {
		return errors.New("仓库或 API 地址为空")
	}
	token, err := xjAgentGitHubInstallationToken(h, base)
	if err != nil {
		return err
	}
	link := xjAgentReviewGateTargetURL(h, repo, review.Number)
	conclusion := "success"
	if state == "failure" {
		conclusion = "failure"
	}
	verdict := strings.TrimSpace(review.Verdict)
	if verdict == "" {
		if conclusion == "failure" {
			verdict = "block"
		} else {
			verdict = "pass"
		}
	}
	payload := map[string]any{
		"name":         xjAgentGateContext,
		"head_sha":     strings.TrimSpace(pr.HeadSHA),
		"status":       "completed",
		"conclusion":   conclusion,
		"completed_at": time.Now().UTC().Format(time.RFC3339),
		"external_id":  fmt.Sprintf("xingji-review-%d", review.Id),
		"output":       xjAgentGitHubCheckRunOutput(review, findings, verdict, desc, link),
	}
	if link != "" {
		payload["details_url"] = link
	}
	endpoint := fmt.Sprintf("%s/repos/%s/check-runs", base, repo)
	headers := map[string]string{
		"Authorization":        "Bearer " + token,
		"Accept":               "application/vnd.github+json",
		"X-GitHub-Api-Version": "2022-11-28",
	}
	return xjAgentReviewPostJSON(http.MethodPost, endpoint, headers, payload)
}
