package controller

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/badhope/astra/model"
)

func TestGetResponseBodyRedactsChannelKeyFromRequestErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	rawURL := srv.URL + "/status?api_key=" + url.QueryEscape("sk-secret/value+1")
	srv.Close()

	channel := &model.Channel{Key: "sk-secret/value+1"}
	_, err := GetResponseBody(http.MethodGet, rawURL, channel, nil)
	if err == nil {
		t.Fatal("expected request error against closed server")
	}
	msg := err.Error()
	for _, leaked := range []string{"sk-secret/value+1", url.QueryEscape("sk-secret/value+1"), url.PathEscape("sk-secret/value+1")} {
		if strings.Contains(msg, leaked) {
			t.Fatalf("channel key leaked in error: %q", msg)
		}
	}
	if !strings.Contains(msg, "connect") && !strings.Contains(msg, "refused") {
		t.Fatalf("unexpected sanitized error: %q", msg)
	}
}

func TestGetResponseBodyRejectsOversizedResponse(t *testing.T) {
	big := strings.Repeat("a", maxChannelBillingResponseBytes+1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(big))
	}))
	defer srv.Close()

	channel := &model.Channel{Key: "sk-test"}
	_, err := GetResponseBody(http.MethodGet, srv.URL, channel, nil)
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("expected oversized response error, got %v", err)
	}
}
