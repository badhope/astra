package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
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
