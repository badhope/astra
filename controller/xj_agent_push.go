package controller

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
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

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

type xjAgentPushPayload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
	Tag   string `json:"tag,omitempty"`
}

var (
	xjAgentPushHTTPClient = &http.Client{Timeout: 10 * time.Second}
	xjAgentPushDo         = func(req *http.Request) (*http.Response, error) {
		return xjAgentPushHTTPClient.Do(req)
	}
)

const (
	xjAgentPushTTL             = 86400
	xjAgentPushMaxEndpointLen  = 2048
	xjAgentPushDefaultLink     = "/notifications"
	xjAgentPushVAPIDDefaultSub = "mailto:push@astra.badhope.top"
)

func xjAgentPushTruncateRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + "…"
}

func xjAgentPushNormalizeHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
}

// xjAgentPushHostAllowed 只允许主流浏览器厂商的推送服务域名，避免用户提交任意 URL 造成服务端 SSRF。
func xjAgentPushHostAllowed(host string) bool {
	host = xjAgentPushNormalizeHost(host)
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
	if extra := strings.TrimSpace(common.AgentEnv("XJ_AGENT_PUSH_EXTRA_HOSTS")); extra != "" {
		for _, item := range strings.Split(extra, ",") {
			if xjAgentPushNormalizeHost(item) == host {
				return true
			}
		}
	}
	return false
}

func xjAgentPushValidateEndpoint(endpoint string) (string, error) {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" || len(endpoint) > xjAgentPushMaxEndpointLen {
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
	if !xjAgentPushHostAllowed(u.Hostname()) {
		return "", errors.New("不支持的浏览器推送服务")
	}
	return endpoint, nil
}

func xjAgentPushOrigin(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", errors.New("推送订阅地址格式无效")
	}
	return u.Scheme + "://" + u.Host, nil
}

func xjAgentPushDecodeBase64URL(raw string) ([]byte, error) {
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

func xjAgentPushValidateSubscriptionKeys(p256dh, auth string) error {
	uaPub, err := xjAgentPushDecodeBase64URL(p256dh)
	if err != nil || len(uaPub) != 65 {
		return errors.New("浏览器推送公钥无效")
	}
	if _, err := ecdh.P256().NewPublicKey(uaPub); err != nil {
		return errors.New("浏览器推送公钥无效")
	}
	secret, err := xjAgentPushDecodeBase64URL(auth)
	if err != nil || len(secret) != 16 {
		return errors.New("浏览器推送认证密钥无效")
	}
	return nil
}

func xjAgentPushHKDFExtract(salt, ikm []byte) []byte {
	if len(salt) == 0 {
		salt = make([]byte, sha256.Size)
	}
	mac := hmac.New(sha256.New, salt)
	mac.Write(ikm)
	return mac.Sum(nil)
}

func xjAgentPushHKDFExpand(prk, info []byte, length int) []byte {
	out := make([]byte, 0, length+sha256.Size)
	var prev []byte
	for counter := byte(1); len(out) < length; counter++ {
		mac := hmac.New(sha256.New, prk)
		mac.Write(prev)
		mac.Write(info)
		mac.Write([]byte{counter})
		prev = mac.Sum(nil)
		out = append(out, prev...)
	}
	return out[:length]
}

// xjAgentPushEncryptPayload 按 RFC 8291 / RFC 8188 生成单条 aes128gcm 推送请求体。
func xjAgentPushEncryptPayload(uaPub, authSecret, plaintext []byte) ([]byte, error) {
	receiver, err := ecdh.P256().NewPublicKey(uaPub)
	if err != nil {
		return nil, fmt.Errorf("解析订阅公钥失败: %w", err)
	}
	if len(authSecret) != 16 {
		return nil, errors.New("认证密钥长度无效")
	}
	ephemeral, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	asPub := ephemeral.PublicKey().Bytes()
	ecdhSecret, err := ephemeral.ECDH(receiver)
	if err != nil {
		return nil, fmt.Errorf("协商推送密钥失败: %w", err)
	}
	keyInfo := make([]byte, 0, len("WebPush: info\x00")+len(uaPub)+len(asPub))
	keyInfo = append(keyInfo, []byte("WebPush: info\x00")...)
	keyInfo = append(keyInfo, uaPub...)
	keyInfo = append(keyInfo, asPub...)
	prkKey := xjAgentPushHKDFExtract(authSecret, ecdhSecret)
	ikm := xjAgentPushHKDFExpand(prkKey, keyInfo, 32)
	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}
	prk := xjAgentPushHKDFExtract(salt, ikm)
	cek := xjAgentPushHKDFExpand(prk, []byte("Content-Encoding: aes128gcm\x00"), 16)
	nonce := xjAgentPushHKDFExpand(prk, []byte("Content-Encoding: nonce\x00"), 12)
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	record := make([]byte, 0, len(plaintext)+1)
	record = append(record, plaintext...)
	record = append(record, 0x02)
	ciphertext := gcm.Seal(nil, nonce, record, nil)
	const rs = 4096
	headerLen := 16 + 4 + 1 + len(asPub)
	body := make([]byte, 0, headerLen+len(ciphertext))
	body = append(body, salt...)
	var rsBuf [4]byte
	binary.BigEndian.PutUint32(rsBuf[:], rs)
	body = append(body, rsBuf[:]...)
	body = append(body, byte(len(asPub)))
	body = append(body, asPub...)
	body = append(body, ciphertext...)
	return body, nil
}

// xjAgentPushBuildVAPIDJWT 生成 RFC 8292 VAPID 鉴权令牌（ES256，原始 R||S 签名）。
func xjAgentPushBuildVAPIDJWT(priv *ecdsa.PrivateKey, origin string, now time.Time) (string, error) {
	if priv == nil {
		return "", errors.New("VAPID 私钥为空")
	}
	if origin == "" {
		return "", errors.New("推送服务来源为空")
	}
	subject := strings.TrimSpace(common.AgentEnv("XJ_AGENT_PUSH_VAPID_SUBJECT"))
	if subject == "" {
		subject = xjAgentPushVAPIDDefaultSub
	}
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, err := json.Marshal(map[string]any{
		"aud": origin,
		"exp": now.Add(12 * time.Hour).Unix(),
		"sub": subject,
	})
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(claims)
	signingInput := header + "." + payload
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, priv, digest[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func xjAgentPushMarshalPayload(title, body, link, tag string) ([]byte, error) {
	link = strings.TrimSpace(link)
	if link == "" || !strings.HasPrefix(link, "/") {
		// 只允许站内相对路径；外链一律回落到通知中心，避免服务工作线程跳去不可信站点。
		link = xjAgentPushDefaultLink
	}
	p := xjAgentPushPayload{
		Title: xjAgentPushTruncateRunes(title, 120),
		Body:  xjAgentPushTruncateRunes(body, 320),
		URL:   xjAgentPushTruncateRunes(link, 400),
		Tag:   xjAgentPushTruncateRunes(tag, 60),
	}
	return json.Marshal(p)
}

func xjAgentPushSendToSubscription(publicKey string, priv *ecdsa.PrivateKey, sub *model.XjAgentPushSubscription, payload []byte) (int, error) {
	if sub == nil {
		return 0, errors.New("订阅为空")
	}
	endpoint, err := xjAgentPushValidateEndpoint(sub.Endpoint)
	if err != nil {
		return 0, err
	}
	origin, err := xjAgentPushOrigin(endpoint)
	if err != nil {
		return 0, err
	}
	uaPub, err := xjAgentPushDecodeBase64URL(sub.P256dh)
	if err != nil {
		return 0, errors.New("订阅公钥格式无效")
	}
	authSecret, err := xjAgentPushDecodeBase64URL(sub.Auth)
	if err != nil || len(authSecret) != 16 {
		return 0, errors.New("订阅认证密钥格式无效")
	}
	body, err := xjAgentPushEncryptPayload(uaPub, authSecret, payload)
	if err != nil {
		return 0, err
	}
	jwt, err := xjAgentPushBuildVAPIDJWT(priv, origin, time.Now())
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "vapid t="+jwt+", k="+publicKey)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", fmt.Sprintf("%d", xjAgentPushTTL))
	req.Header.Set("Urgency", "normal")
	req.Header.Set("User-Agent", "Astra-WebPush/1.0")
	resp, err := xjAgentPushDo(req)
	if err != nil {
		return 0, fmt.Errorf("推送请求失败: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		model.MarkXjAgentPushSubscriptionResult(sub.Id, true, "")
		return resp.StatusCode, nil
	}
	msg := fmt.Sprintf("推送服务返回 HTTP %d", resp.StatusCode)
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		// 订阅已被浏览器/推送服务注销，直接清理。
		_ = model.DeleteXjAgentPushSubscriptionByID(sub.Id)
		model.MarkXjAgentPushSubscriptionResult(sub.Id, false, msg)
		return resp.StatusCode, errors.New("订阅已失效，已自动清理")
	}
	model.MarkXjAgentPushSubscriptionResult(sub.Id, false, msg)
	return resp.StatusCode, errors.New(msg)
}

// xjAgentPushNotifyUser 异步向用户的浏览器订阅推送一条通知；没有订阅时不产生任何后台任务。
func xjAgentPushNotifyUser(userId int, title, body, link, tag string) {
	if userId <= 0 {
		return
	}
	subs, err := model.ListXjAgentPushSubscriptionsByUser(userId)
	if err != nil || len(subs) == 0 {
		return
	}
	pub, priv, err := model.GetOrCreateXjAgentPushVAPIDKeys()
	if err != nil {
		log.Printf("web push keys unavailable: %v", err)
		return
	}
	payload, err := xjAgentPushMarshalPayload(title, body, link, tag)
	if err != nil {
		return
	}
	for _, sub := range subs {
		s := *sub
		go func() {
			if _, err := xjAgentPushSendToSubscription(pub, priv, &s, payload); err != nil {
				log.Printf("web push delivery failed for user=%d sub=%d: %v", userId, s.Id, err)
			}
		}()
	}
}

func xjAgentPushSendSync(userId int, title, body, link, tag string) (sent, failed int, firstErr string) {
	subs, err := model.ListXjAgentPushSubscriptionsByUser(userId)
	if err != nil {
		return 0, 0, "读取推送订阅失败"
	}
	if len(subs) == 0 {
		return 0, 0, "尚未开启浏览器推送"
	}
	pub, priv, err := model.GetOrCreateXjAgentPushVAPIDKeys()
	if err != nil {
		return 0, len(subs), "推送服务尚未就绪"
	}
	payload, err := xjAgentPushMarshalPayload(title, body, link, tag)
	if err != nil {
		return 0, len(subs), "通知内容无效"
	}
	if len(subs) > 5 {
		subs = subs[:5]
	}
	for _, sub := range subs {
		if _, err := xjAgentPushSendToSubscription(pub, priv, sub, payload); err != nil {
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

func xjAgentPushDTO(sub *model.XjAgentPushSubscription) gin.H {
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

// XjAgentPushConfig 返回当前用户浏览器推送配置（VAPID 公钥可在浏览器端公开）。
func XjAgentPushConfig(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	pub, _, err := model.GetOrCreateXjAgentPushVAPIDKeys()
	if err != nil {
		log.Printf("web push config error: %v", err)
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
			"enabled": false, "public_key": "", "subscriptions": model.CountXjAgentPushSubscriptionsByUser(userId),
		}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"enabled":       true,
		"public_key":    pub,
		"subscriptions": model.CountXjAgentPushSubscriptionsByUser(userId),
	}})
}

type xjAgentPushSubscribeRequest struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// XjAgentPushSubscribe 保存当前浏览器的 PushSubscription。
func XjAgentPushSubscribe(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	var req xjAgentPushSubscribeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "订阅参数格式错误"})
		return
	}
	endpoint, err := xjAgentPushValidateEndpoint(req.Endpoint)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	if err := xjAgentPushValidateSubscriptionKeys(req.Keys.P256dh, req.Keys.Auth); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	sub, err := model.SaveXjAgentPushSubscription(userId, endpoint, req.Keys.P256dh, req.Keys.Auth, c.Request.UserAgent())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存推送订阅失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"id":            sub.Id,
		"host":          xjAgentPushDTO(sub)["host"],
		"subscriptions": model.CountXjAgentPushSubscriptionsByUser(userId),
	}})
}

type xjAgentPushUnsubscribeRequest struct {
	Endpoint string `json:"endpoint"`
}

// XjAgentPushUnsubscribe 取消当前浏览器订阅。
func XjAgentPushUnsubscribe(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	var req xjAgentPushUnsubscribeRequest
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Endpoint) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "订阅参数格式错误"})
		return
	}
	deleted, err := model.DeleteXjAgentPushSubscriptionByEndpoint(userId, req.Endpoint)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "取消推送订阅失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"deleted":       deleted,
		"subscriptions": model.CountXjAgentPushSubscriptionsByUser(userId),
	}})
}

// XjAgentPushList 列出当前用户已绑定的推送设备（仅返回推送服务域名，不暴露完整 endpoint 与密钥）。
func XjAgentPushList(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	subs, err := model.ListXjAgentPushSubscriptionsByUser(userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取推送订阅失败"})
		return
	}
	items := make([]gin.H, 0, len(subs))
	for _, sub := range subs {
		items = append(items, xjAgentPushDTO(sub))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": items, "count": len(items)}})
}

type xjAgentPushTestRequest struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// XjAgentPushTest 向当前用户自己的订阅设备发送一条测试推送。
func XjAgentPushTest(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	var req xjAgentPushTestRequest
	_ = c.ShouldBindJSON(&req)
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "Astra 测试通知"
	}
	body := strings.TrimSpace(req.Body)
	if body == "" {
		body = "浏览器推送已配置成功，Agent 任务完成、审批等待和工单回复会实时提醒你。"
	}
	sent, failed, firstErr := xjAgentPushSendSync(userId, title, body, xjAgentPushDefaultLink, "push_test")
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
