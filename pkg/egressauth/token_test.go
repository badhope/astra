package egressauth

import (
	"strings"
	"testing"
	"time"
)

func TestSignVerify(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	now := time.Now()
	tok, err := Sign(secret, Claims{TaskID: 42, Domains: []string{"API.Example.com.", "api.example.com", "cdn.example.org"}, ExpiresAt: now.Add(time.Hour).Unix()})
	if err != nil {
		t.Fatal(err)
	}
	c, err := Verify(secret, tok, now)
	if err != nil {
		t.Fatal(err)
	}
	if c.TaskID != 42 || len(c.Domains) != 2 || c.Domains[0] != "api.example.com" {
		t.Fatalf("unexpected claims: %+v", c)
	}
	if _, err := Verify(secret, tok+".x", now); err == nil {
		t.Fatal("tampered token accepted")
	}
	if _, err := Verify([]byte("another-secret-0123456789"), tok, now); err == nil {
		t.Fatal("wrong secret accepted")
	}
	if _, err := Verify(secret, tok, now.Add(2*time.Hour)); err == nil {
		t.Fatal("expired token accepted")
	}
	if _, err := Sign(secret, Claims{TaskID: 1, ExpiresAt: now.Add(-time.Second).Unix()}); err == nil {
		t.Fatal("expired sign accepted")
	}
}

func TestNormalizeDomains(t *testing.T) {
	got, err := NormalizeDomains([]string{" api.example.com ", ".cdn.example.org", "api.example.com"})
	if err != nil || len(got) != 2 || got[0] != "api.example.com" || got[1] != "cdn.example.org" {
		t.Fatalf("unexpected normalize result: %v %v", got, err)
	}
	for _, bad := range []string{"localhost", "intranet", "127.0.0.1", "10.0.0.1", "http://example.com", "example.com/path", "*.example.com", "example.com:443", "foo.local", "a..b.com", "-bad.example.com", "bad-.example.com", "123.456"} {
		if _, err := NormalizeDomains([]string{bad}); err == nil {
			t.Fatalf("%q should be rejected", bad)
		}
	}
	many := make([]string, 0, MaxExtraDomains+1)
	for i := 0; i <= MaxExtraDomains; i++ {
		many = append(many, "d"+strings.Repeat("a", i+1)+".example.com")
	}
	if _, err := NormalizeDomains(many); err == nil {
		t.Fatal("too many domains accepted")
	}
}
