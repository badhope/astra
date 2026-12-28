package middleware

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func runParamCompat(t *testing.T, contentType string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(ParamCompatGuard())
	r.POST("/v1/test", func(c *gin.Context) {
		got, _ := io.ReadAll(c.Request.Body)
		c.Data(http.StatusOK, "application/json", got)
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/test", bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestParamCompatGuardStripsNeutralParams(t *testing.T) {
	rec := runParamCompat(t, "application/json", []byte(`{"model":"m","messages":[],"temperature":0.7,"frequency_penalty":0,"stop":[]}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	got := rec.Body.String()
	if strings.Contains(got, "frequency_penalty") || strings.Contains(got, "stop") {
		t.Fatalf("neutral params not stripped: %s", got)
	}
	if !strings.Contains(got, "temperature") {
		t.Fatalf("unrelated param lost: %s", got)
	}
	if strings.Contains(got, "0.7") == false {
		t.Fatalf("temperature value lost: %s", got)
	}
}

func TestParamCompatGuardPreservesExplicitValues(t *testing.T) {
	body := []byte(`{"model":"m","stop":["END"],"logprobs":true}`)
	rec := runParamCompat(t, "application/json", body)
	if rec.Body.String() != string(body) {
		t.Fatalf("explicit values changed: %s", rec.Body.String())
	}
}

func TestParamCompatGuardSkipsNonJSONContentTypes(t *testing.T) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("frequency_penalty", "0")
	_ = mw.Close()
	rec := runParamCompat(t, mw.FormDataContentType(), buf.Bytes())
	if rec.Body.String() != buf.String() {
		t.Fatalf("multipart body changed")
	}
}

func TestParamCompatGuardSkipsOversizedBody(t *testing.T) {
	payload := `{"model":"m","frequency_penalty":0,"pad":"` + strings.Repeat("a", paramCompatMaxBodyBytes) + `"}`
	body := []byte(payload)
	rec := runParamCompat(t, "application/json", body)
	if rec.Body.String() != payload {
		t.Fatalf("oversized body should pass through unchanged, got len=%d", rec.Body.Len())
	}
	if !strings.Contains(rec.Body.String(), "frequency_penalty") {
		t.Fatalf("oversized payload should not be rewritten")
	}
}
