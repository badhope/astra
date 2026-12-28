package middleware

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestDecompressRequestClearsCompressedContentLength(t *testing.T) {
	gin.SetMode(gin.TestMode)
	payload := []byte(`{"model":"m","messages":[{"role":"user","content":"hello"}]}`)
	var compressed bytes.Buffer
	zw := gzip.NewWriter(&compressed)
	if _, err := zw.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}

	var gotBody []byte
	var gotLength int64
	var gotHeader string
	r := gin.New()
	r.Use(DecompressRequestMiddleware())
	r.POST("/v1/chat/completions", func(c *gin.Context) {
		gotBody, _ = io.ReadAll(c.Request.Body)
		gotLength = c.Request.ContentLength
		gotHeader = c.Request.Header.Get("Content-Length")
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(compressed.Bytes()))
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set("Content-Length", "1")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if !bytes.Equal(gotBody, payload) {
		t.Fatalf("body=%q", gotBody)
	}
	if gotLength != -1 {
		t.Fatalf("ContentLength=%d, want -1 for decompressed stream", gotLength)
	}
	if gotHeader != "" {
		t.Fatalf("Content-Length header=%q, want empty", gotHeader)
	}
}
