package controller

import (
	"bytes"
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
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func astraPushTestDB(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "token.key")
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, []byte(base64.StdEncoding.EncodeToString(key)), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ASTRA_TOKEN_KEY_FILE", keyFile)
	db, err := gorm.Open(sqlite.Open("file:"+filepath.Join(dir, "push.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Option{}, &model.AstraAgentPushSubscription{}); err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
}

func astraPushTestReceiver(t *testing.T) (*ecdh.PrivateKey, []byte, []byte) {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, auth); err != nil {
		t.Fatal(err)
	}
	return priv, priv.PublicKey().Bytes(), auth
}

func astraPushTestHKDFExtract(salt, ikm []byte) []byte {
	mac := hmac.New(sha256.New, salt)
	mac.Write(ikm)
	return mac.Sum(nil)
}

func astraPushTestHKDFExpand(prk, info []byte, length int) []byte {
	out := []byte{}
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

func astraPushTestDecrypt(t *testing.T, receiver *ecdh.PrivateKey, auth, body []byte) []byte {
	t.Helper()
	if len(body) < 21+65+16 {
		t.Fatalf("body too short: %d", len(body))
	}
	salt := body[:16]
	rs := binary.BigEndian.Uint32(body[16:20])
	if rs < 18 {
		t.Fatalf("invalid record size %d", rs)
	}
	idLen := int(body[20])
	if idLen != 65 || len(body) < 21+idLen+16 {
		t.Fatalf("invalid key id len %d body %d", idLen, len(body))
	}
	asPub := body[21 : 21+idLen]
	ct := body[21+idLen:]
	asKey, err := ecdh.P256().NewPublicKey(asPub)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := receiver.ECDH(asKey)
	if err != nil {
		t.Fatal(err)
	}
	uaPub := receiver.PublicKey().Bytes()
	keyInfo := append([]byte("WebPush: info\x00"), uaPub...)
	keyInfo = append(keyInfo, asPub...)
	prkKey := astraPushTestHKDFExtract(auth, shared)
	ikm := astraPushTestHKDFExpand(prkKey, keyInfo, 32)
	prk := astraPushTestHKDFExtract(salt, ikm)
	cek := astraPushTestHKDFExpand(prk, []byte("Content-Encoding: aes128gcm\x00"), 16)
	nonce := astraPushTestHKDFExpand(prk, []byte("Content-Encoding: nonce\x00"), 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		t.Fatalf("decrypt failed: %v", err)
	}
	if len(plain) == 0 || plain[len(plain)-1] != 0x02 {
		t.Fatalf("last record delimiter missing: %x", plain)
	}
	return plain[:len(plain)-1]
}

func astraPushTestContext(method, target string, uid int, body string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, target, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	if uid > 0 {
		c.Set("id", uid)
	}
	return c, w
}

func TestAstraAgentPushVAPIDKeysAndEncryption(t *testing.T) {
	astraPushTestDB(t)
	pub1, priv1, err := model.GetOrCreateAstraAgentPushVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	if len(pub1) < 80 {
		t.Fatalf("unexpected vapid public key: %q", pub1)
	}
	pub2, _, err := model.GetOrCreateAstraAgentPushVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	if pub1 != pub2 {
		t.Fatal("VAPID keys should persist across calls")
	}
	var opt model.Option
	if err := model.DB.Where("key = ?", "astra.agent.push.vapid_private_key").First(&opt).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(opt.Value, "enc:v1:") || strings.Contains(opt.Value, "PRIVATE KEY") {
		t.Fatal("VAPID private key must be encrypted at rest")
	}

	receiver, uaPub, auth := astraPushTestReceiver(t)
	plaintext := []byte(`{"title":"任务完成","body":"构建成功","url":"/notifications"}`)
	body, err := astraAgentPushEncryptPayload(uaPub, auth, plaintext)
	if err != nil {
		t.Fatal(err)
	}
	got := astraPushTestDecrypt(t, receiver, auth, body)
	if !bytes.Equal(got, plaintext) {
		t.Fatalf("payload roundtrip mismatch: %s", got)
	}

	jwt, err := astraAgentPushBuildVAPIDJWT(priv1, "https://fcm.googleapis.com", time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		t.Fatalf("invalid jwt: %s", jwt)
	}
	headBytes, _ := base64.RawURLEncoding.DecodeString(parts[0])
	var head map[string]string
	_ = json.Unmarshal(headBytes, &head)
	if head["alg"] != "ES256" || head["typ"] != "JWT" {
		t.Fatalf("unexpected jwt header: %v", head)
	}
	claimBytes, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims map[string]any
	_ = json.Unmarshal(claimBytes, &claims)
	if claims["aud"] != "https://fcm.googleapis.com" || claims["sub"] == "" || int64(claims["exp"].(float64)) <= 1700000000 {
		t.Fatalf("unexpected claims: %v", claims)
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	if len(sig) != 64 {
		t.Fatalf("ES256 signature must be 64 raw bytes, got %d", len(sig))
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r := new(big.Int).SetBytes(sig[:32])
	s := new(big.Int).SetBytes(sig[32:])
	if !ecdsa.Verify(&priv1.PublicKey, digest[:], r, s) {
		t.Fatal("VAPID JWT signature verification failed")
	}
}

func TestAstraAgentPushEndpointAllowlist(t *testing.T) {
	ok := []string{
		"https://fcm.googleapis.com/wp/abc",
		"https://updates.push.services.mozilla.com/wpush/v2/abc",
		"https://wns2-bl2p.notify.windows.com/w/?token=abc",
		"https://web.push.apple.com/QH1abc",
	}
	for _, ep := range ok {
		if _, err := astraAgentPushValidateEndpoint(ep); err != nil {
			t.Errorf("expected allowed endpoint %q, got %v", ep, err)
		}
	}
	bad := []string{
		"",
		"http://fcm.googleapis.com/wp/abc",
		"https://localhost/wp/abc",
		"https://127.0.0.1/wp/abc",
		"https://169.254.169.254/latest/meta-data",
		"https://evil.com/wp/abc",
		"https://fcm.googleapis.com.evil.com/abc",
		"https://user@fcm.googleapis.com/wp/abc",
		"https://fcm.googleapis.com:8443/wp/abc",
		"javascript:alert(1)",
	}
	for _, ep := range bad {
		if _, err := astraAgentPushValidateEndpoint(ep); err == nil {
			t.Errorf("expected endpoint rejected: %q", ep)
		}
	}
}

func TestAstraAgentPushSubscribeLifecycle(t *testing.T) {
	astraPushTestDB(t)
	_, uaPub, auth := astraPushTestReceiver(t)
	p256 := base64.RawURLEncoding.EncodeToString(uaPub)
	authB64 := base64.RawURLEncoding.EncodeToString(auth)
	endpoint := "https://fcm.googleapis.com/wp/test-device"

	body, _ := json.Marshal(map[string]any{
		"endpoint": endpoint,
		"keys":     map[string]string{"p256dh": p256, "auth": authB64},
	})
	c, w := astraPushTestContext(http.MethodPost, "/api/astra/agent/push/subscriptions", 7, string(body))
	AstraAgentPushSubscribe(c)
	if w.Code != http.StatusOK {
		t.Fatalf("subscribe failed: %d %s", w.Code, w.Body.String())
	}
	// 同浏览器切换账号：订阅归属应迁移到新用户，避免通知串号。
	c, w = astraPushTestContext(http.MethodPost, "/api/astra/agent/push/subscriptions", 8, string(body))
	AstraAgentPushSubscribe(c)
	if w.Code != http.StatusOK {
		t.Fatalf("resubscribe failed: %d %s", w.Code, w.Body.String())
	}
	subs7, _ := model.ListAstraAgentPushSubscriptionsByUser(7)
	subs8, _ := model.ListAstraAgentPushSubscriptionsByUser(8)
	if len(subs7) != 0 || len(subs8) != 1 || subs8[0].UserId != 8 {
		t.Fatalf("subscription ownership not transferred: u7=%d u8=%d", len(subs7), len(subs8))
	}

	c, w = astraPushTestContext(http.MethodGet, "/api/astra/agent/push/subscriptions", 8, "")
	AstraAgentPushList(c)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "/wp/") || strings.Contains(w.Body.String(), p256) || strings.Contains(w.Body.String(), authB64) {
		t.Fatalf("list response should not expose endpoint or keys: %s", w.Body.String())
	}
	var listResp struct {
		Success bool `json:"success"`
		Data    struct {
			Items []map[string]any `json:"items"`
			Count int              `json:"count"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &listResp)
	if !listResp.Success || listResp.Data.Count != 1 || listResp.Data.Items[0]["host"] != "fcm.googleapis.com" {
		t.Fatalf("unexpected list: %s", w.Body.String())
	}

	// 非法 endpoint / 密钥不得入库。
	badBody, _ := json.Marshal(map[string]any{"endpoint": "https://evil.com/push", "keys": map[string]string{"p256dh": p256, "auth": authB64}})
	c, w = astraPushTestContext(http.MethodPost, "/api/astra/agent/push/subscriptions", 8, string(badBody))
	AstraAgentPushSubscribe(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid endpoint should be rejected: %d", w.Code)
	}
	badKeys, _ := json.Marshal(map[string]any{"endpoint": endpoint, "keys": map[string]string{"p256dh": "abc", "auth": authB64}})
	c, w = astraPushTestContext(http.MethodPost, "/api/astra/agent/push/subscriptions", 8, string(badKeys))
	AstraAgentPushSubscribe(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid keys should be rejected: %d", w.Code)
	}

	// 他人不能取消我的订阅。
	unsub, _ := json.Marshal(map[string]string{"endpoint": endpoint})
	c, w = astraPushTestContext(http.MethodDelete, "/api/astra/agent/push/subscriptions", 7, string(unsub))
	AstraAgentPushUnsubscribe(c)
	if c.Writer.Status() != http.StatusOK || model.CountAstraAgentPushSubscriptionsByUser(8) != 1 {
		t.Fatal("another user should not delete my subscription")
	}
	c, w = astraPushTestContext(http.MethodDelete, "/api/astra/agent/push/subscriptions", 8, string(unsub))
	AstraAgentPushUnsubscribe(c)
	if model.CountAstraAgentPushSubscriptionsByUser(8) != 0 {
		t.Fatal("unsubscribe did not delete subscription")
	}
}

func TestAstraAgentPushSendAndCleanup(t *testing.T) {
	astraPushTestDB(t)
	receiver, uaPub, auth := astraPushTestReceiver(t)
	pub, priv, err := model.GetOrCreateAstraAgentPushVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	sub, err := model.SaveAstraAgentPushSubscription(9, "https://fcm.googleapis.com/wp/dev2",
		base64.RawURLEncoding.EncodeToString(uaPub), base64.RawURLEncoding.EncodeToString(auth), "test-agent")
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := astraAgentPushMarshalPayload("任务完成", "Agent 已生成报告", "/?view=chat&task=12", "task_done")
	if payload == nil {
		t.Fatal("payload marshal failed")
	}
	var captured *http.Request
	var capturedBody []byte
	oldDo := astraAgentPushDo
	t.Cleanup(func() { astraAgentPushDo = oldDo })
	astraAgentPushDo = func(req *http.Request) (*http.Response, error) {
		captured = req
		capturedBody, _ = io.ReadAll(req.Body)
		return &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	}
	status, err := astraAgentPushSendToSubscription(pub, priv, sub, payload)
	if err != nil || status != http.StatusCreated {
		t.Fatalf("send failed: status=%d err=%v", status, err)
	}
	if captured == nil || !strings.HasPrefix(captured.Header.Get("Authorization"), "vapid t=") || !strings.Contains(captured.Header.Get("Authorization"), ", k="+pub) {
		t.Fatalf("missing VAPID authorization: %v", captured)
	}
	if captured.Header.Get("Content-Encoding") != "aes128gcm" || captured.Header.Get("TTL") != "86400" {
		t.Fatalf("unexpected push headers: %v", captured.Header)
	}
	plain := astraPushTestDecrypt(t, receiver, auth, capturedBody)
	var pushed astraAgentPushPayload
	if err := json.Unmarshal(plain, &pushed); err != nil {
		t.Fatalf("invalid push payload json: %v %s", err, plain)
	}
	if pushed.Title != "任务完成" || pushed.Body != "Agent 已生成报告" || pushed.URL != "/?view=chat&task=12" || pushed.Tag != "task_done" {
		t.Fatalf("unexpected push payload: %+v", pushed)
	}
	subs, _ := model.ListAstraAgentPushSubscriptionsByUser(9)
	if len(subs) != 1 || subs[0].LastSuccessAt <= 0 {
		t.Fatalf("success not recorded: %+v", subs)
	}

	astraAgentPushDo = func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusGone, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	}
	if _, err := astraAgentPushSendToSubscription(pub, priv, sub, payload); err == nil {
		t.Fatal("expected gone error")
	}
	if got, _ := model.ListAstraAgentPushSubscriptionsByUser(9); len(got) != 0 {
		t.Fatalf("410 response should delete subscription, left %d", len(got))
	}

	// 外链 payload 必须回落到站内通知中心。
	badLink, _ := astraAgentPushMarshalPayload("t", "b", "https://evil.com/phish", "k")
	var p astraAgentPushPayload
	_ = json.Unmarshal(badLink, &p)
	if p.URL != "/notifications" {
		t.Fatalf("external link not sanitized: %q", p.URL)
	}
}

func TestAstraAgentPushHandlersRequireLogin(t *testing.T) {
	astraPushTestDB(t)
	for name, fn := range map[string]func(*gin.Context){
		"config": AstraAgentPushConfig,
		"list":   AstraAgentPushList,
		"test":   AstraAgentPushTest,
	} {
		c, w := astraPushTestContext(http.MethodGet, "/api/astra/agent/push", 0, "")
		fn(c)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s should require login, got %d", name, w.Code)
		}
	}
}
