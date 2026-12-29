package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

func astraAgentScheduleManageable(s *model.AstraAgentSchedule, userId int) bool {
	if s == nil || userId <= 0 {
		return false
	}
	if s.UserId == userId {
		return true
	}
	if s.TeamId > 0 && model.AstraAgentTeamRoleRank(model.GetAstraAgentTeamRole(s.TeamId, userId)) >= 3 {
		return true
	}
	return false
}

func astraAgentScheduleDTO(s *model.AstraAgentSchedule) gin.H {
	return astraAgentScheduleDTOFor(s, 0)
}

func astraAgentScheduleDTOFor(s *model.AstraAgentSchedule, viewerId int) gin.H {
	projectName := ""
	teamName := ""
	if p, _ := model.GetAstraAgentProjectById(s.ProjectId); p != nil {
		projectName = p.Name
	}
	if s.TeamId > 0 {
		if tm, _ := model.GetAstraAgentTeam(s.TeamId); tm != nil {
			teamName = tm.Name
		}
	}
	creatorName, _ := astraAgentUserDisplayName(s.UserId)
	return gin.H{
		"id":              s.Id,
		"user_id":         s.UserId,
		"creator_name":    creatorName,
		"team_id":         s.TeamId,
		"team_name":       teamName,
		"project_id":      s.ProjectId,
		"project_name":    projectName,
		"name":            s.Name,
		"cron_expr":       s.CronExpr,
		"prompt":          s.Prompt,
		"model":           s.Model,
		"group":           s.Group,
		"permission_mode": s.PermissionMode,
		"max_cost":        math.Round(float64(s.MaxCostQuota)/astraAgentQuotaPerCNY*100) / 100,
		"enabled":         s.Enabled,
		"can_manage":      astraAgentScheduleManageable(s, viewerId),
		"last_run_at":     s.LastRunAt,
		"next_run_at":     s.NextRunAt,
		"last_task_id":    s.LastTaskId,
		"last_status":     s.LastStatus,
		"last_error":      s.LastError,
		"created_at":      s.CreatedAt,
		"updated_at":      s.UpdatedAt,
	}
}

func astraAgentScheduleRunDTO(r *model.AstraAgentScheduleRun) gin.H {
	return gin.H{
		"id":          r.Id,
		"schedule_id": r.ScheduleId,
		"task_id":     r.TaskId,
		"trigger":     r.Trigger,
		"status":      r.Status,
		"message":     r.Message,
		"created_at":  r.CreatedAt,
		"updated_at":  r.UpdatedAt,
	}
}

func astraAgentValidateScheduleConfig(userId, projectId int, name, cronExpr, prompt, modelName, group, mode string, maxCost float64, enabled bool) (int, int, string, string, string, string, string, int64, float64, int64, error) {
	pid, teamId, modelName, group, _, maxCost, err := astraAgentValidateCITokenConfig(userId, projectId, modelName, group, mode, maxCost)
	if err != nil {
		return 0, 0, "", "", "", "", "", 0, 0, 0, err
	}
	cronExpr = strings.TrimSpace(cronExpr)
	next, err := astraAgentCronNext(cronExpr, time.Now())
	if err != nil {
		return 0, 0, "", "", "", "", "", 0, 0, 0, err
	}
	prompt = strings.TrimSpace(prompt)
	if prompt == "" || utf8.RuneCountInString(prompt) > 4000 {
		return 0, 0, "", "", "", "", "", 0, 0, 0, errors.New("定时任务描述不能为空，且不超过 4000 字")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "定时巡检"
	}
	if utf8.RuneCountInString(name) > 80 {
		name = astraAgentTruncateRunes(name, 80)
	}
	nextAt := int64(0)
	if enabled {
		nextAt = next.Unix()
	}
	return pid, teamId, name, cronExpr, prompt, modelName, group, nextAt, maxCost, int64(math.Ceil(maxCost * astraAgentQuotaPerCNY)), nil
}

func AstraAgentListSchedules(c *gin.Context) {
	userId := c.GetInt("id")
	projectId, _ := strconv.Atoi(c.Query("project_id"))
	list, err := model.ListAstraAgentSchedulesAccessible(userId, projectId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取定时任务失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, s := range list {
		items = append(items, astraAgentScheduleDTOFor(s, userId))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

func AstraAgentCreateSchedule(c *gin.Context) {
	userId := c.GetInt("id")
	var req struct {
		ProjectId      int     `json:"project_id"`
		Name           string  `json:"name"`
		CronExpr       string  `json:"cron_expr"`
		Prompt         string  `json:"prompt"`
		Model          string  `json:"model"`
		Group          string  `json:"group"`
		PermissionMode string  `json:"permission_mode"`
		MaxCost        float64 `json:"max_cost"`
		Enabled        *bool   `json:"enabled"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	pid, teamId, name, cronExpr, prompt, modelName, group, nextAt, maxCost, maxCostQuota, err := astraAgentValidateScheduleConfig(userId, req.ProjectId, req.Name, req.CronExpr, req.Prompt, req.Model, req.Group, req.PermissionMode, req.MaxCost, enabled)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	if existing, _ := model.ListAstraAgentSchedulesAccessible(userId, 0); len(existing) >= 100 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "定时任务数量已达上限（100 个），请先删除不用的任务"})
		return
	}
	now := common.GetTimestamp()
	mode, _ := astraAgentNormalizePermissionMode(req.PermissionMode)
	row := &model.AstraAgentSchedule{
		UserId: userId, TeamId: teamId, ProjectId: pid, Name: name, CronExpr: cronExpr, Prompt: prompt,
		Model: modelName, Group: group, PermissionMode: mode,
		MaxCostQuota: maxCostQuota, Enabled: enabled, NextRunAt: nextAt,
		CreatedAt: now, UpdatedAt: now,
	}
	_ = maxCost
	if err := model.CreateAstraAgentSchedule(row); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建定时任务失败：" + err.Error()})
		return
	}
	if teamId > 0 {
		astraAgentTeamAudit(c, teamId, userId, "schedule.create", "schedule", row.Id, "创建团队定时任务："+name)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraAgentScheduleDTOFor(row, userId)})
}

func AstraAgentUpdateSchedule(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	row, err := model.GetAstraAgentScheduleById(id)
	if err != nil || row == nil || !astraAgentScheduleManageable(row, userId) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "定时任务不存在或无权管理"})
		return
	}
	raw, rerr := io.ReadAll(io.LimitReader(c.Request.Body, astraAgentMaxRequestBytes))
	if rerr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求内容过大"})
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	var sent map[string]json.RawMessage
	_ = json.Unmarshal(raw, &sent)
	has := func(k string) bool { _, ok := sent[k]; return ok }
	var req struct {
		Name           string   `json:"name"`
		CronExpr       string   `json:"cron_expr"`
		Prompt         string   `json:"prompt"`
		Model          string   `json:"model"`
		Group          string   `json:"group"`
		PermissionMode string   `json:"permission_mode"`
		MaxCost        *float64 `json:"max_cost"`
		Enabled        *bool    `json:"enabled"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	if !has("name") {
		req.Name = row.Name
	}
	if !has("cron_expr") {
		req.CronExpr = row.CronExpr
	}
	if !has("prompt") {
		req.Prompt = row.Prompt
	}
	if !has("model") {
		req.Model = row.Model
	}
	if !has("group") {
		req.Group = row.Group
	}
	if !has("permission_mode") {
		req.PermissionMode = row.PermissionMode
	}
	maxCost := float64(row.MaxCostQuota) / astraAgentQuotaPerCNY
	if req.MaxCost != nil {
		maxCost = *req.MaxCost
	}
	enabled := row.Enabled
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	_, teamId, name, cronExpr, prompt, modelName, group, nextAt, _, maxCostQuota, err := astraAgentValidateScheduleConfig(userId, row.ProjectId, req.Name, req.CronExpr, req.Prompt, req.Model, req.Group, req.PermissionMode, maxCost, enabled)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	mode, ok := astraAgentNormalizePermissionMode(req.PermissionMode)
	if !ok {
		mode = row.PermissionMode
	}
	recomputeNext := req.Enabled != nil || has("cron_expr") || row.NextRunAt == 0
	if !enabled {
		nextAt = 0
	} else if recomputeNext {
		next, nerr := astraAgentCronNext(cronExpr, time.Now())
		if nerr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": nerr.Error()})
			return
		}
		nextAt = next.Unix()
	} else {
		nextAt = row.NextRunAt
	}
	if err := model.UpdateAstraAgentScheduleFields(row.Id, map[string]any{
		"team_id": teamId, "name": name, "cron_expr": cronExpr, "prompt": prompt, "model": modelName, "group": group,
		"permission_mode": mode, "max_cost_quota": maxCostQuota, "enabled": enabled,
		"next_run_at": nextAt, "updated_at": common.GetTimestamp(),
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存定时任务失败"})
		return
	}
	row, _ = model.GetAstraAgentScheduleById(id)
	if row != nil && row.TeamId > 0 {
		astraAgentTeamAudit(c, row.TeamId, userId, "schedule.update", "schedule", row.Id, "更新团队定时任务："+name)
	}
	data := gin.H{}
	if row != nil {
		data = astraAgentScheduleDTOFor(row, userId)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

func AstraAgentDeleteSchedule(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	row, err := model.GetAstraAgentScheduleById(id)
	if err != nil || row == nil || !astraAgentScheduleManageable(row, userId) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "定时任务不存在或无权管理"})
		return
	}
	ok, derr := model.DeleteAstraAgentSchedule(id, row.UserId)
	if derr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除定时任务失败"})
		return
	}
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "定时任务不存在"})
		return
	}
	if row.TeamId > 0 {
		astraAgentTeamAudit(c, row.TeamId, userId, "schedule.delete", "schedule", row.Id, "删除团队定时任务："+row.Name)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"deleted": true}})
}

func AstraAgentRunScheduleNow(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	row, err := model.GetAstraAgentScheduleById(id)
	if err != nil || row == nil || !astraAgentScheduleManageable(row, userId) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "定时任务不存在或无权管理"})
		return
	}
	run, task, err := astraAgentExecuteSchedule(row, "manual")
	if err != nil {
		status := http.StatusBadRequest
		if run != nil && run.Status == "skipped" {
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"success": false, "message": err.Error(), "data": gin.H{"run": astraAgentScheduleRunDTO(run)}})
		return
	}
	if row.TeamId > 0 && task != nil {
		astraAgentTeamAudit(c, row.TeamId, userId, "schedule.run", "schedule", row.Id, fmt.Sprintf("手动运行定时任务「%s」，任务 #%d", row.Name, task.Id))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"run": astraAgentScheduleRunDTO(run), "task": astraTaskDTO(task, true),
	}})
}

func AstraAgentListScheduleRuns(c *gin.Context) {
	userId := c.GetInt("id")
	scheduleId, _ := strconv.Atoi(c.Query("schedule_id"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	list, err := model.ListAstraAgentScheduleRunsAccessible(userId, scheduleId, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取定时任务运行记录失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, r := range list {
		items = append(items, astraAgentScheduleRunDTO(r))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

func astraAgentExecuteSchedule(s *model.AstraAgentSchedule, trigger string) (*model.AstraAgentScheduleRun, *model.AstraAgentTask, error) {
	if s == nil {
		return nil, nil, errors.New("定时任务不存在")
	}
	now := common.GetTimestamp()
	fail := func(status string, err error) (*model.AstraAgentScheduleRun, *model.AstraAgentTask, error) {
		msg := err.Error()
		run := &model.AstraAgentScheduleRun{
			ScheduleId: s.Id, UserId: s.UserId, ProjectId: s.ProjectId, Trigger: trigger,
			Status: status, Message: msg, CreatedAt: now, UpdatedAt: now,
		}
		_ = model.CreateAstraAgentScheduleRun(run)
		_ = model.UpdateAstraAgentScheduleFields(s.Id, map[string]any{
			"last_run_at": now, "last_status": status, "last_error": astraAgentTruncateRunes(msg, 500),
			"updated_at": now,
		})
		return run, nil, err
	}
	title := "[定时] " + s.Name
	task, err := astraAgentCreateAutomationTask(astraAgentAutoTaskSpec{
		UserId: s.UserId, ProjectId: s.ProjectId, Title: title, Prompt: s.Prompt,
		Model: s.Model, Group: s.Group, PermissionMode: s.PermissionMode, MaxCostQuotaCap: s.MaxCostQuota,
		QueueWeight: astraAgentQueueWeightSchedule,
	})
	if err != nil {
		status := "failed"
		var skip *astraAgentGitTaskSkipError
		if errors.As(err, &skip) && strings.Contains(skip.Reason, "已有进行中的任务") {
			status = "skipped"
		} else if errors.As(err, &skip) {
			status = "skipped"
		}
		return fail(status, err)
	}
	run := &model.AstraAgentScheduleRun{
		ScheduleId: s.Id, UserId: s.UserId, ProjectId: s.ProjectId, TaskId: task.Id,
		Trigger: trigger, Status: "triggered", Message: "", CreatedAt: now, UpdatedAt: now,
	}
	if err := model.CreateAstraAgentScheduleRun(run); err != nil {
		return fail("failed", fmt.Errorf("记录定时运行失败：%v", err))
	}
	_ = model.UpdateAstraAgentScheduleFields(s.Id, map[string]any{
		"last_run_at": now, "last_task_id": task.Id, "last_status": "triggered",
		"last_error": "", "updated_at": now,
	})
	go astraAgentWatchScheduleRun(run.Id, task.Id, s.Id, s.UserId)
	return run, task, nil
}

func astraAgentWatchScheduleRun(runId, taskId, scheduleId, userId int) {
	deadline := time.Now().Add(3 * time.Hour)
	for {
		if time.Now().After(deadline) {
			_ = model.UpdateAstraAgentScheduleRun(runId, map[string]any{"status": "timeout", "message": "等待任务结果超时（3 小时）", "updated_at": common.GetTimestamp()})
			_ = model.UpdateAstraAgentScheduleFields(scheduleId, map[string]any{"last_status": "timeout", "last_error": "等待任务结果超时", "updated_at": common.GetTimestamp()})
			return
		}
		t, err := model.GetAstraAgentTask(taskId, userId)
		if err != nil {
			time.Sleep(2 * time.Second)
			continue
		}
		if t == nil {
			_ = model.UpdateAstraAgentScheduleRun(runId, map[string]any{"status": "failed", "message": "任务记录不存在", "updated_at": common.GetTimestamp()})
			_ = model.UpdateAstraAgentScheduleFields(scheduleId, map[string]any{"last_status": "failed", "last_error": "任务记录不存在", "updated_at": common.GetTimestamp()})
			return
		}
		if t.Status == "done" || t.Status == "failed" || t.Status == "stopped" {
			msg := t.Error
			if msg == "" && t.Result != "" {
				msg = astraAgentTruncateRunes(t.Result, 2000)
			}
			_ = model.UpdateAstraAgentScheduleRun(runId, map[string]any{"status": t.Status, "message": msg, "updated_at": common.GetTimestamp()})
			fields := map[string]any{"last_status": t.Status, "last_error": astraAgentTruncateRunes(t.Error, 500), "updated_at": common.GetTimestamp()}
			if t.Status == "done" {
				fields["last_error"] = ""
			}
			_ = model.UpdateAstraAgentScheduleFields(scheduleId, fields)
			return
		}
		time.Sleep(2 * time.Second)
	}
}

func astraAgentResumeScheduleRuns() {
	runs, err := model.ListTriggeredScheduleRuns()
	if err != nil {
		return
	}
	for _, r := range runs {
		go astraAgentWatchScheduleRun(r.Id, r.TaskId, r.ScheduleId, r.UserId)
	}
}

func astraAgentScheduleTick() {
	now := time.Now()
	due, err := model.ListDueAstraAgentSchedules(now.Unix(), 20)
	if err != nil {
		return
	}
	for _, s := range due {
		if s == nil || !s.Enabled {
			continue
		}
		next, nerr := astraAgentCronNext(s.CronExpr, now)
		if nerr != nil {
			_ = model.UpdateAstraAgentScheduleFields(s.Id, map[string]any{
				"enabled": false, "next_run_at": 0, "last_status": "failed",
				"last_error": astraAgentTruncateRunes("cron 表达式无效："+nerr.Error(), 500),
				"updated_at": common.GetTimestamp(),
			})
			continue
		}
		newNext := next.Unix()
		claimed, cerr := model.ClaimAstraAgentSchedule(s.Id, s.NextRunAt, newNext)
		if cerr != nil || !claimed {
			continue
		}
		s.NextRunAt = newNext
		go func(sch *model.AstraAgentSchedule) {
			_, _, _ = astraAgentExecuteSchedule(sch, "schedule")
		}(s)
	}
}

func astraAgentScheduleLoop() {
	// 启动后先补偿一次，之后每 20 秒扫描到期任务。
	timer := time.NewTimer(8 * time.Second)
	defer timer.Stop()
	select {
	case <-timer.C:
		astraAgentScheduleTick()
	}
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		astraAgentScheduleTick()
	}
}

func astraAgentStartP8Workers() {
	go astraAgentResumeScheduleRuns()
	go astraAgentScheduleLoop()
}
