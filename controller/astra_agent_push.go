package controller

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

type astraAgentPushPayload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
	Tag   string `json:"tag,omitempty"`
}

var (
	astraAgentPushHTTPClient = &http.Client{Timeout: 10 * time.Second}
	astraAgentPushDo         = func(req *http.Request) (*http.Response, error) {
		return astraAgentPushHTTPClient.Do(req)
	}
)

const (
	astraAgentPushTTL             = 86400
	astraAgentPushMaxEndpointLen  = 2048
	astraAgentPushDefaultLink     = "/notifications"
	astraAgentPushVAPIDDefaultSub = "mailto:push@astra.badhope.top"
)

func astraAgentPushTruncateRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + "…"
}

func astraAgentPushNormalizeHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
}

// astraAgentPushHostAllowed 只允许主流浏览器厂商的推送服务域名，避免用户提交任意 URL 造成服务端 SSRF。
func astraAgentPushHostAllowed(host string) bool {
	host = astraAgentPushNormalizeHost(host)
	if host == "" {
		return false
	}
	switch host {
	case "fcm.googleapis.com", "android.googleapis.com", "web.push.apple.com", "updates.push.services.mozilla.com":
		return true
	}
	for _, suffix := range []string{".push.services.mozilla.com", ".notify.windows.com", ".push.apple.com"} {
		if strings.HasSuffix(host, suffix) && len(host) > len(suffix) {
			return true
		}
	}
	if extra := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_PUSH_EXTRA_HOSTS")); extra != "" {
		for _, item := range strings.Split(extra, ",") {
			if astraAgentPushNormalizeHost(item) == host {
				return true
			}
		}
	}
	return false
}

func astraAgentPushValidateEndpoint(endpoint string) (string, error) {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" || len(endpoint) > astraAgentPushMaxEndpointLen {
		return "", errors.New("推送订阅地址为空或过长")
	}
	for _, r := range endpoint {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("推送订阅地址格式无效")
		}
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return "", errors.New("推送订阅地址必须为 HTTPS")
	}
	if u.Port() != "" && u.Port() != "443" {
		return "", errors.New("推送订阅地址端口无效")
	}
	if !astraAgentPushHostAllowed(u.Hostname()) {
		return "", errors.New("不支持的浏览器推送服务")
	}
	return endpoint, nil
}

func astraAgentPushOrigin(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", errors.New("推送订阅地址格式无效")
	}
	return u.Scheme + "://" + u.Host, nil
}

func astraAgentPushDecodeBase64URL(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("empty key")
	}
	encoders := []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding}
	var lastErr error
	for _, enc := range encoders {
		b, err := enc.DecodeString(raw)
		if err == nil {
			return b, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func astraAgentPushValidateSubscriptionKeys(p256dh, auth string) error {
	uaPub, err := astraAgentPushDecodeBase64URL(p256dh)
	if err != nil || len(uaPub) != 65 {
		return errors.New("浏览器推送公钥无效")
	}
	if _, err := ecdh.P256().NewPublicKey(uaPub); err != nil {
		return errors.New("浏览器推送公钥无效")
	}
	secret, err := astraAgentPushDecodeBase64URL(auth)
	if err != nil || len(secret) != 16 {
		return errors.New("浏览器推送认证密钥无效")
	}
	return nil
}

// astraAgentPushVAPIDPrivateKey 将 P-256 私钥转为 webpush-go 需要的 base64url 原始标量。
func astraAgentPushVAPIDPrivateKey(priv *ecdsa.PrivateKey) (string, error) {
	if priv == nil || priv.D == nil {
		return "", errors.New("VAPID 私钥为空")
	}
	raw := make([]byte, 32)
	priv.D.FillBytes(raw)
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// astraAgentPushHTTPClient 让 webpush-go 复用既有测试钩子与超时客户端。
type astraAgentPushHTTPDoer struct{}

func (astraAgentPushHTTPDoer) Do(req *http.Request) (*http.Response, error) {
	return astraAgentPushDo(req)
}

func astraAgentPushMarshalPayload(title, body, link, tag string) ([]byte, error) {
	link = strings.TrimSpace(link)
	if link == "" || !strings.HasPrefix(link, "/") {
		// 只允许站内相对路径；外链一律回落到通知中心，避免服务工作线程跳去不可信站点。
		link = astraAgentPushDefaultLink
	}
	p := astraAgentPushPayload{
		Title: astraAgentPushTruncateRunes(title, 120),
		Body:  astraAgentPushTruncateRunes(body, 320),
		URL:   astraAgentPushTruncateRunes(link, 400),
		Tag:   astraAgentPushTruncateRunes(tag, 60),
	}
	return json.Marshal(p)
}

func astraAgentPushSendToSubscription(publicKey string, priv *ecdsa.PrivateKey, sub *model.AstraAgentPushSubscription, payload []byte) (int, error) {
	if sub == nil {
		return 0, errors.New("订阅为空")
	}
	endpoint, err := astraAgentPushValidateEndpoint(sub.Endpoint)
	if err != nil {
		return 0, err
	}
	if _, err := astraAgentPushOrigin(endpoint); err != nil {
		return 0, err
	}
	// 入库前和发送前都校验订阅密钥，避免损坏的旧数据进入加密流程。
	if err := astraAgentPushValidateSubscriptionKeys(sub.P256dh, sub.Auth); err != nil {
		return 0, err
	}
	privateKey, err := astraAgentPushVAPIDPrivateKey(priv)
	if err != nil {
		return 0, err
	}
	subject := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_PUSH_VAPID_SUBJECT"))
	if subject == "" {
		subject = astraAgentPushVAPIDDefaultSub
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	resp, err := webpush.SendNotificationWithContext(ctx, payload, &webpush.Subscription{
		Endpoint: endpoint,
		Keys: webpush.Keys{
			P256dh: sub.P256dh,
			Auth:   sub.Auth,
		},
	}, &webpush.Options{
		HTTPClient:      astraAgentPushHTTPDoer{},
		Subscriber:      subject,
		TTL:             astraAgentPushTTL,
		Urgency:         webpush.UrgencyNormal,
		VAPIDPublicKey:  publicKey,
		VAPIDPrivateKey: privateKey,
	})
	if err != nil {
		return 0, fmt.Errorf("推送请求失败: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		model.MarkAstraAgentPushSubscriptionResult(sub.Id, true, "")
		return resp.StatusCode, nil
	}
	msg := fmt.Sprintf("推送服务返回 HTTP %d", resp.StatusCode)
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		// 订阅已被浏览器/推送服务注销，直接清理。
		_ = model.DeleteAstraAgentPushSubscriptionByID(sub.Id)
		model.MarkAstraAgentPushSubscriptionResult(sub.Id, false, msg)
		return resp.StatusCode, errors.New("订阅已失效，已自动清理")
	}
	model.MarkAstraAgentPushSubscriptionResult(sub.Id, false, msg)
	return resp.StatusCode, errors.New(msg)
}

// astraAgentPushNotifyUser 异步向用户的浏览器订阅推送一条通知；没有订阅时不产生任何后台任务。
func astraAgentPushNotifyUser(userId int, title, body, link, tag string) {
	if userId <= 0 {
		return
	}
	subs, err := model.ListAstraAgentPushSubscriptionsByUser(userId)
	if err != nil || len(subs) == 0 {
		return
	}
	pub, priv, err := model.GetOrCreateAstraAgentPushVAPIDKeys()
	if err != nil {
		log.Printf("web push keys unavailable: %v", err)
		return
	}
	payload, err := astraAgentPushMarshalPayload(title, body, link, tag)
	if err != nil {
		return
	}
	for _, sub := range subs {
		s := *sub
		go func() {
			if _, err := astraAgentPushSendToSubscription(pub, priv, &s, payload); err != nil {
				log.Printf("web push delivery failed for user=%d sub=%d: %v", userId, s.Id, err)
			}
		}()
	}
}

func astraAgentPushSendSync(userId int, title, body, link, tag string) (sent, failed int, firstErr string) {
	subs, err := model.ListAstraAgentPushSubscriptionsByUser(userId)
	if err != nil {
		return 0, 0, "读取推送订阅失败"
	}
	if len(subs) == 0 {
		return 0, 0, "尚未开启浏览器推送"
	}
	pub, priv, err := model.GetOrCreateAstraAgentPushVAPIDKeys()
	if err != nil {
		return 0, len(subs), "推送服务尚未就绪"
	}
	payload, err := astraAgentPushMarshalPayload(title, body, link, tag)
	if err != nil {
		return 0, len(subs), "通知内容无效"
	}
	if len(subs) > 5 {
		subs = subs[:5]
	}
	for _, sub := range subs {
		if _, err := astraAgentPushSendToSubscription(pub, priv, sub, payload); err != nil {
			failed++
			if firstErr == "" {
				firstErr = err.Error()
			}
		} else {
			sent++
		}
	}
	return sent, failed, firstErr
}

func astraAgentPushDTO(sub *model.AstraAgentPushSubscription) gin.H {
	host := ""
	if u, err := url.Parse(sub.Endpoint); err == nil {
		host = u.Hostname()
	}
	return gin.H{
		"id":              sub.Id,
		"host":            host,
		"user_agent":      sub.UserAgent,
		"failure_count":   sub.FailureCount,
		"last_error":      sub.LastError,
		"last_success_at": sub.LastSuccessAt,
		"created_at":      sub.CreatedAt,
		"updated_at":      sub.UpdatedAt,
	}
}

// AstraAgentPushConfig 返回当前用户浏览器推送配置（VAPID 公钥可在浏览器端公开）。
func AstraAgentPushConfig(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	pub, _, err := model.GetOrCreateAstraAgentPushVAPIDKeys()
	if err != nil {
		log.Printf("web push config error: %v", err)
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
			"enabled": false, "public_key": "", "subscriptions": model.CountAstraAgentPushSubscriptionsByUser(userId),
		}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"enabled":       true,
		"public_key":    pub,
		"subscriptions": model.CountAstraAgentPushSubscriptionsByUser(userId),
	}})
}

type astraAgentPushSubscribeRequest struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// AstraAgentPushSubscribe 保存当前浏览器的 PushSubscription。
func AstraAgentPushSubscribe(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	var req astraAgentPushSubscribeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "订阅参数格式错误"})
		return
	}
	endpoint, err := astraAgentPushValidateEndpoint(req.Endpoint)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	if err := astraAgentPushValidateSubscriptionKeys(req.Keys.P256dh, req.Keys.Auth); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	sub, err := model.SaveAstraAgentPushSubscription(userId, endpoint, req.Keys.P256dh, req.Keys.Auth, c.Request.UserAgent())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存推送订阅失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"id":            sub.Id,
		"host":          astraAgentPushDTO(sub)["host"],
		"subscriptions": model.CountAstraAgentPushSubscriptionsByUser(userId),
	}})
}

type astraAgentPushUnsubscribeRequest struct {
	Endpoint string `json:"endpoint"`
}

// AstraAgentPushUnsubscribe 取消当前浏览器订阅。
func AstraAgentPushUnsubscribe(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	var req astraAgentPushUnsubscribeRequest
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Endpoint) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "订阅参数格式错误"})
		return
	}
	deleted, err := model.DeleteAstraAgentPushSubscriptionByEndpoint(userId, req.Endpoint)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "取消推送订阅失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"deleted":       deleted,
		"subscriptions": model.CountAstraAgentPushSubscriptionsByUser(userId),
	}})
}

// AstraAgentPushList 列出当前用户已绑定的推送设备（仅返回推送服务域名，不暴露完整 endpoint 与密钥）。
func AstraAgentPushList(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	subs, err := model.ListAstraAgentPushSubscriptionsByUser(userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取推送订阅失败"})
		return
	}
	items := make([]gin.H, 0, len(subs))
	for _, sub := range subs {
		items = append(items, astraAgentPushDTO(sub))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": items, "count": len(items)}})
}

type astraAgentPushTestRequest struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// AstraAgentPushTest 向当前用户自己的订阅设备发送一条测试推送。
func AstraAgentPushTest(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	var req astraAgentPushTestRequest
	_ = c.ShouldBindJSON(&req)
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "Astra 测试通知"
	}
	body := strings.TrimSpace(req.Body)
	if body == "" {
		body = "浏览器推送已配置成功，Agent 任务完成、审批等待和工单回复会实时提醒你。"
	}
	sent, failed, firstErr := astraAgentPushSendSync(userId, title, body, astraAgentPushDefaultLink, "push_test")
	msg := ""
	if sent > 0 {
		msg = "测试通知已发送"
		if failed > 0 {
			msg = fmt.Sprintf("已发送 %d 台设备，%d 台失败", sent, failed)
		}
	} else {
		msg = firstErr
		if msg == "" {
			msg = "推送发送失败"
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": sent > 0, "message": msg, "data": gin.H{
		"sent": sent, "failed": failed, "total": sent + failed, "at": common.GetTimestamp(),
	}})
}
