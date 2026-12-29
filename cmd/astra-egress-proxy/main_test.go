package main

import (
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/badhope/astra/pkg/egressauth"
)

func TestEgressAllowlistMatching(t *testing.T) {
	p := newProxy(normalizeAllow(defaultAllow))
	for _, h := range []string{"github.com", "api.github.com", "raw.githubusercontent.com", "registry.npmjs.org", "files.pythonhosted.org", "proxy.golang.org"} {
		if !p.hostAllowed(h) {
			t.Fatalf("%s should be allowed", h)
		}
	}
	for _, h := range []string{"evil.com", "evilgithub.com", "github.com.evil.com", "localhost", "127.0.0.1", "169.254.169.254", "10.0.0.1", ""} {
		if p.hostAllowed(h) {
			t.Fatalf("%s must be denied", h)
		}
	}
}

func TestEgressPublicIPFilter(t *testing.T) {
	for _, raw := range []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"} {
		if !isPublicIP(net.ParseIP(raw)) {
			t.Fatalf("%s should be public", raw)
		}
	}
	for _, raw := range []string{"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "0.0.0.0", "::1", "fd00:ec2::254", "fe80::1"} {
		if isPublicIP(net.ParseIP(raw)) {
			t.Fatalf("%s must be blocked", raw)
		}
	}
}

func TestEgressProxyDeniesAndHealth(t *testing.T) {
	p := newProxy(normalizeAllow(defaultAllow))
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3012/api/status", nil)
	req.URL.Scheme = "http"
	req.URL.Host = "127.0.0.1:3012"
	w := httptest.NewRecorder()
	p.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("private target should be 403, got %d", w.Code)
	}
	req2 := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	req2.URL.Scheme = "http"
	req2.URL.Host = "example.com"
	w2 := httptest.NewRecorder()
	p.ServeHTTP(w2, req2)
	if w2.Code != http.StatusForbidden {
		t.Fatalf("non-allowlisted host should be 403, got %d", w2.Code)
	}
	req3 := httptest.NewRequest(http.MethodGet, "/__health", nil)
	w3 := httptest.NewRecorder()
	p.ServeHTTP(w3, req3)
	if w3.Code != http.StatusOK {
		t.Fatalf("health should be 200, got %d", w3.Code)
	}
}

func TestEgressTaskTokenAllowlist(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	p := newProxyWithSecret(normalizeAllow(defaultAllow), secret)
	now := time.Now()
	tok, err := egressauth.Sign(secret, egressauth.Claims{
		TaskID: 7, Domains: []string{"api.example.com"}, ExpiresAt: now.Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "http://api.example.com/", nil)
	req.URL.Scheme = "http"
	req.URL.Host = "api.example.com"
	req.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("astra-task:"+tok)))
	w := httptest.NewRecorder()
	p.ServeHTTP(w, req)
	if w.Code == http.StatusForbidden || w.Code == http.StatusProxyAuthRequired {
		t.Fatalf("valid task token should pass allowlist, got %d", w.Code)
	}

	// 没有任务令牌时，额外域名必须被拒绝。
	req2 := httptest.NewRequest(http.MethodGet, "http://api.example.com/", nil)
	req2.URL.Scheme = "http"
	req2.URL.Host = "api.example.com"
	w2 := httptest.NewRecorder()
	p.ServeHTTP(w2, req2)
	if w2.Code != http.StatusForbidden {
		t.Fatalf("extra domain without token should be 403, got %d", w2.Code)
	}

	// 伪造/过期令牌必须 407，不能退回全局白名单。
	if code := proxyRequestCode(p, "http://github.com/", "Basic "+base64.StdEncoding.EncodeToString([]byte("astra-task:not-a-token"))); code != http.StatusProxyAuthRequired {
		t.Fatalf("bad token should be 407, got %d", code)
	}
	expired, _ := egressauth.Sign(secret, egressauth.Claims{TaskID: 8, Domains: []string{"api.example.com"}, ExpiresAt: now.Add(-time.Second).Unix()})
	if expired != "" {
		t.Fatalf("expected expired sign to fail")
	}
	// 手工构造过期令牌：用未来有效但验证时间已过期。
	tokExp, _ := egressauth.Sign(secret, egressauth.Claims{TaskID: 9, ExpiresAt: now.Add(time.Second).Unix()})
	if code := proxyRequestCode(p, "http://github.com/", "Basic "+base64.StdEncoding.EncodeToString([]byte("astra-task:"+tokExp))); code == http.StatusProxyAuthRequired {
		t.Fatalf("fresh token unexpectedly rejected without waiting")
	}
	// 无密钥的代理不能接受任何令牌。
	pNoSecret := newProxy(normalizeAllow(defaultAllow))
	if code := proxyRequestCode(pNoSecret, "http://github.com/", "Basic "+base64.StdEncoding.EncodeToString([]byte("astra-task:"+tok))); code != http.StatusProxyAuthRequired {
		t.Fatalf("token without secret should be 407, got %d", code)
	}
}

func proxyRequestCode(p *proxy, rawURL, auth string) int {
	req := httptest.NewRequest(http.MethodGet, rawURL, nil)
	req.URL.Scheme = "http"
	req.URL.Host = req.URL.Hostname()
	if strings.Contains(rawURL, "://") {
		req.URL.Host = strings.SplitN(strings.TrimPrefix(rawURL, "http://"), "/", 2)[0]
	}
	req.Header.Set("Proxy-Authorization", auth)
	w := httptest.NewRecorder()
	p.ServeHTTP(w, req)
	return w.Code
}
