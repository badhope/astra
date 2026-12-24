package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupNotificationTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&XjNotification{}, &User{}, &XjAgentAlertState{}); err != nil {
		t.Fatal(err)
	}
	old := DB
	DB = db
	t.Cleanup(func() { DB = old })
	return db
}

func TestXjNotificationCRUDAndDedupe(t *testing.T) {
	setupNotificationTestDB(t)
	created, err := CreateXjNotification(&XjNotification{
		UserId: 1, Kind: "task_done", Title: "任务完成", Content: "结果", Link: "/?view=chat&task=9", TaskId: 9, DedupeKey: "task:9:done:100", CreatedAt: 100,
	})
	if err != nil || !created {
		t.Fatalf("first create created=%v err=%v", created, err)
	}
	created, err = CreateXjNotification(&XjNotification{
		UserId: 1, Kind: "task_done", Title: "任务完成重复", Content: "结果", DedupeKey: "task:9:done:100", CreatedAt: 101,
	})
	if err != nil || created {
		t.Fatalf("dedupe create created=%v err=%v", created, err)
	}
	created, err = CreateXjNotification(&XjNotification{
		UserId: 2, Kind: "task_done", Title: "另一个用户", DedupeKey: "task:9:done:100", CreatedAt: 102,
	})
	if err != nil || !created {
		t.Fatalf("same dedupe for another user created=%v err=%v", created, err)
	}
	if _, err := CreateXjNotification(&XjNotification{UserId: 1, Kind: "task_failed", Title: "失败", DedupeKey: "task:10:failed:101", CreatedAt: 101}); err != nil {
		t.Fatal(err)
	}

	unread, err := CountUnreadXjNotifications(1)
	if err != nil || unread != 2 {
		t.Fatalf("unread=%d err=%v", unread, err)
	}
	list, err := ListXjNotifications(1, 0, 20, false)
	if err != nil || len(list) != 2 {
		t.Fatalf("list len=%d err=%v", len(list), err)
	}
	if list[0].Title != "失败" {
		t.Fatalf("expected newest first, got %+v", list[0])
	}
	onlyUnread, _ := ListXjNotifications(1, list[0].Id, 20, true)
	if len(onlyUnread) != 1 || onlyUnread[0].Kind != "task_done" {
		t.Fatalf("cursor unread list=%+v", onlyUnread)
	}

	// 别人的通知不能标记已读或删除
	if changed, _ := MarkXjNotificationRead(list[0].Id, 2); changed {
		t.Fatal("other user should not mark read")
	}
	if changed, err := MarkXjNotificationRead(list[0].Id, 1); err != nil || !changed {
		t.Fatalf("mark read changed=%v err=%v", changed, err)
	}
	if unread, _ := CountUnreadXjNotifications(1); unread != 1 {
		t.Fatalf("unread after one read = %d", unread)
	}
	if deleted, _ := DeleteXjNotification(list[1].Id, 2); deleted {
		t.Fatal("other user should not delete")
	}
	if deleted, err := DeleteXjNotification(list[1].Id, 1); err != nil || !deleted {
		t.Fatalf("delete deleted=%v err=%v", deleted, err)
	}

	updated, err := MarkAllXjNotificationsRead(1)
	if err != nil || updated != 0 {
		t.Fatalf("mark all updated=%d err=%v", updated, err)
	}
	if _, err := CreateXjNotification(&XjNotification{UserId: 1, Kind: "system", Title: "新通知", DedupeKey: "auto:test:1", CreatedAt: 110}); err != nil {
		t.Fatal(err)
	}
	updated, err = MarkAllXjNotificationsRead(1)
	if err != nil || updated != 1 {
		t.Fatalf("mark all updated=%d err=%v", updated, err)
	}
	if unread, _ := CountUnreadXjNotifications(1); unread != 0 {
		t.Fatalf("unread after read all = %d", unread)
	}
}

func TestXjNotificationAdminIdsAndAlertState(t *testing.T) {
	db := setupNotificationTestDB(t)
	users := []*User{
		{Id: 10, Username: "root", AffCode: "affroot", Role: common.RoleRootUser, Status: common.UserStatusEnabled},
		{Id: 11, Username: "admin", AffCode: "affadmin", Role: common.RoleAdminUser, Status: common.UserStatusEnabled},
		{Id: 12, Username: "disabled", AffCode: "affdisabled", Role: common.RoleAdminUser, Status: common.UserStatusDisabled},
		{Id: 13, Username: "member", AffCode: "affmember", Role: common.RoleCommonUser, Status: common.UserStatusEnabled},
	}
	for _, u := range users {
		if err := db.Create(u).Error; err != nil {
			t.Fatal(err)
		}
	}
	ids, err := ListXjNotificationAdminUserIds()
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != 10 || ids[1] != 11 {
		t.Fatalf("admin ids=%v", ids)
	}
	if err := db.Create(&XjAgentAlertState{AlertKey: "queue_wait", Active: true, Since: 123, UpdatedAt: 123}).Error; err != nil {
		t.Fatal(err)
	}
	st, err := GetXjAgentAlertState("queue_wait")
	if err != nil || st == nil || !st.Active || st.Since != 123 {
		t.Fatalf("alert state=%+v err=%v", st, err)
	}
	if missing, err := GetXjAgentAlertState("missing"); err != nil || missing != nil {
		t.Fatalf("missing state=%+v err=%v", missing, err)
	}
}
