package controller

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

type astraKeyProbeResult struct {
	Index     int    `json:"index"`
	KeyHint   string `json:"key_hint"`
	Outcome   string `json:"outcome"` // passed / failed / inconclusive
	Status    int    `json:"status,omitempty"`
	LatencyMs int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

func astraKeyHint(key string) string {
	key = strings.TrimSpace(key)
	if len(key) <= 8 {
		return "…"
	}
	return "…" + key[len(key)-4:]
}

// astraProbeChannelKey 对单个 key 做主动探活（对标 GPT-Load credential probe）：
// 2xx -> passed；401/403 -> failed；429/5xx/超时/网络错误 -> inconclusive（不误伤）。
func astraProbeChannelKey(ctx context.Context, baseURL, key string, timeout time.Duration, client *http.Client) (outcome string, status int, latency int64, errMsg string) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return "inconclusive", 0, 0, "渠道未配置 base_url 且无默认地址"
	}
	probeURL := baseURL + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
	if err != nil {
		return "failed", 0, 0, err.Error()
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(key))
	req.Header.Set("x-api-key", strings.TrimSpace(key))
	req.Header.Set("Accept", "application/json")
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	started := time.Now()
	resp, err := client.Do(req)
	latency = time.Since(started).Milliseconds()
	if err != nil {
		return "inconclusive", 0, latency, astraTruncate(err.Error(), 300)
	}
	defer resp.Body.Close()
	status = resp.StatusCode
	switch {
	case status >= 200 && status < 300:
		return "passed", status, latency, ""
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return "failed", status, latency, "上游拒绝凭证（HTTP " + strconv.Itoa(status) + "）"
	default:
		return "inconclusive", status, latency, "上游状态 HTTP " + strconv.Itoa(status)
	}
}

func astraProbeChannelKeysFor(channel *model.Channel, indices []int, timeout time.Duration) []astraKeyProbeResult {
	keys := channel.GetKeys()
	results := make([]astraKeyProbeResult, 0, len(keys))
	if len(indices) == 0 {
		for i := range keys {
			if len(results) >= 64 {
				break
			}
			indices = append(indices, i)
		}
	}
	for _, idx := range indices {
		if idx < 0 || idx >= len(keys) {
			continue
		}
		key := strings.TrimSpace(keys[idx])
		if key == "" {
			continue
		}
		// 同 Key 在渠道 Key 池里先按原 kid 解析健康索引，这里按原始顺序记录。
		res := astraKeyProbeResult{Index: idx, KeyHint: astraKeyHint(key)}
		outcome, status, latency, errMsg := astraProbeChannelKey(context.Background(), channel.GetBaseURL(), key, timeout, nil)
		res.Outcome, res.Status, res.LatencyMs, res.Error = outcome, status, latency, errMsg
		results = append(results, res)
	}
	return results
}

// AstraProbeChannelKeys 主动探活渠道的一个或多个 Key，并在 passed 时调用恢复钩子。
func AstraProbeChannelKeys(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "渠道 id 无效"})
		return
	}
	channel, err := model.GetChannelById(id, true)
	if err != nil || channel == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "渠道不存在"})
		return
	}
	var req struct {
		KeyIndices []int `json:"key_indices"`
		TimeoutSec int   `json:"timeout_sec"`
	}
	_ = c.ShouldBindJSON(&req)
	timeout := 8 * time.Second
	if req.TimeoutSec > 0 && req.TimeoutSec <= 30 {
		timeout = time.Duration(req.TimeoutSec) * time.Second
	}
	results := astraProbeChannelKeysFor(channel, req.KeyIndices, timeout)
	passed, failed, inconclusive := 0, 0, 0
	for i := range results {
		switch results[i].Outcome {
		case "passed":
			passed++
			if len(channel.GetKeys()) > 1 {
				model.RecordKeySuccess(channel.Id, results[i].Index)
			}
		case "failed":
			failed++
		default:
			inconclusive++
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"channel_id": channel.Id, "total": len(results), "passed": passed, "failed": failed,
		"inconclusive": inconclusive, "results": results,
	}})
}
