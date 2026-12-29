package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

const astraAgentFollowupMarker = "\n\n【用户追加要求】\n"

// astraAgentFollowupPrompts 从任务原始 prompt 中拆出追加要求，供对话内回显与续跑次数统计。
func astraAgentFollowupPrompts(prompt string) []string {
	out := []string{}
	if !strings.Contains(prompt, astraAgentFollowupMarker) {
		return out
	}
	parts := strings.Split(prompt, astraAgentFollowupMarker)
	for _, part := range parts[1:] {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func astraAgentTaskWorkspaceAlive(task *model.AstraAgentTask) bool {
	if task == nil {
		return false
	}
	ws, ok := astraAgentTaskWorkspace(task)
	if !ok {
		return false
	}
	fi, err := os.Lstat(ws)
	return err == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0
}

func astraAgentTaskCanFollowup(task *model.AstraAgentTask) bool {
	if task == nil {
		return false
	}
	switch task.Status {
	case "done", "failed", "stopped":
		return astraAgentTaskWorkspaceAlive(task)
	default:
		return false
	}
}

// AstraAgentFollowupTask 在已完成/失败/停止的任务上继续追问：复用原工作区、产物、历史步骤与权限模式，
// 只追加新的用户要求，不新建任务卡，交互上等同于 Codex / ZCode 的同一线程继续执行。
func AstraAgentFollowupTask(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	task, err := model.GetAstraAgentTask(id, userId)
	if err != nil || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	if !astraAgentCanWriteTask(task, userId) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能继续任务"})
		return
	}
	if !astraAgentTaskCanFollowup(task) {
		if task.Status == "queued" || task.Status == "running" || task.Status == "waiting_approval" {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务仍在执行中，请等它结束后再追加要求"})
			return
		}
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "原任务工作区已过期或已被清理，无法继续，请新建任务"})
		return
	}
	var req struct {
		Prompt         string                 `json:"prompt"`
		ExtraSteps     int                    `json:"extra_steps"`
		PermissionMode string                 `json:"permission_mode"`
		Attachments    []astraAgentAttachment `json:"attachments"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	req.Prompt = strings.TrimSpace(req.Prompt)
	existingFollowups := astraAgentFollowupPrompts(task.Prompt)
	attachments, attErr := astraAgentSanitizeAttachments(req.Attachments, len(existingFollowups)+1)
	if attErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": attErr.Error()})
		return
	}
	if req.Prompt == "" && len(attachments) > 0 {
		req.Prompt = "请阅读并处理我附带的文件"
	}
	if req.Prompt == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请输入要继续执行的要求"})
		return
	}
	if utf8.RuneCountInString(req.Prompt) > 4000 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "追加要求过长，请控制在 4000 字以内"})
		return
	}
	mode := astraAgentTaskPermissionMode(task)
	if strings.TrimSpace(req.PermissionMode) != "" {
		normalized, ok := astraAgentNormalizePermissionMode(req.PermissionMode)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的执行权限模式"})
			return
		}
		mode = normalized
	}
	if req.ExtraSteps <= 0 {
		req.ExtraSteps = 10
	}
	if req.ExtraSteps > 30 {
		req.ExtraSteps = 30
	}
	if task.ProjectId > 0 {
		if n, _ := model.CountActiveAstraAgentTasksByProjectAny(task.ProjectId); n > 0 {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该项目已有其他进行中的任务，请等待完成或先停止后再继续"})
			return
		}
		if p, _ := model.GetAstraAgentProjectById(task.ProjectId); p != nil {
			if msg := astraAgentTeamQuotaBlocked(p); msg != "" {
				c.JSON(http.StatusConflict, gin.H{"success": false, "message": msg})
				return
			}
		}
	}
	if task.Group != "free" {
		if task.MaxCostQuota > 0 && task.CostQuota >= task.MaxCostQuota {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务已达到单任务金额上限，无法继续；请新建任务并调高上限"})
			return
		}
		q, _ := model.GetUserQuota(task.UserId, true)
		if q <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "余额不足，请先充值后再继续"})
			return
		}
	}
	steps := astraAgentParseStepsJSON(task.StepsJson)
	maxStepsCap := astraAgentPaidMaxSteps
	if task.Group == "free" {
		maxStepsCap = astraAgentFreeMaxSteps
	}
	newMax := len(steps) + req.ExtraSteps
	if newMax > maxStepsCap {
		newMax = maxStepsCap
	}
	if task.MaxSteps > newMax {
		newMax = task.MaxSteps
	}
	if newMax > maxStepsCap {
		newMax = maxStepsCap
	}
	if newMax <= len(steps) {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该任务已达到步数上限，请新建任务"})
		return
	}
	now := common.GetTimestamp()
	quotaBefore, _ := model.GetUserQuota(task.UserId, true)
	newPrompt := strings.TrimRight(task.Prompt, " \n\t") + astraAgentFollowupMarker + req.Prompt
	allAttachments := append(astraAgentTaskAttachments(task), attachments...)
	attachmentsRaw, _ := json.Marshal(allAttachments)
	fields := map[string]any{
		"prompt":                newPrompt,
		"attachments_json":      string(attachmentsRaw),
		"permission_mode":       mode,
		"status":                "queued",
		"result":                "",
		"error":                 "",
		"finished_at":           0,
		"worker_id":             "",
		"lease_until":           0,
		"heartbeat_at":          0,
		"pending_approval_json": "",
		"token_id":              0,
		"resume_count":          task.ResumeCount + 1,
		"max_steps":             newMax,
		"quota_before":          int64(quotaBefore),
		"quota_after":           int64(quotaBefore),
		"updated_at":            now,
		"last_progress_at":      now,
	}
	if task.GoalMode {
		fields["goal_status"] = "pending"
		fields["verification_json"] = ""
	}
	activeLimit := model.AstraAgentUserMaxActiveTasks(task.UserId)
	tracePayload, _ := json.Marshal(map[string]any{
		"prompt":      req.Prompt,
		"extra_steps": req.ExtraSteps,
		"max_steps":   newMax,
		"mode":        mode,
		"at":          now,
	})
	ok, limitHit, dailyLimitHit, err := model.RequeueAstraAgentTaskWithLimits(model.AstraAgentRequeueOptions{
		TaskId:                    id,
		OwnerUserId:               task.UserId,
		Statuses:                  []string{"done", "failed", "stopped"},
		Fields:                    fields,
		ActiveLimit:               activeLimit,
		EnforceDailyFollowupLimit: true,
		TraceKind:                 "task_followup",
		TracePayloadJson:          string(tracePayload),
		TraceNow:                  now,
	})
	if err != nil {
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "unique constraint") {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务状态冲突，请刷新后重试"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "提交追加要求失败，请稍后重试"})
		return
	}
	if dailyLimitHit {
		c.JSON(http.StatusTooManyRequests, gin.H{"success": false, "message": "今日续跑/追问次数已达上限，请明天再试或新建任务"})
		return
	}
	if limitHit {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": fmt.Sprintf("已有 %d 个 Agent 任务在排队或运行，请等其中一个结束或先停止一个再继续追问", activeLimit)})
		return
	}
	if !ok {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务状态已变化，请刷新后重试"})
		return
	}
	fresh, _ := model.GetAstraAgentTask(id, userId)
	if fresh == nil {
		fresh = task
		fresh.Status = "queued"
		fresh.Prompt = newPrompt
	}
	astraAgentEventPublish(id)
	astraAgentAuditTaskAction(c, task, "task.followup", "继续追问："+astraAgentTruncateRunes(req.Prompt, 200))
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraTaskDTO(fresh, true)})
}
