package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupNotificationHTTPTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "notification.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&model.XjNotification{},
		&model.XjAgentTask{},
		&model.XjTicket{},
		&model.XjTicketMessage{},
		&model.XjAgentTeam{},
		&model.XjAgentAlertState{},
		&model.User{},
	); err != nil {
		t.Fatal(err)
	}
	old := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = old })
	return db
}

func xjPerformNotificationJSON(t *testing.T, method, target string, body any, userId int, fn func(*gin.Context), params gin.Params) (int, map[string]any) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = req
	c.Params = params
	if userId > 0 {
		c.Set("id", userId)
		c.Set("username", "tester")
	}
	fn(c)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestXjNotificationHTTPFlow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupNotificationHTTPTestDB(t)
	for _, n := range []*model.XjNotification{
		{UserId: 10, Kind: "task_done", Title: "第一封", Content: "完成", DedupeKey: "u10:1", CreatedAt: 100},
		{UserId: 10, Kind: "task_failed", Title: "第二封", Content: "失败", DedupeKey: "u10:2", CreatedAt: 101},
		{UserId: 20, Kind: "task_done", Title: "别人的", Content: "完成", DedupeKey: "u20:1", CreatedAt: 102},
	} {
		if _, err := model.CreateXjNotification(n); err != nil {
			t.Fatal(err)
		}
	}
	var firstID, secondID int
	_ = db.Model(&model.XjNotification{}).Where("user_id = ? AND title = ?", 10, "第一封").Select("id").Scan(&firstID)
	_ = db.Model(&model.XjNotification{}).Where("user_id = ? AND title = ?", 10, "第二封").Select("id").Scan(&secondID)

	code, out := xjPerformNotificationJSON(t, http.MethodGet, "/api/xj/notifications?limit=1", nil, 10, XjListNotifications, nil)
	if code != 200 || out["success"] != true {
		t.Fatalf("list code=%d out=%v", code, out)
	}
	data := out["data"].(map[string]any)
	if len(data["items"].([]any)) != 1 || int(data["unread_count"].(float64)) != 2 || data["has_more"] != true {
		t.Fatalf("list data=%v", data)
	}

	code, out = xjPerformNotificationJSON(t, http.MethodGet, "/api/xj/notifications/unread-count", nil, 10, XjNotificationUnreadCount, nil)
	if code != 200 || int(out["data"].(map[string]any)["unread_count"].(float64)) != 2 {
		t.Fatalf("unread code=%d out=%v", code, out)
	}

	// 其他用户不能改我的已读状态
	code, out = xjPerformNotificationJSON(t, http.MethodPost, "/api/xj/notifications/1/read", nil, 20, XjMarkNotificationRead, gin.Params{{Key: "id", Value: strconv.Itoa(firstID)}})
	if code != 200 || out["data"].(map[string]any)["changed"] != false {
		t.Fatalf("other user mark code=%d out=%v", code, out)
	}
	if unread, _ := model.CountUnreadXjNotifications(10); unread != 2 {
		t.Fatalf("other user changed unread=%d", unread)
	}

	code, out = xjPerformNotificationJSON(t, http.MethodPost, "/api/xj/notifications/1/read", nil, 10, XjMarkNotificationRead, gin.Params{{Key: "id", Value: strconv.Itoa(firstID)}})
	if code != 200 || out["data"].(map[string]any)["changed"] != true || int(out["data"].(map[string]any)["unread_count"].(float64)) != 1 {
		t.Fatalf("mark code=%d out=%v", code, out)
	}

	code, out = xjPerformNotificationJSON(t, http.MethodPost, "/api/xj/notifications/read-all", nil, 10, XjMarkAllNotificationsRead, nil)
	if code != 200 || int(out["data"].(map[string]any)["updated"].(float64)) != 1 || int(out["data"].(map[string]any)["unread_count"].(float64)) != 0 {
		t.Fatalf("read all code=%d out=%v", code, out)
	}

	code, out = xjPerformNotificationJSON(t, http.MethodDelete, "/api/xj/notifications/1", nil, 20, XjDeleteNotification, gin.Params{{Key: "id", Value: strconv.Itoa(secondID)}})
	if code != 404 {
		t.Fatalf("other user delete code=%d out=%v", code, out)
	}
	code, out = xjPerformNotificationJSON(t, http.MethodDelete, "/api/xj/notifications/1", nil, 10, XjDeleteNotification, gin.Params{{Key: "id", Value: strconv.Itoa(secondID)}})
	if code != 200 || out["data"].(map[string]any)["deleted"] != true {
		t.Fatalf("delete code=%d out=%v", code, out)
	}

	code, _ = xjPerformNotificationJSON(t, http.MethodGet, "/api/xj/notifications", nil, 0, XjListNotifications, nil)
	if code != 401 {
		t.Fatalf("unauthorized code=%d", code)
	}
}

func TestXjNotifyTaskEventInApp(t *testing.T) {
	db := setupNotificationHTTPTestDB(t)
	task := &model.XjAgentTask{
		Id: 77, UserId: 10, Title: "整理周报", Status: "done", Result: "周报已生成，见产物 summary.md",
		UpdatedAt: 1000, CreatedAt: 900, Priority: 1,
	}
	if err := db.Create(task).Error; err != nil {
		t.Fatal(err)
	}
	xjNotifyTaskEventInApp(10, 77, "task.done", nil)
	xjNotifyTaskEventInApp(10, 77, "task.done", nil) // 幂等
	list, _ := model.ListXjNotifications(10, 0, 20, false)
	if len(list) != 1 || list[0].Kind != "task_done" || list[0].Link != "/?view=chat&task=77" {
		t.Fatalf("done notifications=%+v", list)
	}
	if list[0].Title == "" || list[0].Content == "" {
		t.Fatalf("done notification missing title/content: %+v", list[0])
	}

	// 等待用户补充信息
	if err := db.Model(&model.XjAgentTask{}).Where("id = ?", 77).Updates(map[string]any{"status": "waiting_approval", "updated_at": 1001}).Error; err != nil {
		t.Fatal(err)
	}
	xjNotifyTaskEventInApp(10, 77, "task.waiting_approval", map[string]any{"kind": "question", "question": "请选择目标城市"})
	list, _ = model.ListXjNotifications(10, 0, 20, false)
	if len(list) != 2 || list[0].Kind != "task_question" || list[0].Content != "请选择目标城市" {
		t.Fatalf("question notifications=%+v", list)
	}

	// 失败
	if err := db.Model(&model.XjAgentTask{}).Where("id = ?", 77).Updates(map[string]any{"status": "failed", "error": "模型调用失败", "updated_at": 1002}).Error; err != nil {
		t.Fatal(err)
	}
	xjNotifyTaskEventInApp(10, 77, "task.failed", map[string]any{"error": "模型调用失败"})
	list, _ = model.ListXjNotifications(10, 0, 20, false)
	if len(list) != 3 || list[0].Kind != "task_failed" || list[0].Content != "模型调用失败" {
		t.Fatalf("failed notifications=%+v", list)
	}

	// 手动停止不再打扰本人
	if err := db.Model(&model.XjAgentTask{}).Where("id = ?", 77).Updates(map[string]any{"status": "stopped", "error": "已手动停止", "updated_at": 1003}).Error; err != nil {
		t.Fatal(err)
	}
	xjNotifyTaskEventInApp(10, 77, "task.stopped", nil)
	list, _ = model.ListXjNotifications(10, 0, 20, false)
	if len(list) != 3 {
		t.Fatalf("manual stop should not notify, got %d", len(list))
	}

	// 非任务所有者不产生通知
	xjNotifyTaskEventInApp(20, 77, "task.done", nil)
	if list, _ = model.ListXjNotifications(20, 0, 20, false); len(list) != 0 {
		t.Fatalf("wrong owner notifications=%+v", list)
	}
}

func TestXjNotifyTicketTeamAndQueueAlerts(t *testing.T) {
	db := setupNotificationHTTPTestDB(t)
	for _, u := range []*model.User{
		{Id: 1, Username: "root", AffCode: "affroot1", Role: common.RoleRootUser, Status: common.UserStatusEnabled},
		{Id: 2, Username: "admin", AffCode: "affadmin2", Role: common.RoleAdminUser, Status: common.UserStatusEnabled},
		{Id: 3, Username: "member", AffCode: "affmember3", Role: common.RoleCommonUser, Status: common.UserStatusEnabled},
	} {
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	ticket := &model.XjTicket{Id: 8, UserId: 3, Subject: "充值未到账", Status: "processing"}
	xjNotifyTicketReplyInApp(ticket, "已经为你补单，请刷新余额查看。")
	team := &model.XjAgentTeam{Id: 5, Name: "星火小组", OwnerId: 1}
	xjNotifyTeamJoinedInApp(team, &model.User{Id: 3, Username: "member"}, model.XjTeamRoleMember)

	stats := &model.XjAgentQueueStats{ActiveTotal: 4, Queued: 2, Running: 1, WorkersOnline: 1, WorkersTotal: 2}
	item := xjAgentAlertItem{Key: "queue_wait", Message: "有任务排队超过 120 秒", Severity: "warning"}
	if err := db.Create(&model.XjAgentAlertState{AlertKey: "queue_wait", Active: true, Since: 500, UpdatedAt: 500}).Error; err != nil {
		t.Fatal(err)
	}
	xjNotifyQueueAlertInApp(item, false, stats, 501)
	xjNotifyQueueAlertInApp(item, false, stats, 600) // 同一活跃周期幂等
	xjNotifyQueueAlertInApp(item, true, stats, 700)

	user3, _ := model.ListXjNotifications(3, 0, 20, false)
	if len(user3) != 2 {
		t.Fatalf("user 3 notifications=%+v", user3)
	}
	kinds := map[string]int{}
	for _, n := range user3 {
		kinds[n.Kind]++
		if n.Title == "" || n.Content == "" {
			t.Fatalf("empty notification fields: %+v", n)
		}
	}
	if kinds["ticket_reply"] != 1 || kinds["team_joined"] != 1 {
		t.Fatalf("user 3 kinds=%v", kinds)
	}
	user1, _ := model.ListXjNotifications(1, 0, 20, false)
	if len(user1) != 2 {
		t.Fatalf("admin user 1 notifications=%+v", user1)
	}
	if user1[0].Kind != "queue_resolved" || user1[1].Kind != "queue_alert" || user1[0].Link != "/admin?tab=agentops" {
		t.Fatalf("admin alert notifications=%+v", user1)
	}
	user3AdminCheck, _ := model.ListXjNotifications(3, 0, 20, false)
	for _, n := range user3AdminCheck {
		if n.Kind == "queue_alert" || n.Kind == "queue_resolved" {
			t.Fatalf("normal user should not receive queue alert: %+v", n)
		}
	}
}
