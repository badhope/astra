package controller

import (
	"bufio"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
)

func astraP17TestRSAKeyPEM(t *testing.T) (string, *rsa.PublicKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemText := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	return pemText, &key.PublicKey
}

func TestAstraAgentP17GitHubAppKeyValidation(t *testing.T) {
	pemText, _ := astraP17TestRSAKeyPEM(t)
	if err := astraAgentValidateGitHubAppPrivateKey(pemText); err != nil {
		t.Fatalf("valid PEM rejected: %v", err)
	}
	// 支持 JSON 字符串里常见的字面量 \n
	escaped := strings.ReplaceAll(pemText, "\n", "\\n")
	if err := astraAgentValidateGitHubAppPrivateKey(escaped); err != nil {
		t.Fatalf("escaped newline PEM rejected: %v", err)
	}
	if err := astraAgentValidateGitHubAppPrivateKey("not a pem"); err == nil {
		t.Fatalf("invalid pem should be rejected")
	}
	if _, ok := astraAgentNormalizeGateMode("check_run"); !ok {
		t.Fatalf("check_run mode should be valid")
	}
	if _, ok := astraAgentNormalizeGateMode("bogus"); ok {
		t.Fatalf("bogus gate mode should be invalid")
	}
}

func TestAstraAgentP17CheckRunWithGitHubApp(t *testing.T) {
	pemText, pub := astraP17TestRSAKeyPEM(t)
	var mu sync.Mutex
	tokenCalls, checkCalls, statusCalls := 0, 0, 0
	var checkPayload map[string]any
	var tokenJWT string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/app/installations/42/access_tokens":
			tokenCalls++
			auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			tokenJWT = auth
			// 校验 JWT 签名与 iss
			parts := strings.Split(auth, ".")
			if len(parts) != 3 {
				http.Error(w, "bad jwt", http.StatusBadRequest)
				return
			}
			payloadRaw, _ := base64.RawURLEncoding.DecodeString(parts[1])
			var claims map[string]any
			if err := json.Unmarshal(payloadRaw, &claims); err != nil || int64(claims["iss"].(float64)) != 123 {
				http.Error(w, "bad claims", http.StatusBadRequest)
				return
			}
			sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
			sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
			if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig); err != nil {
				http.Error(w, "bad signature", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"ghs_test_token","expires_at":"` + time.Now().Add(time.Hour).UTC().Format(time.RFC3339) + `"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/pulls/7":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"head":{"ref":"feature-x","sha":"abc123def","repo":{"clone_url":"https://github.com/o/r.git"}}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/o/r/check-runs":
			checkCalls++
			if r.Header.Get("Authorization") != "Bearer ghs_test_token" {
				http.Error(w, "bad auth", http.StatusUnauthorized)
				return
			}
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &checkPayload)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":1}`))
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/repos/o/r/statuses/"):
			statusCalls++
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	findings := []astraAgentReviewFinding{
		{Severity: "critical", Path: "main.go", Line: 10, Title: "SQL 注入", Body: "使用参数化查询"},
		{Severity: "low", Path: "", Line: 0, Title: "补充注释", Body: "说明配置来源"},
	}
	findingsJSON, _ := json.Marshal(findings)
	hook := &model.AstraAgentGitHook{
		Provider: "github", Repo: "o/r", APIBase: srv.URL,
		GitHubAppId: 123, GitHubInstallationId: 42, GitHubAppPrivateKey: pemText,
		GateMode: "check_run", ReviewBlockOn: "high",
	}
	review := &model.AstraAgentReview{Id: 77, Number: 7, Verdict: "block", Summary: "发现 2 个问题，其中 1 个严重问题。", BlockOn: "high", FindingsJson: string(findingsJSON)}

	pr, err := astraAgentReviewPostGateStatus(hook, review)
	if err != nil || pr == nil || pr.HeadSHA != "abc123def" {
		t.Fatalf("check run gate failed: pr=%+v err=%v", pr, err)
	}
	mu.Lock()
	if tokenCalls != 1 || checkCalls != 1 || statusCalls != 0 {
		t.Fatalf("unexpected calls token=%d check=%d status=%d", tokenCalls, checkCalls, statusCalls)
	}
	if !strings.Contains(tokenJWT, ".") || checkPayload["name"] != astraAgentGateContext || checkPayload["head_sha"] != "abc123def" || checkPayload["status"] != "completed" || checkPayload["conclusion"] != "failure" {
		t.Fatalf("unexpected check payload: %+v", checkPayload)
	}
	out, _ := checkPayload["output"].(map[string]any)
	if out == nil || !strings.Contains(fmt.Sprint(out["title"]), "BLOCK") || !strings.Contains(fmt.Sprint(out["summary"]), "发现 2 个问题") {
		t.Fatalf("unexpected check output: %+v", checkPayload["output"])
	}
	anns, _ := out["annotations"].([]any)
	if len(anns) != 1 {
		t.Fatalf("annotations = %d, want 1 (only path+line finding)", len(anns))
	}
	ann, _ := anns[0].(map[string]any)
	if ann["path"] != "main.go" || int(ann["start_line"].(float64)) != 10 || ann["annotation_level"] != "failure" {
		t.Fatalf("unexpected annotation: %+v", ann)
	}
	mu.Unlock()

	// 第二次调用应复用 installation token 缓存
	if _, err := astraAgentReviewPostGateStatus(hook, review); err != nil {
		t.Fatalf("second check run gate failed: %v", err)
	}
	mu.Lock()
	if tokenCalls != 1 || checkCalls != 2 {
		t.Fatalf("token cache not reused: token=%d check=%d", tokenCalls, checkCalls)
	}
	mu.Unlock()
}

func TestAstraAgentP17CheckRunFallbackToCommitStatus(t *testing.T) {
	var mu sync.Mutex
	checkCalls, statusCalls := 0, 0
	var statusPayload map[string]any
	var statusAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/pulls/7":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"head":{"ref":"feature-x","sha":"abc123def","repo":{"clone_url":"https://github.com/o/r.git"}}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/o/r/check-runs":
			checkCalls++
			http.Error(w, "no app", http.StatusUnauthorized)
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/repos/o/r/statuses/"):
			statusCalls++
			statusAuth = r.Header.Get("Authorization")
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &statusPayload)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	hook := &model.AstraAgentGitHook{
		Provider: "github", Repo: "o/r", APIBase: srv.URL, AccessToken: "pat_fallback",
		GateMode: "check_run", ReviewBlockOn: "high",
	}
	review := &model.AstraAgentReview{Id: 78, Number: 7, Verdict: "block", Summary: "blocked", BlockOn: "high"}
	pr, err := astraAgentReviewPostGateStatus(hook, review)
	if err != nil || pr == nil || pr.HeadSHA != "abc123def" {
		t.Fatalf("fallback gate failed: pr=%+v err=%v", pr, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if statusCalls != 1 || statusPayload["state"] != "failure" || statusPayload["context"] != astraAgentGateContext || statusAuth != "Bearer pat_fallback" {
		t.Fatalf("fallback status unexpected: calls=%d auth=%q payload=%+v", statusCalls, statusAuth, statusPayload)
	}
}

func TestAstraAgentP17EmailChannelValidationAndConfig(t *testing.T) {
	if got, ok := astraAgentNormalizeEmailList("Ops@Example.com, ops@example.com; admin@example.com"); !ok || got != "Ops@Example.com;admin@example.com" {
		t.Fatalf("email normalize = %q, %v", got, ok)
	}
	if _, ok := astraAgentNormalizeEmailList("not-an-email"); ok {
		t.Fatalf("invalid email accepted")
	}
	t.Setenv("ASTRA_AGENT_APPROVAL_WEBHOOK", "")
	t.Setenv("ASTRA_AGENT_NOTIFY_CHANNELS", `[{"type":"email","url":"ops@example.com; admin@example.com"},{"type":"webhook","url":"not-a-url"}]`)
	chs := astraAgentApprovalNotifyChannels()
	found := false
	for _, ch := range chs {
		if ch.Type == "email" {
			found = true
			if ch.URL != "ops@example.com;admin@example.com" {
				t.Fatalf("email channel url = %q", ch.URL)
			}
		}
		if ch.Type == "webhook" && ch.URL == "not-a-url" {
			t.Fatalf("invalid webhook should be filtered")
		}
	}
	if !found {
		t.Fatalf("email channel not loaded from env")
	}
}

func TestAstraAgentP17EmailChannelSMTP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	host, portText, _ := net.SplitHostPort(ln.Addr().String())
	port := 0
	_, _ = fmt.Sscanf(portText, "%d", &port)
	var mu sync.Mutex
	captured := ""
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
		writeLine := func(s string) { _, _ = rw.WriteString(s + "\r\n"); _ = rw.Flush() }
		writeLine("220 localhost ESMTP")
		inData := false
		var data strings.Builder
		for {
			line, err := rw.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if inData {
				if line == "." {
					inData = false
					mu.Lock()
					captured = data.String()
					mu.Unlock()
					writeLine("250 OK queued")
					continue
				}
				data.WriteString(line + "\n")
				continue
			}
			upper := strings.ToUpper(line)
			switch {
			case strings.HasPrefix(upper, "EHLO") || strings.HasPrefix(upper, "HELO"):
				writeLine("250-localhost")
				writeLine("250 OK")
			case strings.HasPrefix(upper, "MAIL FROM"):
				writeLine("250 OK")
			case strings.HasPrefix(upper, "RCPT TO"):
				writeLine("250 OK")
			case strings.HasPrefix(upper, "DATA"):
				inData = true
				writeLine("354 End data with <CR><LF>.<CR><LF>")
			case strings.HasPrefix(upper, "QUIT"):
				writeLine("221 Bye")
				return
			default:
				writeLine("250 OK")
			}
		}
	}()

	// 临时切换 common SMTP 全局配置，测试结束恢复
	origServer, origPort, origFrom := common.SMTPServer, common.SMTPPort, common.SMTPFrom
	origAccount, origToken := common.SMTPAccount, common.SMTPToken
	origSSL, origStartTLS := common.SMTPSSLEnabled, common.SMTPStartTLSEnabled
	common.OptionMapRWMutex.Lock()
	if common.OptionMap == nil {
		common.OptionMap = map[string]string{}
	}
	origOption, hadOption := common.OptionMap["EmailProvider"]
	common.OptionMap["EmailProvider"] = "smtp"
	common.OptionMapRWMutex.Unlock()
	common.SMTPServer, common.SMTPPort, common.SMTPFrom = host, port, "noreply@example.com"
	common.SMTPAccount, common.SMTPToken = "", ""
	common.SMTPSSLEnabled, common.SMTPStartTLSEnabled = false, false
	defer func() {
		common.SMTPServer, common.SMTPPort, common.SMTPFrom = origServer, origPort, origFrom
		common.SMTPAccount, common.SMTPToken = origAccount, origToken
		common.SMTPSSLEnabled, common.SMTPStartTLSEnabled = origSSL, origStartTLS
		common.OptionMapRWMutex.Lock()
		if hadOption {
			common.OptionMap["EmailProvider"] = origOption
		} else {
			delete(common.OptionMap, "EmailProvider")
		}
		common.OptionMapRWMutex.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := astraAgentSendEmailChannel(ctx, "ops@example.com;admin@example.com", "队列告警测试", "告警详情行1\n告警详情行2"); err != nil {
		t.Fatalf("send email failed: %v", err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		body := captured
		mu.Unlock()
		if body != "" {
			if !strings.Contains(body, "To: ops@example.com;admin@example.com") || !strings.Contains(body, "Subject: =?UTF-8?B?") || !strings.Contains(body, "告警详情行1") {
				t.Fatalf("unexpected email content: %s", body)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("smtp server did not capture email")
}
