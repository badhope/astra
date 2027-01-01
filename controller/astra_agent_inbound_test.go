package controller

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAstraAgentInboundParse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w, _ := gin.CreateTestContext(httptest.NewRecorder())
	msg, err := astraAgentInboundParse("feishu", []byte(`{"type":"url_verification","challenge":"abc","token":"sec"}`), "sec", w)
	if err != nil || !msg.IsVerify || msg.Challenge != "abc" {
		t.Fatalf("feishu challenge: %+v %v", msg, err)
	}
	if _, err := astraAgentInboundParse("feishu", []byte(`{"type":"url_verification","challenge":"abc","token":"bad"}`), "sec", w); err == nil {
		t.Fatal("bad feishu verification token must fail")
	}
	msg, err = astraAgentInboundParse("feishu", []byte(`{"token":"sec","header":{"event_id":"ev1"},"event":{"sender":{"sender_id":{"open_id":"ou1"}},"message":{"message_type":"text","content":"{\"text\":\"修一下登录\"}"}}}`), "sec", w)
	if err != nil || msg.Text != "修一下登录" || msg.EventId != "feishu:ev1" || msg.Sender != "ou1" {
		t.Fatalf("feishu message: %+v %v", msg, err)
	}
	msg, err = astraAgentInboundParse("wecom", []byte(`<xml><MsgType><![CDATA[text]]></MsgType><Content><![CDATA[跑一下测试]]></Content><MsgId>123</MsgId></xml>`), "", w)
	if err != nil || msg.Text != "跑一下测试" || msg.EventId != "wecom:123" {
		t.Fatalf("wecom xml: %+v %v", msg, err)
	}
	msg, err = astraAgentInboundParse("wecom", []byte(`<xml><MsgType><![CDATA[text]]></MsgType><Content><![CDATA[第一行
第二行 &lt;不是标签&gt;]]></Content><MsgId><![CDATA[456]]></MsgId></xml>`), "", w)
	if err != nil || msg.Text != "第一行\n第二行 &lt;不是标签&gt;" || msg.EventId != "wecom:456" {
		t.Fatalf("wecom xml cdata/entity: %+v %v", msg, err)
	}
	if _, err := astraAgentInboundParse("wecom", []byte(`<xml><MsgType>image</MsgType><Content>abc</Content></xml>`), "", w); err == nil || !strings.Contains(err.Error(), "文本") {
		t.Fatalf("wecom non-text should be rejected: %v", err)
	}
	if _, err := astraAgentInboundParse("wecom", []byte(`<xml><MsgType>text</MsgType><Content>   </Content></xml>`), "", w); err == nil || !strings.Contains(err.Error(), "为空") {
		t.Fatalf("wecom empty content should be rejected: %v", err)
	}
	if _, err := astraAgentInboundParse("wecom", []byte(`<xml><MsgType>text</MsgType>`), "", w); err == nil {
		t.Fatal("malformed wecom xml should be rejected")
	}
	msg, err = astraAgentInboundParse("generic", []byte(`{"text":"hello agent"}`), "", w)
	if err != nil || msg.Text != "hello agent" {
		t.Fatalf("generic json: %+v %v", msg, err)
	}
	msg, err = astraAgentInboundParse("generic", []byte(`plain prompt`), "", w)
	if err != nil || msg.Text != "plain prompt" {
		t.Fatalf("generic plain: %+v %v", msg, err)
	}
	if _, err := astraAgentInboundParse("feishu", []byte(`{"event":{"message":{"message_type":"image","content":"{}"}}}`), "", w); err == nil || !strings.Contains(err.Error(), "文本") {
		t.Fatalf("non-text feishu should be rejected: %v", err)
	}
}

func TestAstraAgentInboundDedupe(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	if err := db.AutoMigrate(&model.AstraAgentInboundChannel{}, &model.AstraAgentInboundEvent{}); err != nil {
		t.Fatal(err)
	}
	if !model.ClaimAstraAgentInboundEvent(1, "feishu:ev1", 100) {
		t.Fatal("first event claim should succeed")
	}
	if model.ClaimAstraAgentInboundEvent(1, "feishu:ev1", 101) {
		t.Fatal("duplicate event must be rejected")
	}
}
