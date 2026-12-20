package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const (
	xjAgentQuestionMaxChars = 1000
	xjAgentAnswerMaxChars   = 4000
	xjAgentSteerMaxChars    = 2000
	xjAgentSteerMaxCount    = 12
)

type xjAgentQuestionInput struct {
	Question string   `json:"question"`
	Options  []string `json:"options,omitempty"`
}

// xjAgentParseUserQuestion 校验 ask_user_question 的入参，避免模型传入空问题或超长选项。
func xjAgentParseUserQuestion(raw string) (*xjAgentQuestionInput, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("ask_user_question 需要 JSON 参数，例如 {\"question\":\"请确认方案\"}")
	}
	var q xjAgentQuestionInput
	if err := json.Unmarshal([]byte(raw), &q); err != nil {
		return nil, fmt.Errorf("ask_user_question 参数格式错误，需要 JSON 对象并包含 question 字段")
	}
	q.Question = strings.TrimSpace(q.Question)
	if q.Question == "" {
		return nil, fmt.Errorf("ask_user_question 的 question 不能为空")
	}
	if utf8.RuneCountInString(q.Question) > xjAgentQuestionMaxChars {
		return nil, fmt.Errorf("ask_user_question 的问题不能超过 %d 字", xjAgentQuestionMaxChars)
	}
	seen := map[string]bool{}
	opts := make([]string, 0, 6)
	for _, item := range q.Options {
		o := strings.TrimSpace(item)
		if o == "" {
			continue
		}
		if utf8.RuneCountInString(o) > 80 {
			o = string([]rune(o)[:80])
		}
		if seen[o] {
			continue
		}
		seen[o] = true
		opts = append(opts, o)
		if len(opts) >= 6 {
			break
		}
	}
	q.Options = opts
	return &q, nil
}

func xjAgentAppendSteerPrompt(prompt, steer string) string {
	return strings.TrimRight(prompt, " \n\t") + xjAgentFollowupMarker + strings.TrimSpace(steer)
}

// XjAgentAnswerQuestion 回答 ask_user_question 的提问，把任务重新放回队列继续执行。
func XjAgentAnswerQuestion(c *gin.Context) {
	userId := c.GetInt("id")
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "任务编号无效"})
		return
	}
	var req struct {
		Answer string `json:"answer"`
	}
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
		return
	}
	answer := strings.TrimSpace(req.Answer)
	if answer == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请输入回答后再提交"})
		return
	}
	if utf8.RuneCountInString(answer) > xjAgentAnswerMaxChars {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": fmt.Sprintf("回答不能超过 %d 字", xjAgentAnswerMaxChars)})
		return
	}
	task, err := model.GetXjAgentTask(id, userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取任务失败"})
		return
	}
	if task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	if !xjAgentCanWriteTask(task, userId) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能回答任务问题"})
		return
	}
	if task.Status != "waiting_approval" {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务当前不在等待回答状态"})
		return
	}
	pa := xjAgentPendingApprovalFromTask(task)
	if pa == nil || (pa.Kind != "question" && !strings.EqualFold(pa.Action, "ask_user_question")) {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务当前没有待回答的问题"})
		return
	}
	pa.Decision = "answered"
	pa.Answer = answer
	raw, _ := json.Marshal(pa)
	now := common.GetTimestamp()
	fields := map[string]any{
		"status":                "queued",
		"pending_approval_json": string(raw),
		"error":                 "",
		"worker_id":             "",
		"lease_until":           0,
		"last_progress_at":      now,
		"updated_at":            now,
	}
	ok, err := model.UpdateXjAgentTaskIfStatusAny(id, []string{"waiting_approval"}, fields)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存回答失败，请稍后重试"})
		return
	}
	if !ok {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务状态已变化，请刷新后重试"})
		return
	}
	xjAgentEventPublish(id)
	xjAgentAuditTaskAction(c, task, "task.answer", "回答任务问题")
	xjTraceEvent(id, "question_answer_submitted", map[string]any{"answer": xjTruncate(answer, 500)}, 0)
	fresh, _ := model.GetXjAgentTask(id, userId)
	if fresh == nil {
		fresh = task
		fresh.Status = "queued"
		fresh.PendingApprovalJson = string(raw)
		fresh.UpdatedAt = now
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "已回答，任务继续执行", "data": xjTaskDTO(fresh, true)})
}

// XjAgentSteerTask 给排队中或运行中的任务追加中途纠偏指令：写入 prompt 的追加要求段，worker 下一步自动生效。
func XjAgentSteerTask(c *gin.Context) {
	userId := c.GetInt("id")
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "任务编号无效"})
		return
	}
	var req struct {
		Prompt string `json:"prompt"`
	}
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
		return
	}
	steer := strings.TrimSpace(req.Prompt)
	if steer == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请输入要追加的要求"})
		return
	}
	if utf8.RuneCountInString(steer) > xjAgentSteerMaxChars {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": fmt.Sprintf("中途追加要求不能超过 %d 字", xjAgentSteerMaxChars)})
		return
	}
	task, err := model.GetXjAgentTask(id, userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取任务失败"})
		return
	}
	if task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	if !xjAgentCanWriteTask(task, userId) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能给任务追加要求"})
		return
	}
	switch task.Status {
	case "queued", "running", "waiting_approval":
	default:
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务已结束，请使用继续对话追加要求"})
		return
	}
	if len(xjAgentFollowupPrompts(task.Prompt)) >= xjAgentSteerMaxCount {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "追加要求过多，请等当前任务结束后再继续"})
		return
	}
	newPrompt := xjAgentAppendSteerPrompt(task.Prompt, steer)
	now := common.GetTimestamp()
	ok, err := model.UpdateXjAgentTaskIfStatusAny(id, []string{"queued", "running", "waiting_approval"}, map[string]any{
		"prompt":     newPrompt,
		"updated_at": now,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "提交中途要求失败，请稍后重试"})
		return
	}
	if !ok {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务刚刚结束，请使用继续对话追加要求"})
		return
	}
	xjAgentEventPublish(id)
	xjAgentAuditTaskAction(c, task, "task.steer", "中途追加要求："+xjAgentTruncateRunes(steer, 200))
	xjTraceEvent(id, "steer_queued", map[string]any{"prompt": xjTruncate(steer, 500)}, 0)
	fresh, _ := model.GetXjAgentTask(id, userId)
	if fresh == nil {
		fresh = task
		fresh.Prompt = newPrompt
		fresh.UpdatedAt = now
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "已加入任务，Agent 下一步会参考这条要求", "data": xjTaskDTO(fresh, true)})
}
