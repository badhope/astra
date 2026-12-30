package controller

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

// astraUsageEvent 是标准化的最小用量事件（对标 Lago/OpenMeter 的 usage event，不引入独立事件总线）。
type astraUsageEvent struct {
	EventID          string `json:"event_id"`
	IdempotencyKey   string `json:"idempotency_key"`
	Timestamp        int64  `json:"timestamp"`
	UserId           int    `json:"user_id"`
	Username         string `json:"username"`
	TokenId          int    `json:"token_id"`
	TokenName        string `json:"token_name"`
	Model            string `json:"model"`
	Group            string `json:"group"`
	ChannelId        int    `json:"channel_id"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	TotalTokens      int    `json:"total_tokens"`
	Quota            int    `json:"quota"`
	RequestId        string `json:"request_id"`
	IsStream         bool   `json:"is_stream"`
	UseTime          int    `json:"use_time"`
}

func astraUsageEventID(logID int) string {
	return fmt.Sprintf("log:%d", logID)
}

func astraUsageEventFromLog(l *model.Log) astraUsageEvent {
	if l == nil {
		return astraUsageEvent{}
	}
	return astraUsageEvent{
		EventID:          astraUsageEventID(l.Id),
		IdempotencyKey:   astraUsageEventID(l.Id),
		Timestamp:        l.CreatedAt,
		UserId:           l.UserId,
		Username:         l.Username,
		TokenId:          l.TokenId,
		TokenName:        l.TokenName,
		Model:            l.ModelName,
		Group:            l.Group,
		ChannelId:        l.ChannelId,
		PromptTokens:     l.PromptTokens,
		CompletionTokens: l.CompletionTokens,
		TotalTokens:      l.PromptTokens + l.CompletionTokens,
		Quota:            l.Quota,
		RequestId:        l.RequestId,
		IsStream:         l.IsStream,
		UseTime:          l.UseTime,
	}
}

func astraUsageEventsToCSV(events []astraUsageEvent) (string, error) {
	var b strings.Builder
	w := csv.NewWriter(&b)
	if err := w.Write([]string{"event_id", "idempotency_key", "timestamp", "user_id", "username", "token_id", "token_name", "model", "group", "channel_id", "prompt_tokens", "completion_tokens", "total_tokens", "quota", "request_id", "is_stream", "use_time"}); err != nil {
		return "", err
	}
	for _, e := range events {
		_ = w.Write([]string{
			e.EventID, e.IdempotencyKey, strconv.FormatInt(e.Timestamp, 10), strconv.Itoa(e.UserId), e.Username,
			strconv.Itoa(e.TokenId), e.TokenName, e.Model, e.Group, strconv.Itoa(e.ChannelId),
			strconv.Itoa(e.PromptTokens), strconv.Itoa(e.CompletionTokens), strconv.Itoa(e.TotalTokens),
			strconv.Itoa(e.Quota), e.RequestId, strconv.FormatBool(e.IsStream), strconv.Itoa(e.UseTime),
		})
	}
	w.Flush()
	return b.String(), w.Error()
}

// AstraUsageEventsExport 导出用量事件（游标分页；idempotency_key=log:<id> 可供外部计费系统去重）。
func AstraUsageEventsExport(c *gin.Context) {
	end := time.Now().Unix()
	start := end - 24*3600
	if v, err := strconv.ParseInt(c.Query("start"), 10, 64); err == nil && v > 0 {
		start = v
	}
	if v, err := strconv.ParseInt(c.Query("end"), 10, 64); err == nil && v > 0 {
		end = v
	}
	cursor, _ := strconv.Atoi(c.Query("cursor"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	modelName := strings.TrimSpace(c.Query("model"))
	tokenId, _ := strconv.Atoi(c.Query("token_id"))
	query := model.LOG_DB.Model(&model.Log{}).Where("type = ? AND created_at >= ? AND created_at < ? AND id > ?", model.LogTypeConsume, start, end, cursor)
	if modelName != "" {
		query = query.Where("model_name = ?", modelName)
	}
	if tokenId > 0 {
		query = query.Where("token_id = ?", tokenId)
	}
	var rows []*model.Log
	if err := query.Order("id asc").Limit(limit + 1).Find(&rows).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "导出用量事件失败：" + err.Error()})
		return
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	events := make([]astraUsageEvent, 0, len(rows))
	for _, r := range rows {
		events = append(events, astraUsageEventFromLog(r))
	}
	nextCursor := ""
	if hasMore && len(rows) > 0 {
		nextCursor = strconv.Itoa(rows[len(rows)-1].Id)
	}
	if strings.EqualFold(strings.TrimSpace(c.Query("format")), "csv") {
		text, err := astraUsageEventsToCSV(events)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "CSV 生成失败：" + err.Error()})
			return
		}
		c.Header("Content-Type", "text/csv; charset=utf-8")
		c.Header("Content-Disposition", "attachment; filename=astra-usage-events.csv")
		c.String(http.StatusOK, text)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"events": events, "next_cursor": nextCursor, "has_more": hasMore}})
}

type astraUsageReconcileRow struct {
	UserId           int    `json:"user_id"`
	Username         string `json:"username"`
	Model            string `json:"model"`
	Group            string `json:"group"`
	Requests         int64  `json:"requests"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	Quota            int64  `json:"quota"`
}

// AstraUsageReconcile 按北京时间自然日聚合消费日志，返回对账口径（请求数、token、quota）。
func AstraUsageReconcile(c *gin.Context) {
	date := strings.TrimSpace(c.Query("date"))
	if date == "" {
		date = time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01-02")
	}
	loc := time.FixedZone("CST", 8*3600)
	day, err := time.ParseInLocation("2006-01-02", date, loc)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "date 格式应为 YYYY-MM-DD"})
		return
	}
	start, end := day.Unix(), day.Add(24*time.Hour).Unix()
	var rows []astraUsageReconcileRow
	err = model.LOG_DB.Model(&model.Log{}).
		Select("user_id, username, model_name AS model, `group`, COUNT(*) AS requests, COALESCE(SUM(prompt_tokens),0) AS prompt_tokens, COALESCE(SUM(completion_tokens),0) AS completion_tokens, COALESCE(SUM(quota),0) AS quota").
		Where("type = ? AND created_at >= ? AND created_at < ?", model.LogTypeConsume, start, end).
		Group("user_id, username, model_name, `group`").
		Order("quota desc").Scan(&rows).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "用量对账失败：" + err.Error()})
		return
	}
	totals := map[string]any{"requests": int64(0), "prompt_tokens": int64(0), "completion_tokens": int64(0), "quota": int64(0)}
	for i := range rows {
		totals["requests"] = totals["requests"].(int64) + rows[i].Requests
		totals["prompt_tokens"] = totals["prompt_tokens"].(int64) + rows[i].PromptTokens
		totals["completion_tokens"] = totals["completion_tokens"].(int64) + rows[i].CompletionTokens
		totals["quota"] = totals["quota"].(int64) + rows[i].Quota
	}
	var duplicates int64
	_ = model.LOG_DB.Model(&model.Log{}).
		Select("COALESCE(SUM(c),0)").
		Table("(SELECT COUNT(*) AS c FROM logs WHERE type = ? AND created_at >= ? AND created_at < ? AND request_id <> '' GROUP BY request_id HAVING COUNT(*) > 1) t", model.LogTypeConsume, start, end).
		Scan(&duplicates).Error
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"date": date, "range_start": start, "range_end": end, "rows": rows, "totals": totals,
		"duplicate_request_id_groups": duplicates, "event_id_rule": "log:<id>", "idempotent": true,
	}})
}
