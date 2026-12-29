package common

import (
	"context"
	"net"
	"net/url"
	"testing"
)

func TestIsPublicIPRejectsExtraSpecialRanges(t *testing.T) {
	for _, raw := range []string{
		"127.0.0.1", "10.0.0.1", "169.254.169.254", "100.64.0.1",
		"::1", "fc00::1", "fe80::1", "2002:7f00:1::", "64:ff9b:1::1",
	} {
		if IsPublicIP(net.ParseIP(raw)) {
			t.Fatalf("expected private/reserved IP: %s", raw)
		}
	}
	for _, raw := range []string{"8.8.8.8", "93.184.216.34", "2606:4700:4700::1111"} {
		if !IsPublicIP(net.ParseIP(raw)) {
			t.Fatalf("expected public IP: %s", raw)
		}
	}
}

func TestValidateStrictFetchURL(t *testing.T) {
	ctx := context.Background()
	blocked := []string{
		"http://localhost/", "http://metadata.google.internal/", "http://127.0.0.1/",
		"http://[::1]/", "http://169.254.169.254/latest/meta-data/", "http://user:pass@8.8.8.8/",
		"http://8.8.8.8:8080/", "ftp://8.8.8.8/", "file:///etc/passwd", "http://[fe80::1%25eth0]/",
	}
	for _, raw := range blocked {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("parse %s: %v", raw, err)
		}
		if err := ValidateStrictFetchURL(ctx, u); err == nil {
			t.Fatalf("expected URL to be blocked: %s", raw)
		}
	}
	u, _ := url.Parse("https://8.8.8.8/")
	if err := ValidateStrictFetchURL(ctx, u); err != nil {
		t.Fatalf("public literal URL should pass: %v", err)
	}
}
