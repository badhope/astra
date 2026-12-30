package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/badhope/astra/model"
	"github.com/stretchr/testify/assert"
)

func TestAstraProbeChannelKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer good-key-123456" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":[]}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	out, code, _, _ := astraProbeChannelKey(t.Context(), srv.URL, "good-key-123456", 2*time.Second, srv.Client())
	assert.Equal(t, "passed", out)
	assert.Equal(t, http.StatusOK, code)
	out, code, _, _ = astraProbeChannelKey(t.Context(), srv.URL, "bad-key-999999", 2*time.Second, srv.Client())
	assert.Equal(t, "failed", out)
	assert.Equal(t, http.StatusUnauthorized, code)
	keys := []string{"good-key-123456", "bad-key-999999"}
	ch := &model.Channel{Id: 77, Key: "good-key-123456\nbad-key-999999", Keys: keys}
	base := srv.URL
	ch.BaseURL = &base
	results := astraProbeChannelKeysFor(ch, nil, 2*time.Second)
	assert.Len(t, results, 2)
	assert.Equal(t, "passed", results[0].Outcome)
	assert.Equal(t, "failed", results[1].Outcome)
}
