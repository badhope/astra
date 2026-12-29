package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func astraCommentTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "comments.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.AstraAgentTeam{}, &model.AstraAgentTeamMember{}, &model.AstraAgentProject{},
		&model.AstraAgentTask{}, &model.AstraAgentTaskComment{}, &model.AstraNotification{}, &model.AstraAgentTeamAudit{},
		&model.AstraAgentPushSubscription{}); err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	return db
}

func astraCommentTestUser(t *testing.T, username, display string) *model.User {
	t.Helper()
	u := &model.User{Username: username, DisplayName: display, Password: "password123", Role: 1, Status: 1, AffCode: "a" + username}
	if err := model.DB.Create(u).Error; err != nil {
		t.Fatal(err)
	}
	return u
}

func astraCommentCtxWithParams(method string, uid, role int, body string, params gin.Params) (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, "/test", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = params
	c.Set("id", uid)
	c.Set("role", role)
	return c, w
}

func TestAstraAgentCommentMentionParsing(t *testing.T) {
	cands := []astraAgentCommentCandidate{
		{UserId: 1, Name: "张三", Username: "zhangsan"},
		{UserId: 2, Name: "张三丰", Username: "zsf"},
		{UserId: 3, Name: "Alice", Username: "alice"},
	}
	if got := astraAgentCommentExtractMentions("请 @张三丰 看一下", cands, 9); len(got) != 1 || got[0] != 2 {
		t.Fatalf("longest name should win: %v", got)
	}
	if got := astraAgentCommentExtractMentions("请@张三看下", cands, 9); len(got) != 0 {
		t.Fatalf("mention without boundary must not match: %v", got)
	}
	if got := astraAgentCommentExtractMentions("请 @张三，再看 @alice 的意见", cands, 9); len(got) != 2 || !((got[0] == 1 && got[1] == 3) || (got[0] == 3 && got[1] == 1)) {
		t.Fatalf("expected two mentions, got %v", got)
	}
	if got := astraAgentCommentExtractMentions("@张三 自己评论", cands, 1); len(got) != 0 {
		t.Fatalf("author mentioning self should be ignored: %v", got)
	}
}

func TestAstraAgentTaskCommentsCollaborationFlow(t *testing.T) {
	astraCommentTestDB(t)
	alice := astraCommentTestUser(t, "alice", "Alice")
	bob := astraCommentTestUser(t, "bob", "Bob")
	carol := astraCommentTestUser(t, "carol", "Carol")
	dave := astraCommentTestUser(t, "dave", "Dave")

	team := &model.AstraAgentTeam{Name: "Core Team", OwnerId: alice.Id}
	if err := model.DB.Create(team).Error; err != nil {
		t.Fatal(err)
	}
	for _, m := range []*model.AstraAgentTeamMember{
		{TeamId: team.Id, UserId: alice.Id, Role: model.AstraTeamRoleOwner},
		{TeamId: team.Id, UserId: bob.Id, Role: model.AstraTeamRoleMember},
		{TeamId: team.Id, UserId: carol.Id, Role: model.AstraTeamRoleViewer},
	} {
		if err := model.CreateAstraAgentTeamMember(m); err != nil {
			t.Fatal(err)
		}
	}
	project := &model.AstraAgentProject{UserId: alice.Id, TeamId: team.Id, Name: "Team Project"}
	if err := model.DB.Create(project).Error; err != nil {
		t.Fatal(err)
	}
	task := &model.AstraAgentTask{UserId: alice.Id, ProjectId: project.Id, Title: "实现团队任务评论", Prompt: "p", Status: "done"}
	if err := model.DB.Create(task).Error; err != nil {
		t.Fatal(err)
	}
	personal := &model.AstraAgentTask{UserId: alice.Id, Title: "个人任务", Prompt: "p", Status: "done"}
	if err := model.DB.Create(personal).Error; err != nil {
		t.Fatal(err)
	}

	post := func(uid int, content string) (*httptest.ResponseRecorder, map[string]any) {
		body, _ := json.Marshal(map[string]string{"content": content})
		c, w := astraCommentCtxWithParams(http.MethodPost, uid, 1, string(body), gin.Params{
			{Key: "id", Value: fmt.Sprint(task.Id)},
		})
		AstraAgentCreateTaskComment(c)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w, out
	}

	// 只读成员与外部用户不能评论。
	if w, _ := post(carol.Id, "viewer 不能评论"); w.Code != http.StatusForbidden {
		t.Fatalf("viewer comment should be 403, got %d %s", w.Code, w.Body.String())
	}
	if w, _ := post(dave.Id, "外部用户不能评论"); w.Code != http.StatusNotFound {
		t.Fatalf("outsider comment should be 404, got %d", w.Code)
	}
	// 超长评论与空评论拒绝。
	if w, _ := post(bob.Id, "   "); w.Code != http.StatusBadRequest {
		t.Fatalf("empty comment should be 400, got %d", w.Code)
	}
	if w, _ := post(bob.Id, strings.Repeat("长", astraAgentCommentMaxRunes+1)); w.Code != http.StatusBadRequest {
		t.Fatalf("oversized comment should be 400, got %d", w.Code)
	}

	// 成员 Bob 发表带 @Alice 的评论：Alice 收到 mention 通知，Bob 不通知自己。
	w, out := post(bob.Id, "@Alice 请确认一下方案\n第二行")
	if w.Code != http.StatusOK {
		t.Fatalf("bob comment failed: %d %s", w.Code, w.Body.String())
	}
	if out["success"] != true {
		t.Fatalf("unexpected response: %v", out)
	}
	notifs, _ := model.ListAstraNotifications(alice.Id, 0, 20, false)
	if len(notifs) != 1 || notifs[0].Kind != "task_mention" || !strings.Contains(notifs[0].Title, "Bob") {
		t.Fatalf("expected mention notification for Alice, got %+v", notifs)
	}
	if bn, _ := model.ListAstraNotifications(bob.Id, 0, 20, false); len(bn) != 0 {
		t.Fatalf("author should not be notified for self mention: %+v", bn)
	}

	// 普通评论通知任务发起人（task_comment）。
	if w, _ := post(bob.Id, "补充一条普通评论"); w.Code != http.StatusOK {
		t.Fatalf("plain comment failed: %d", w.Code)
	}
	notifs, _ = model.ListAstraNotifications(alice.Id, 0, 20, false)
	if len(notifs) != 2 || notifs[0].Kind != "task_comment" {
		t.Fatalf("expected task_comment notification for owner, got %+v", notifs)
	}

	// 同时 @Alice 与 @Bob：Alice 收到 mention，Bob 自己跳过，owner 不重复通知。
	if w, _ := post(bob.Id, "@Alice @Bob 一起看下"); w.Code != http.StatusOK {
		t.Fatalf("multi mention failed: %d", w.Code)
	}
	notifs, _ = model.ListAstraNotifications(alice.Id, 0, 20, false)
	mentionCount := 0
	for _, n := range notifs {
		if n.Kind == "task_mention" {
			mentionCount++
		}
	}
	if len(notifs) != 3 || mentionCount != 2 {
		t.Fatalf("unexpected notification counts: total=%d mention=%d", len(notifs), mentionCount)
	}

	// Alice 自己评论不产生通知。
	if w, _ := post(alice.Id, "发起人补充说明"); w.Code != http.StatusOK {
		t.Fatalf("owner comment failed: %d", w.Code)
	}
	afterOwner, _ := model.ListAstraNotifications(alice.Id, 0, 20, false)
	if len(afterOwner) != 3 {
		t.Fatalf("owner self comment should not notify, got %d", len(afterOwner))
	}

	// 列表：只读成员可见、不能评论、拿得到 @ 候选；按时间正序。
	c, w := astraCommentCtxWithParams(http.MethodGet, carol.Id, 1, "", gin.Params{{Key: "id", Value: fmt.Sprint(task.Id)}})
	AstraAgentListTaskComments(c)
	if w.Code != http.StatusOK {
		t.Fatalf("viewer list failed: %d %s", w.Code, w.Body.String())
	}
	var listResp struct {
		Success bool `json:"success"`
		Data    struct {
			Items             []map[string]any `json:"items"`
			Total             int              `json:"total"`
			CanComment        bool             `json:"can_comment"`
			MentionCandidates []map[string]any `json:"mention_candidates"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &listResp)
	if !listResp.Success || listResp.Data.Total != 4 || len(listResp.Data.Items) != 4 || listResp.Data.CanComment {
		t.Fatalf("unexpected list: %s", w.Body.String())
	}
	if listResp.Data.Items[0]["user_name"] != "Bob" || !strings.Contains(listResp.Data.Items[0]["content"].(string), "请确认") {
		t.Fatalf("items not chronological or content lost: %+v", listResp.Data.Items[0])
	}
	if len(listResp.Data.MentionCandidates) != 3 {
		t.Fatalf("expected 3 mention candidates, got %d", len(listResp.Data.MentionCandidates))
	}
	// 外部用户看不到评论；个人任务仅本人可见。
	c, w = astraCommentCtxWithParams(http.MethodGet, dave.Id, 1, "", gin.Params{{Key: "id", Value: fmt.Sprint(task.Id)}})
	AstraAgentListTaskComments(c)
	if w.Code != http.StatusNotFound {
		t.Fatalf("outsider list should 404, got %d", w.Code)
	}
	c, w = astraCommentCtxWithParams(http.MethodGet, bob.Id, 1, "", gin.Params{{Key: "id", Value: fmt.Sprint(personal.Id)}})
	AstraAgentListTaskComments(c)
	if w.Code != http.StatusNotFound {
		t.Fatalf("personal task must stay private, got %d", w.Code)
	}
	c, w = astraCommentCtxWithParams(http.MethodGet, alice.Id, 1, "", gin.Params{{Key: "id", Value: fmt.Sprint(personal.Id)}})
	AstraAgentListTaskComments(c)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"mention_candidates":[]`) {
		t.Fatalf("personal task list unexpected: %d %s", w.Code, w.Body.String())
	}

	// 删除权限：Bob 不能删 Alice 的评论；Alice 作为发起人可删 Bob 的评论；Bob 可删自己的评论。
	aliceCommentId := int(listResp.Data.Items[3]["id"].(float64))
	bobFirstId := int(listResp.Data.Items[0]["id"].(float64))
	c, w = astraCommentCtxWithParams(http.MethodDelete, bob.Id, 1, "", gin.Params{
		{Key: "id", Value: fmt.Sprint(task.Id)}, {Key: "commentId", Value: fmt.Sprint(aliceCommentId)},
	})
	AstraAgentDeleteTaskComment(c)
	if w.Code != http.StatusForbidden {
		t.Fatalf("bob deleting owner comment should be 403, got %d", w.Code)
	}
	c, w = astraCommentCtxWithParams(http.MethodDelete, alice.Id, 1, "", gin.Params{
		{Key: "id", Value: fmt.Sprint(task.Id)}, {Key: "commentId", Value: fmt.Sprint(bobFirstId)},
	})
	AstraAgentDeleteTaskComment(c)
	if w.Code != http.StatusOK {
		t.Fatalf("task owner delete failed: %d %s", w.Code, w.Body.String())
	}
	c, w = astraCommentCtxWithParams(http.MethodDelete, bob.Id, 1, "", gin.Params{
		{Key: "id", Value: fmt.Sprint(task.Id)}, {Key: "commentId", Value: fmt.Sprint(bobFirstId + 1)},
	})
	AstraAgentDeleteTaskComment(c)
	if w.Code != http.StatusOK {
		t.Fatalf("author delete own comment failed: %d %s", w.Code, w.Body.String())
	}
	if total := model.CountAstraAgentTaskComments(task.Id); total != 2 {
		t.Fatalf("expected 2 comments after deletes, got %d", total)
	}
	var audits int64
	model.DB.Model(&model.AstraAgentTeamAudit{}).Where("team_id = ? AND action LIKE ?", team.Id, "agent.task.comment%").Count(&audits)
	if audits < 4 {
		t.Fatalf("expected comment audit trail, got %d", audits)
	}
}
