package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

const (
	xjAgentCommentMaxRunes      = 2000
	xjAgentCommentMaxMentions   = 10
	xjAgentCommentMaxCandidates = 50
)

type xjAgentCommentCandidate struct {
	UserId   int    `json:"user_id"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

func xjAgentCommentUserNames(userId int) (display, username string) {
	username, displayName := xjAgentUserDisplayName(userId)
	display = strings.TrimSpace(displayName)
	if display == "" {
		display = strings.TrimSpace(username)
	}
	if display == "" {
		display = fmt.Sprintf("用户 #%d", userId)
	}
	return display, strings.TrimSpace(username)
}

// xjAgentCommentTaskContext 返回任务所属团队；个人任务返回 0。
func xjAgentCommentTaskContext(t *model.XjAgentTask) (teamId int) {
	if t == nil || t.ProjectId <= 0 {
		return 0
	}
	p, err := model.GetXjAgentProjectById(t.ProjectId)
	if err != nil || p == nil {
		return 0
	}
	return p.TeamId
}

func xjAgentCommentCandidates(teamId int) []xjAgentCommentCandidate {
	if teamId <= 0 {
		return []xjAgentCommentCandidate{}
	}
	members, err := model.ListXjAgentTeamMembers(teamId)
	if err != nil || len(members) == 0 {
		return []xjAgentCommentCandidate{}
	}
	out := make([]xjAgentCommentCandidate, 0, len(members))
	for _, m := range members {
		if m == nil || m.UserId <= 0 {
			continue
		}
		name, username := xjAgentCommentUserNames(m.UserId)
		out = append(out, xjAgentCommentCandidate{UserId: m.UserId, Name: name, Username: username, Role: m.Role})
		if len(out) >= xjAgentCommentMaxCandidates {
			break
		}
	}
	return out
}

func xjAgentCommentBoundary(r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	return strings.ContainsRune(",.;:!?，。；：！？、（）()[]【】{}<>《》\"'“”‘’~～-—…", r)
}

func xjAgentCommentHasMention(content, name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	needle := "@" + name
	for offset := 0; offset <= len(content); {
		idx := strings.Index(content[offset:], needle)
		if idx < 0 {
			return false
		}
		idx += offset
		beforeOK := true
		if idx > 0 {
			r, _ := utf8.DecodeLastRuneInString(content[:idx])
			beforeOK = xjAgentCommentBoundary(r)
		}
		after := idx + len(needle)
		afterOK := true
		if after < len(content) {
			r, _ := utf8.DecodeRuneInString(content[after:])
			afterOK = xjAgentCommentBoundary(r)
		}
		if beforeOK && afterOK {
			return true
		}
		offset = after
	}
	return false
}

// xjAgentCommentExtractMentions 只匹配当前团队成员，按成员姓名长度从长到短匹配，避免 @张三丰 误命中 @张三。
func xjAgentCommentExtractMentions(content string, candidates []xjAgentCommentCandidate, authorId int) []int {
	if content == "" || len(candidates) == 0 {
		return nil
	}
	sorted := make([]xjAgentCommentCandidate, 0, len(candidates))
	for _, c := range candidates {
		if c.UserId > 0 {
			sorted = append(sorted, c)
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		li := utf8.RuneCountInString(sorted[i].Name)
		lj := utf8.RuneCountInString(sorted[j].Name)
		if li != lj {
			return li > lj
		}
		return len(sorted[i].Username) > len(sorted[j].Username)
	})
	seen := map[int]bool{}
	ids := make([]int, 0, 4)
	for _, cand := range sorted {
		matched := xjAgentCommentHasMention(content, cand.Name) ||
			(cand.Username != "" && cand.Username != cand.Name && xjAgentCommentHasMention(content, cand.Username))
		if !matched {
			continue
		}
		if cand.UserId == authorId || seen[cand.UserId] {
			continue
		}
		seen[cand.UserId] = true
		ids = append(ids, cand.UserId)
		if len(ids) >= xjAgentCommentMaxMentions {
			break
		}
	}
	return ids
}

func xjAgentCommentCanDelete(c *gin.Context, t *model.XjAgentTask, comment *model.XjAgentTaskComment, userId int) bool {
	if t == nil || comment == nil || userId <= 0 {
		return false
	}
	if comment.UserId == userId || t.UserId == userId {
		return true
	}
	if c != nil && c.GetInt("role") >= 10 {
		return true
	}
	if t.ProjectId > 0 {
		if p, _ := model.GetXjAgentProjectById(t.ProjectId); p != nil && p.TeamId > 0 {
			if model.XjAgentTeamRoleRank(model.GetXjAgentTeamRole(p.TeamId, userId)) >= 3 {
				return true
			}
		}
	}
	return false
}

func xjAgentCommentDTO(c *gin.Context, t *model.XjAgentTask, comment *model.XjAgentTaskComment, userId int) gin.H {
	if comment == nil {
		return gin.H{}
	}
	return gin.H{
		"id":         comment.Id,
		"task_id":    comment.TaskId,
		"user_id":    comment.UserId,
		"user_name":  comment.UserName,
		"content":    comment.Content,
		"created_at": comment.CreatedAt,
		"updated_at": comment.UpdatedAt,
		"can_delete": xjAgentCommentCanDelete(c, t, comment, userId),
	}
}

// XjAgentListTaskComments 查看任务评论与可 @ 的团队成员。
func XjAgentListTaskComments(c *gin.Context) {
	userId := c.GetInt("id")
	taskId, err := strconv.Atoi(c.Param("id"))
	if userId <= 0 || err != nil || taskId <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "任务编号错误"})
		return
	}
	t, err := model.GetXjAgentTask(taskId, userId)
	if err != nil || t == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	beforeId, _ := strconv.Atoi(c.Query("before_id"))
	list, total, hasMore, err := model.ListXjAgentTaskComments(taskId, beforeId, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取评论失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, item := range list {
		items = append(items, xjAgentCommentDTO(c, t, item, userId))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"items":              items,
		"total":              total,
		"has_more":           hasMore,
		"can_comment":        xjAgentCanWriteTask(t, userId),
		"mention_candidates": xjAgentCommentCandidates(xjAgentCommentTaskContext(t)),
	}})
}

type xjAgentCreateCommentRequest struct {
	Content string `json:"content"`
}

func xjAgentNotifyTaskComment(comment *model.XjAgentTaskComment, t *model.XjAgentTask, authorName string, mentionedIds []int) {
	if comment == nil || t == nil {
		return
	}
	title := xjTruncate(strings.TrimSpace(t.Title), 60)
	if title == "" {
		title = fmt.Sprintf("任务 #%d", t.Id)
	}
	link := xjTaskNotificationLink(t.Id)
	preview := xjTruncate(strings.Join(strings.Fields(comment.Content), " "), 160)
	authorName = strings.TrimSpace(authorName)
	if authorName == "" {
		authorName = "团队成员"
	}
	notified := map[int]bool{}
	for _, uid := range mentionedIds {
		if uid <= 0 || uid == comment.UserId || notified[uid] {
			continue
		}
		notifTitle := fmt.Sprintf("%s 在任务中提到了你：%s", authorName, title)
		content := preview
		if content == "" {
			content = "点击查看任务并回复。"
		}
		created, _ := model.CreateXjNotification(&model.XjNotification{
			UserId:    uid,
			Kind:      "task_mention",
			Title:     notifTitle,
			Content:   content,
			Link:      link,
			TaskId:    t.Id,
			DedupeKey: fmt.Sprintf("comment:%d:mention:%d", comment.Id, uid),
			CreatedAt: common.GetTimestamp(),
		})
		if created {
			notified[uid] = true
			xjAgentPushNotifyUser(uid, notifTitle, content, link, "task_mention")
		}
	}
	if t.UserId > 0 && t.UserId != comment.UserId && !notified[t.UserId] {
		notifTitle := fmt.Sprintf("%s 评论了任务：%s", authorName, title)
		content := preview
		if content == "" {
			content = "点击查看评论并回复。"
		}
		created, _ := model.CreateXjNotification(&model.XjNotification{
			UserId:    t.UserId,
			Kind:      "task_comment",
			Title:     notifTitle,
			Content:   content,
			Link:      link,
			TaskId:    t.Id,
			DedupeKey: fmt.Sprintf("comment:%d:owner:%d", comment.Id, t.UserId),
			CreatedAt: common.GetTimestamp(),
		})
		if created {
			xjAgentPushNotifyUser(t.UserId, notifTitle, content, link, "task_comment")
		}
	}
}

// XjAgentCreateTaskComment 在任务下发表评论，并通知 @ 的成员或任务发起人。
func XjAgentCreateTaskComment(c *gin.Context) {
	userId := c.GetInt("id")
	taskId, err := strconv.Atoi(c.Param("id"))
	if userId <= 0 || err != nil || taskId <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "任务编号错误"})
		return
	}
	t, err := model.GetXjAgentTask(taskId, userId)
	if err != nil || t == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	if !xjAgentCanWriteTask(t, userId) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能发表评论"})
		return
	}
	var req xjAgentCreateCommentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "评论参数格式错误"})
		return
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "评论内容不能为空"})
		return
	}
	if utf8.RuneCountInString(content) > xjAgentCommentMaxRunes {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": fmt.Sprintf("评论最多 %d 字", xjAgentCommentMaxRunes)})
		return
	}
	for _, r := range content {
		if (r < 0x20 && r != '\n' && r != '\t' && r != '\r') || r == 0x7f {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "评论包含非法控制字符"})
			return
		}
	}
	teamId := xjAgentCommentTaskContext(t)
	candidates := xjAgentCommentCandidates(teamId)
	mentionedIds := xjAgentCommentExtractMentions(content, candidates, userId)
	mentionsJson := "[]"
	if len(mentionedIds) > 0 {
		if b, err := json.Marshal(mentionedIds); err == nil {
			mentionsJson = string(b)
		}
	}
	authorName, _ := xjAgentCommentUserNames(userId)
	comment := &model.XjAgentTaskComment{
		TaskId: taskId, ProjectId: t.ProjectId, TeamId: teamId, UserId: userId,
		UserName: authorName, Content: content, Mentions: mentionsJson, CreatedAt: common.GetTimestamp(),
	}
	if err := model.CreateXjAgentTaskComment(comment); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存评论失败"})
		return
	}
	xjAgentNotifyTaskComment(comment, t, authorName, mentionedIds)
	if teamId > 0 {
		xjAgentTeamAudit(c, teamId, userId, "agent.task.comment", "task", taskId,
			fmt.Sprintf("task #%d comment #%d mentions=%d", taskId, comment.Id, len(mentionedIds)))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"comment":         xjAgentCommentDTO(c, t, comment, userId),
		"total":           model.CountXjAgentTaskComments(taskId),
		"mentioned_count": len(mentionedIds),
	}})
}

// XjAgentDeleteTaskComment 删除自己发表的评论；任务发起人与团队管理员可清理任意评论。
func XjAgentDeleteTaskComment(c *gin.Context) {
	userId := c.GetInt("id")
	taskId, err := strconv.Atoi(c.Param("id"))
	commentId, err2 := strconv.Atoi(c.Param("commentId"))
	if userId <= 0 || err != nil || err2 != nil || taskId <= 0 || commentId <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "参数错误"})
		return
	}
	t, err := model.GetXjAgentTask(taskId, userId)
	if err != nil || t == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	comment, err := model.GetXjAgentTaskCommentById(commentId)
	if err != nil || comment == nil || comment.TaskId != taskId {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "评论不存在"})
		return
	}
	if !xjAgentCommentCanDelete(c, t, comment, userId) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "没有权限删除这条评论"})
		return
	}
	deleted, err := model.DeleteXjAgentTaskComment(commentId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除评论失败"})
		return
	}
	if !deleted {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "评论不存在"})
		return
	}
	if teamId := xjAgentCommentTaskContext(t); teamId > 0 {
		xjAgentTeamAudit(c, teamId, userId, "agent.task.comment.delete", "task", taskId,
			fmt.Sprintf("task #%d comment #%d", taskId, commentId))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"id":      commentId,
		"deleted": true,
		"total":   model.CountXjAgentTaskComments(taskId),
	}})
}
