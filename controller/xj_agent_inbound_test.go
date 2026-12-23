package controller

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestXjAgentInboundParse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w, _ := gin.CreateTestContext(httptest.NewRecorder())
	msg, err := xjAgentInboundParse("feishu", []byte(`{"type":"url_verification","challenge":"abc","token":"sec"}`), "sec", w)
	if err != nil || !msg.IsVerify || msg.Challenge != "abc" {
		t.Fatalf("feishu challenge: %+v %v", msg, err)
	}
	if _, err := xjAgentInboundParse("feishu", []byte(`{"type":"url_verification","challenge":"abc","token":"bad"}`), "sec", w); err == nil {
		t.Fatal("bad feishu verification token must fail")
	}
	msg, err = xjAgentInboundParse("feishu", []byte(`{"token":"sec","header":{"event_id":"ev1"},"event":{"sender":{"sender_id":{"open_id":"ou1"}},"message":{"message_type":"text","content":"{\"text\":\"修一下登录\"}"}}}`), "sec", w)
	if err != nil || msg.Text != "修一下登录" || msg.EventId != "feishu:ev1" || msg.Sender != "ou1" {
		t.Fatalf("feishu message: %+v %v", msg, err)
	}
	msg, err = xjAgentInboundParse("wecom", []byte(`<xml><MsgType><![CDATA[text]]></MsgType><Content><![CDATA[跑一下测试]]></Content><MsgId>123</MsgId></xml>`), "", w)
	if err != nil || msg.Text != "跑一下测试" || msg.EventId != "wecom:123" {
		t.Fatalf("wecom xml: %+v %v", msg, err)
	}
	msg, err = xjAgentInboundParse("generic", []byte(`{"text":"hello agent"}`), "", w)
	if err != nil || msg.Text != "hello agent" {
		t.Fatalf("generic json: %+v %v", msg, err)
	}
	msg, err = xjAgentInboundParse("generic", []byte(`plain prompt`), "", w)
	if err != nil || msg.Text != "plain prompt" {
		t.Fatalf("generic plain: %+v %v", msg, err)
	}
	if _, err := xjAgentInboundParse("feishu", []byte(`{"event":{"message":{"message_type":"image","content":"{}"}}}`), "", w); err == nil || !strings.Contains(err.Error(), "文本") {
		t.Fatalf("non-text feishu should be rejected: %v", err)
	}
}

func TestXjAgentInboundDedupe(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	if err := db.AutoMigrate(&model.XjAgentInboundChannel{}, &model.XjAgentInboundEvent{}); err != nil {
		t.Fatal(err)
	}
	if !model.ClaimXjAgentInboundEvent(1, "feishu:ev1", 100) {
		t.Fatal("first event claim should succeed")
	}
	if model.ClaimXjAgentInboundEvent(1, "feishu:ev1", 101) {
		t.Fatal("duplicate event must be rejected")
	}
}
