package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
)

// P16：队列告警通知闭环（结构化告警、冷却、恢复、多实例防重）。
// 复用审批通知已有通道配置：环境变量 ASTRA_AGENT_NOTIFY_CHANNELS / legacy webhook / 数据库通知通道。

var astraAgentAlertKeyOrder = []string{
	"workers_offline",
	"workers_stale",
	"stale_leases",
	"queue_wait",
	"orphan_running",
}

var astraAgentAlertEvalRunning atomic.Bool

type astraAgentAlertItem struct {
	Key      string
	Message  string
	Severity string
}

func astraAgentAlertSeverity(key string) string {
	if key == "workers_offline" {
		return "critical"
	}
	return "warning"
}

// astraAgentQueueAlertItems 与 astraAgentQueueAlerts 同源的结构化告警，用于通知通道与状态表。
func astraAgentQueueAlertItems(stats *model.AstraAgentQueueStats) []astraAgentAlertItem {
	items := make([]astraAgentAlertItem, 0, 5)
	if stats == nil {
		return items
	}
	add := func(key, msg string) {
		items = append(items, astraAgentAlertItem{Key: key, Message: msg, Severity: astraAgentAlertSeverity(key)})
	}
	if stats.WorkersOnline == 0 {
		add("workers_offline", "未检测到在线 Worker，新任务可能不会被调度")
	}
	if stats.WorkersStale > 0 {
		add("workers_stale", fmt.Sprintf("有 %d 个 Worker 心跳超时（离线/失联）", stats.WorkersStale))
	}
	if stats.StaleLeases > 0 {
		add("stale_leases", fmt.Sprintf("有 %d 个任务租约已过期，等待自动回收/续跑", stats.StaleLeases))
	}
	if threshold := astraAgentQueueAlertSeconds(); stats.OldestQueuedSecs >= threshold {
		add("queue_wait", fmt.Sprintf("最老的排队任务已等待 %d 秒（阈值 %d 秒）", stats.OldestQueuedSecs, threshold))
	}
	if stats.Running > 0 && stats.RunningWorkers == 0 {
		add("orphan_running", "存在 running 任务但未归属任何 Worker，可能正在恢复")
	}
	return items
}

// astraAgentAlertCooldownSeconds 同一告警重复通知冷却（默认 1800 秒，合法 30–86400）。
func astraAgentAlertCooldownSeconds() int64 {
	const def = int64(1800)
	raw := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_ALERT_COOLDOWN_SECONDS"))
	if raw == "" {
		return def
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 30 || v > 86400 {
		return def
	}
	return v
}

// astraAgentAlertEvalSeconds 告警评估间隔（默认 30 秒，合法 5–3600）。
func astraAgentAlertEvalSeconds() int64 {
	const def = int64(30)
	raw := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_ALERT_EVAL_SECONDS"))
	if raw == "" {
		return def
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 5 || v > 3600 {
		return def
	}
	return v
}

// astraAgentEvaluateQueueAlerts 评估一次队列告警并维护状态表：
// - 新出现/冷却到期：原子抢占总通知并向所有已配置通道发送告警；
// - 持续活跃且冷却中：只刷新状态文案；
// - 从活跃恢复：原子标记并发送一次恢复通知。
func astraAgentEvaluateQueueAlerts(now int64) {
	if now <= 0 {
		now = time.Now().Unix()
	}
	stats, err := model.GetAstraAgentQueueStats(0)
	if err != nil || stats == nil {
		if err != nil {
			common.SysError("astra agent queue alert evaluate stats failed: " + err.Error())
		}
		return
	}
	activeByKey := make(map[string]astraAgentAlertItem, 6)
	for _, it := range astraAgentQueueAlertItems(stats) {
		activeByKey[it.Key] = it
	}
	cooldown := astraAgentAlertCooldownSeconds()
	for _, key := range astraAgentAlertKeyOrder {
		if it, ok := activeByKey[key]; ok {
			claimed, err := model.ClaimAstraAgentAlertNotify(key, it.Message, now, cooldown)
			if err != nil {
				common.SysError("astra agent alert claim failed: " + key + ": " + err.Error())
				continue
			}
			if claimed {
				astraNotifyQueueAlertInApp(it, false, stats, now)
				astraAgentSendQueueAlertNotifications(it, false, stats, now)
			} else if err := model.TouchAstraAgentAlertMessage(key, it.Message, now); err != nil {
				common.SysError("astra agent alert touch failed: " + key + ": " + err.Error())
			}
			continue
		}
		resolved, prevMsg, err := model.ResolveAstraAgentAlert(key, now)
		if err != nil {
			common.SysError("astra agent alert resolve failed: " + key + ": " + err.Error())
			continue
		}
		if resolved {
			if strings.TrimSpace(prevMsg) == "" {
				prevMsg = "告警已恢复"
			}
			it := astraAgentAlertItem{Key: key, Message: prevMsg, Severity: astraAgentAlertSeverity(key)}
			astraNotifyQueueAlertInApp(it, true, stats, now)
			astraAgentSendQueueAlertNotifications(it, true, stats, now)
		}
	}
}

func astraAgentQueueAlertNotifyText(it astraAgentAlertItem, resolved bool, stats *model.AstraAgentQueueStats, now int64, link string) string {
	var b strings.Builder
	title := "🚨 Astra Agent 队列告警"
	if resolved {
		title = "✅ Astra Agent 队列告警已恢复"
	}
	b.WriteString("**" + title + "**\n")
	b.WriteString("告警标识：" + it.Key + "（" + it.Severity + "）\n")
	if resolved {
		b.WriteString("原告警：" + it.Message + "\n")
	} else {
		b.WriteString("告警详情：" + it.Message + "\n")
	}
	if stats != nil {
		b.WriteString(fmt.Sprintf("队列：活跃 %d / 排队 %d / 运行中 %d / 等待审批 %d\n",
			stats.ActiveTotal, stats.Queued, stats.Running, stats.WaitingApproval))
		b.WriteString(fmt.Sprintf("Worker：在线 %d / 总数 %d / 失联 %d\n",
			stats.WorkersOnline, stats.WorkersTotal, stats.WorkersStale))
		b.WriteString(fmt.Sprintf("过期租约：%d；最老排队：%d 秒（阈值 %d 秒）\n",
			stats.StaleLeases, stats.OldestQueuedSecs, astraAgentQueueAlertSeconds()))
	}
	if now > 0 {
		b.WriteString("时间：" + time.Unix(now, 0).Format("2006-01-02 15:04:05") + "\n")
	}
	if link != "" {
		b.WriteString("管理台：" + link)
	}
	return strings.TrimSpace(b.String())
}

func astraAgentQueueAlertPayload(it astraAgentAlertItem, resolved bool, stats *model.AstraAgentQueueStats, now int64, link, title, text string) map[string]any {
	typ := "agent_queue_alert"
	if resolved {
		typ = "agent_queue_alert_resolved"
	}
	payload := map[string]any{
		"type":       typ,
		"alert_key":  it.Key,
		"message":    it.Message,
		"severity":   it.Severity,
		"active":     !resolved,
		"resolved":   resolved,
		"title":      title,
		"text":       text,
		"link":       link,
		"at":         now,
		"queue":      stats,
		"thresholds": map[string]any{"queue_alert_seconds": astraAgentQueueAlertSeconds()},
	}
	if stats != nil {
		payload["queued"] = stats.Queued
		payload["running"] = stats.Running
		payload["active_total"] = stats.ActiveTotal
		payload["waiting_approval"] = stats.WaitingApproval
		payload["workers_online"] = stats.WorkersOnline
		payload["workers_stale"] = stats.WorkersStale
		payload["stale_leases"] = stats.StaleLeases
		payload["oldest_queued_seconds"] = stats.OldestQueuedSecs
	}
	return payload
}

func astraAgentBuildQueueAlertNotifyRequest(ch astraAgentNotifyChannel, title, text string, payload map[string]any, resolved bool, link string) ([]byte, string, error) {
	template := "red"
	btnText := "打开管理台"
	if resolved {
		template = "green"
		btnText = "查看队列"
	}
	switch ch.Type {
	case "feishu", "lark":
		elements := []any{
			map[string]any{
				"tag":  "div",
				"text": map[string]any{"tag": "lark_md", "content": text},
			},
		}
		if link != "" {
			elements = append(elements, map[string]any{
				"tag": "action",
				"actions": []any{
					map[string]any{
						"tag":  "button",
						"type": "primary",
						"text": map[string]any{"tag": "plain_text", "content": btnText},
						"url":  link,
					},
				},
			})
		}
		card := map[string]any{
			"msg_type": "interactive",
			"card": map[string]any{
				"config": map[string]any{"wide_screen_mode": true},
				"header": map[string]any{
					"template": template,
					"title":    map[string]any{"tag": "plain_text", "content": title},
				},
				"elements": elements,
			},
		}
		if ch.Secret != "" {
			ts := strconv.FormatInt(time.Now().Unix(), 10)
			card["timestamp"] = ts
			card["sign"] = astraAgentFeishuSign(ts, ch.Secret)
		}
		raw, err := json.Marshal(card)
		return raw, ch.URL, err
	case "wecom", "wechat_work", "qywx":
		body := map[string]any{
			"msgtype":  "markdown",
			"markdown": map[string]any{"content": text},
		}
		raw, err := json.Marshal(body)
		return raw, ch.URL, err
	case "dingtalk", "ding":
		targetURL := ch.URL
		if ch.Secret != "" {
			ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
			sign := astraAgentDingTalkSign(ts, ch.Secret)
			u, err := url.Parse(targetURL)
			if err != nil {
				return nil, "", err
			}
			q := u.Query()
			q.Set("timestamp", ts)
			q.Set("sign", sign)
			u.RawQuery = q.Encode()
			targetURL = u.String()
		}
		body := map[string]any{
			"msgtype":  "markdown",
			"markdown": map[string]any{"title": title, "text": text},
		}
		raw, err := json.Marshal(body)
		return raw, targetURL, err
	default:
		raw, err := json.Marshal(payload)
		return raw, ch.URL, err
	}
}

// astraAgentSendQueueAlertNotifications 向所有已配置通知通道发送告警/恢复通知（并发、单通道 8 秒超时）。
func astraAgentSendQueueAlertNotifications(it astraAgentAlertItem, resolved bool, stats *model.AstraAgentQueueStats, now int64) {
	channels := astraAgentApprovalNotifyChannels()
	if len(channels) == 0 {
		return
	}
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("ASTRA_PUBLIC_BASE_URL")), "/")
	if base == "" {
		base = "https://astra.badhope.top"
	}
	link := base + "/admin?tab=agentops"
	title := "🚨 Astra Agent 队列告警"
	if resolved {
		title = "✅ Astra Agent 队列告警已恢复"
	}
	text := astraAgentQueueAlertNotifyText(it, resolved, stats, now, link)
	payload := astraAgentQueueAlertPayload(it, resolved, stats, now, link, title, text)
	var wg sync.WaitGroup
	for _, ch := range channels {
		ch := ch
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ch.Type == "email" {
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				defer cancel()
				if err := astraAgentSendEmailChannel(ctx, ch.URL, title, text); err != nil {
					common.SysError("astra agent queue alert email send failed: " + err.Error())
				}
				return
			}
			body, targetURL, err := astraAgentBuildQueueAlertNotifyRequest(ch, title, text, payload, resolved, link)
			if err != nil {
				common.SysError("astra agent queue alert build request failed: " + err.Error())
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
			if err != nil {
				common.SysError("astra agent queue alert create request failed: " + err.Error())
				return
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("User-Agent", "astra-agent-alert/0.0.190")
			if (ch.Type == "webhook" || ch.Type == "") && strings.TrimSpace(ch.Secret) != "" {
				req.Header.Set("X-Astra-Webhook-Secret", ch.Secret)
			}
			resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
			if err != nil {
				common.SysError("astra agent queue alert send failed: " + err.Error())
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				common.SysError(fmt.Sprintf("astra agent queue alert channel HTTP %d", resp.StatusCode))
			}
		}()
	}
	wg.Wait()
}
