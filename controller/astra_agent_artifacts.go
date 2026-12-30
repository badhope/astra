package controller

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
	"github.com/pmezard/go-difflib/difflib"
)

// 模块 11：产物版本历史 / Diff / 恢复，以及运行 Trace 与断点续跑接口。
// 历史版本存放在任务产物目录下的 .history/<sha256(name)前16位>/<毫秒时间戳>，只保留最近 20 个。

const astraAgentMaxArtifactVersions = 20

func astraAgentArtifactValidName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name || strings.ContainsAny(name, "/\\\x00") {
		return "", fmt.Errorf("文件名无效")
	}
	if astraSanitizeFileName(name) != name {
		return "", fmt.Errorf("文件名包含非法字符")
	}
	return name, nil
}

func astraAgentArtifactTaskDir(taskId int) string {
	return filepath.Join(astraAgentArtifactRoot, strconv.Itoa(taskId))
}

func astraAgentArtifactHistoryDir(taskId int, name string) string {
	sum := sha256.Sum256([]byte(name))
	key := hex.EncodeToString(sum[:8])
	return filepath.Join(astraAgentArtifactTaskDir(taskId), ".history", key)
}

func astraAgentArtifactHistoryVersions(taskId int, name string) []int64 {
	dir := astraAgentArtifactHistoryDir(taskId, name)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]int64, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		v, err := strconv.ParseInt(e.Name(), 10, 64)
		if err != nil || v <= 0 {
			continue
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func astraAgentReadArtifactVersion(taskId int, name, version string) ([]byte, error) {
	if version == "" || version == "current" {
		return astraAgentReadArtifactFile(astraAgentArtifactTaskDir(taskId), name)
	}
	v, err := strconv.ParseInt(version, 10, 64)
	if err != nil || v <= 0 {
		return nil, fmt.Errorf("版本号无效")
	}
	// 只在已知历史版本列表中查找，防止路径注入。
	known := false
	for _, item := range astraAgentArtifactHistoryVersions(taskId, name) {
		if item == v {
			known = true
			break
		}
	}
	if !known {
		return nil, os.ErrNotExist
	}
	full := filepath.Join(astraAgentArtifactHistoryDir(taskId, name), strconv.FormatInt(v, 10))
	return astraAgentReadArtifactFile(astraAgentArtifactHistoryDir(taskId, name), filepath.Base(full))
}

// astraAgentArchiveArtifactVersion 在覆盖产物前把旧内容归档；失败不阻塞新文件保存。
func astraAgentArchiveArtifactVersion(taskId int, name string) {
	if taskId <= 0 {
		return
	}
	data, err := astraAgentReadArtifactFile(astraAgentArtifactTaskDir(taskId), name)
	if err != nil {
		return
	}
	hdir := astraAgentArtifactHistoryDir(taskId, name)
	if err := os.MkdirAll(hdir, 0o700); err != nil {
		return
	}
	_ = os.Chmod(filepath.Dir(hdir), 0o700)
	_ = os.Chmod(hdir, 0o700)
	ms := time.Now().UnixMilli()
	var f *os.File
	for i := 0; i < 20; i++ {
		v := ms + int64(i)
		candidate := filepath.Join(hdir, strconv.FormatInt(v, 10))
		if _, e := os.Lstat(candidate); e == nil {
			continue
		}
		f, err = os.OpenFile(candidate, os.O_WRONLY|os.O_CREATE|os.O_EXCL|openNoFollow, 0o600)
		if err == nil {
			break
		}
		if os.IsExist(err) {
			continue
		}
		return
	}
	if f == nil {
		return
	}
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		return
	}
	versions := astraAgentArtifactHistoryVersions(taskId, name)
	if len(versions) > astraAgentMaxArtifactVersions {
		for _, old := range versions[:len(versions)-astraAgentMaxArtifactVersions] {
			_ = os.Remove(filepath.Join(hdir, strconv.FormatInt(old, 10)))
		}
	}
}

func astraAgentFileSHA256(path string) string {
	f, err := os.OpenFile(path, os.O_RDONLY|openNoFollow, 0)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(f, astraAgentMaxArtifactBytes+1)); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

type astraAgentArtifactVersionDTO struct {
	Version   string `json:"version"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	CreatedAt int64  `json:"created_at"`
	Current   bool   `json:"current"`
}

// AstraAgentArtifactVersions 返回某产物的当前版本与历史版本列表（当前优先，历史按时间倒序）。
func AstraAgentArtifactVersions(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	task, err := model.GetAstraAgentTask(id, userId)
	if err != nil || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	name, err := astraAgentArtifactValidName(c.Param("name"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	tdir := astraAgentArtifactTaskDir(task.Id)
	versions := []astraAgentArtifactVersionDTO{}
	if st, e := os.Lstat(filepath.Join(tdir, name)); e == nil && st.Mode().IsRegular() && st.Mode()&os.ModeSymlink == 0 {
		versions = append(versions, astraAgentArtifactVersionDTO{
			Version: "current", Size: st.Size(), SHA256: astraAgentFileSHA256(filepath.Join(tdir, name)),
			CreatedAt: st.ModTime().UnixMilli(), Current: true,
		})
	}
	hist := astraAgentArtifactHistoryVersions(task.Id, name)
	for i := len(hist) - 1; i >= 0; i-- {
		v := hist[i]
		full := filepath.Join(astraAgentArtifactHistoryDir(task.Id, name), strconv.FormatInt(v, 10))
		st, e := os.Lstat(full)
		if e != nil || !st.Mode().IsRegular() {
			continue
		}
		versions = append(versions, astraAgentArtifactVersionDTO{
			Version: strconv.FormatInt(v, 10), Size: st.Size(), SHA256: astraAgentFileSHA256(full), CreatedAt: v,
		})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"name": name, "versions": versions}})
}

// astraAgentSplitDiffLines 把文本拆成行，统一 LF，忽略末尾换行造成的空行。
func astraAgentSplitDiffLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if s == "" {
		return []string{}
	}
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// astraAgentUnifiedDiff 使用 difflib 的匹配块生成单 hunk 全文件 unified diff（保持
// `@@ -1,n +1,m @@` 格式，供 CLI --apply 组装 git patch），并返回新增/删除行数。
// 行数过大时使用摘要回退，避免 difflib 在大文件上耗时过多。
func astraAgentUnifiedDiff(name, oldText, newText string) (string, int, int) {
	if oldText == newText {
		return "", 0, 0
	}
	oldLines := astraAgentSplitDiffLines(oldText)
	newLines := astraAgentSplitDiffLines(newText)
	added, deleted := 0, 0
	ops := make([]string, 0, len(oldLines)+len(newLines))
	n, m := len(oldLines), len(newLines)
	if n*m > 400000 || n+m > 3000 {
		// 摘要回退
		for _, l := range oldLines {
			ops = append(ops, "-"+l)
			deleted++
			if len(ops) > 300 {
				ops = append(ops, "…（旧文件其余行省略）")
				break
			}
		}
		ops = append(ops, "--- 内容过大，仅展示旧/新文件行数变化 ---")
		for _, l := range newLines {
			ops = append(ops, "+"+l)
			added++
			if len(ops) > 600 {
				ops = append(ops, "…（新文件其余行省略）")
				break
			}
		}
	} else {
		matcher := difflib.NewMatcher(oldLines, newLines)
		for _, block := range matcher.GetOpCodes() {
			switch block.Tag {
			case 'e':
				for _, line := range oldLines[block.I1:block.I2] {
					ops = append(ops, " "+line)
				}
			case 'd':
				for _, line := range oldLines[block.I1:block.I2] {
					ops = append(ops, "-"+line)
					deleted++
				}
			case 'i':
				for _, line := range newLines[block.J1:block.J2] {
					ops = append(ops, "+"+line)
					added++
				}
			case 'r':
				for _, line := range oldLines[block.I1:block.I2] {
					ops = append(ops, "-"+line)
					deleted++
				}
				for _, line := range newLines[block.J1:block.J2] {
					ops = append(ops, "+"+line)
					added++
				}
			}
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n", name, name)
	fmt.Fprintf(&b, "@@ -1,%d +1,%d @@\n", n, m)
	for _, op := range ops {
		b.WriteString(op)
		b.WriteString("\n")
	}
	diff := b.String()
	if len(diff) > 120000 {
		diff = diff[:120000] + "\n…（diff 过长，已截断）\n"
	}
	return diff, added, deleted
}

// AstraAgentArtifactDiff 返回历史版本（默认最近一版）到当前内容的行级 diff。
func AstraAgentArtifactDiff(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	task, err := model.GetAstraAgentTask(id, userId)
	if err != nil || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	name, err := astraAgentArtifactValidName(c.Param("name"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	current, err := astraAgentReadArtifactVersion(task.Id, name, "current")
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "当前产物文件不存在"})
		return
	}
	version := strings.TrimSpace(c.Query("version"))
	if version == "" || version == "current" {
		hist := astraAgentArtifactHistoryVersions(task.Id, name)
		if len(hist) == 0 {
			c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
				"name": name, "from_version": "", "to_version": "current", "diff": "", "added": 0, "deleted": 0, "message": "暂无历史版本可对比",
			}})
			return
		}
		version = strconv.FormatInt(hist[len(hist)-1], 10)
	}
	oldData, err := astraAgentReadArtifactVersion(task.Id, name, version)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "历史版本不存在"})
		return
	}
	nameForDiff := name
	diff, added, deleted := astraAgentUnifiedDiff(nameForDiff, string(oldData), string(current))
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"name": name, "from_version": version, "to_version": "current", "diff": diff, "added": added, "deleted": deleted,
	}})
}

// AstraAgentArtifactRestore 把产物恢复到指定历史版本；恢复前当前内容会继续归档为新历史版本，可再次回退。
func AstraAgentArtifactRestore(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	task, err := model.GetAstraAgentTask(id, userId)
	if err != nil || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	name, err := astraAgentArtifactValidName(c.Param("name"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	var req struct {
		Version string `json:"version"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Version) == "" || req.Version == "current" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请指定要恢复的历史版本"})
		return
	}
	data, err := astraAgentReadArtifactVersion(task.Id, name, req.Version)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "历史版本不存在"})
		return
	}
	art, err := astraAgentSaveArtifact(task.Id, name, data)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "恢复失败：" + err.Error()})
		return
	}
	art.Step = len(astraAgentParseStepsJSON(task.StepsJson))
	// 如果工作区里存在同名普通文件，同步覆盖，保证后续断点续跑读取到恢复后的内容。
	if ws, ok := astraAgentTaskWorkspace(task); ok {
		if fi, e := os.Lstat(filepath.Join(ws, name)); e == nil && fi.Mode().IsRegular() && fi.Mode()&os.ModeSymlink == 0 {
			_ = astraAgentWriteWorkspaceFile(ws, name, data)
		}
	}
	astraAgentEventPublish(task.Id)
	astraTraceEvent(task.Id, "artifact_restored", map[string]any{"name": name, "from_version": req.Version, "size": len(data)}, 0)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"artifact": art, "restored_from": req.Version}})
}

func astraAgentParseStepsJSON(raw string) []astraAgentStep {
	steps := []astraAgentStep{}
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &steps)
	}
	return steps
}

// AstraAgentTaskTrace 返回任务运行 Trace 事件与汇总指标（耗时、模型/工具调用、缓存命中、费用）。
func AstraAgentTaskTrace(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	task, err := model.GetAstraAgentTask(id, userId)
	if err != nil || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	steps := astraAgentParseStepsJSON(task.StepsJson)
	summary := astraAgentTraceSummary(task, steps)
	rows := model.ListAstraAgentTraceEvents(task.Id, 400)
	events := make([]astraAgentTraceEventDTO, 0, len(rows))
	for _, r := range rows {
		if r == nil {
			continue
		}
		payload := map[string]any{}
		if r.PayloadJson != "" {
			_ = json.Unmarshal([]byte(r.PayloadJson), &payload)
		}
		events = append(events, astraAgentTraceEventDTO{
			Id: r.Id, TraceId: r.TraceId, SpanId: r.SpanId, ParentSpanId: r.ParentSpanId,
			Kind: r.Kind, Status: r.Status, Level: r.Level, Payload: payload, DurationMs: r.DurationMs, CreatedAt: r.CreatedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"task_id": task.Id,
			"status":  task.Status,
			"summary": summary,
			"events":  events,
			"plan":    astraAgentParsePlanItems(task.PlanJson),
		},
	})
}

// astraAgentTaskCanResume 判断失败/停止任务是否还可以从原工作区断点续跑。
func astraAgentTaskCanResume(task *model.AstraAgentTask) bool {
	if task == nil || (task.Status != "failed" && task.Status != "stopped") {
		return false
	}
	ws, ok := astraAgentTaskWorkspace(task)
	if !ok {
		return false
	}
	fi, err := os.Lstat(ws)
	return err == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0
}

// AstraAgentResumeTask 手动断点续跑失败/已停止的任务：复用原步骤、计划、产物与工作区，继续追加执行。
func AstraAgentResumeTask(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	task, err := model.GetAstraAgentTask(id, userId)
	if err != nil || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	if !astraAgentCanWriteTask(task, userId) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能续跑任务"})
		return
	}
	if task.Status != "failed" && task.Status != "stopped" {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "只有失败或已停止的任务可以断点续跑"})
		return
	}
	if !astraAgentTaskCanResume(task) {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "原任务工作区已过期或已被清理，无法断点续跑，请新建任务"})
		return
	}
	var req struct {
		ExtraSteps int `json:"extra_steps"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.ExtraSteps <= 0 {
		req.ExtraSteps = 10
	}
	if req.ExtraSteps > 30 {
		req.ExtraSteps = 30
	}
	if task.ProjectId > 0 {
		if n, _ := model.CountActiveAstraAgentTasksByProjectAny(task.ProjectId); n > 0 {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该项目已有其他进行中的任务，请等待完成或先停止后再续跑"})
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
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务已达到单任务金额上限，无法继续续跑；请新建任务并调高上限"})
			return
		}
		q, _ := model.GetUserQuota(task.UserId, true)
		if q <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "余额不足，请先充值后再续跑"})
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
	fields := map[string]any{
		"status":                "queued",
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
		"extra_steps":  req.ExtraSteps,
		"max_steps":    newMax,
		"resume_count": task.ResumeCount + 1,
		"at":           now,
	})
	ok, limitHit, dailyLimitHit, err := model.RequeueAstraAgentTaskWithLimits(model.AstraAgentRequeueOptions{
		TaskId:                    id,
		OwnerUserId:               task.UserId,
		Statuses:                  []string{"failed", "stopped"},
		Fields:                    fields,
		ActiveLimit:               activeLimit,
		EnforceDailyFollowupLimit: true,
		TraceKind:                 "task_resumed",
		TracePayloadJson:          string(tracePayload),
		TraceNow:                  now,
	})
	if err != nil {
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "unique constraint") {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "已有另一个 Agent 任务在排队或运行，请等它结束后再续跑"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "续跑失败，请稍后重试"})
		return
	}
	if dailyLimitHit {
		c.JSON(http.StatusTooManyRequests, gin.H{"success": false, "message": "今日续跑/追问次数已达上限，请明天再试或新建任务"})
		return
	}
	if limitHit {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": fmt.Sprintf("已有 %d 个 Agent 任务在排队或运行，请等其中一个结束或先停止一个再续跑", activeLimit)})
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
	}
	astraAgentEventPublish(id)
	astraAgentAuditTaskAction(c, task, "task.resume", "断点续跑任务")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraTaskDTO(fresh, true)})
}

// AstraAgentTaskTraceExport 导出任务 trace：format=otlp 返回 OTLP JSON（供 OpenTelemetry/Langfuse 兼容采集器接收），否则返回原始 JSON。
func AstraAgentTaskTraceExport(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	task, err := model.GetAstraAgentTask(id, userId)
	if err != nil || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	steps := astraAgentParseStepsJSON(task.StepsJson)
	summary := astraAgentTraceSummary(task, steps)
	rows := model.ListAstraAgentTraceEvents(task.Id, 400)
	if strings.EqualFold(strings.TrimSpace(c.Query("format")), "otlp") {
		c.JSON(http.StatusOK, astraAgentOTLPTraceExport(task, summary, rows))
		return
	}
	events := make([]astraAgentTraceEventDTO, 0, len(rows))
	for _, r := range rows {
		if r == nil {
			continue
		}
		payload := map[string]any{}
		_ = json.Unmarshal([]byte(r.PayloadJson), &payload)
		events = append(events, astraAgentTraceEventDTO{
			Id: r.Id, TraceId: r.TraceId, SpanId: r.SpanId, ParentSpanId: r.ParentSpanId,
			Kind: r.Kind, Status: r.Status, Level: r.Level, Payload: payload, DurationMs: r.DurationMs, CreatedAt: r.CreatedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"task_id": task.Id, "summary": summary, "events": events}})
}

// astraAgentOTLPTraceExport 构造 OTLP/HTTP JSON 结构的 trace；属性遵循 GenAI 语义约定常用字段。
func astraAgentOTLPTraceExport(task *model.AstraAgentTask, summary map[string]any, rows []*model.AstraAgentTraceEvent) map[string]any {
	spans := make([]map[string]any, 0, len(rows))
	traceID := astraTraceIDForTask(task.Id)
	for _, r := range rows {
		if r == nil {
			continue
		}
		spanID := r.SpanId
		if spanID == "" {
			spanID = astraTraceSpanID(task.Id, r.CreatedAt, r.Kind)
		}
		start := r.CreatedAt
		if start <= 0 {
			start = common.GetTimestamp()
		}
		startNano := strconv.FormatInt(start*1e9, 10)
		endNano := strconv.FormatInt(start*1e9+r.DurationMs*1e6, 10)
		attrs := []map[string]any{
			{"key": "gen_ai.system", "value": map[string]any{"stringValue": "astra"}},
			{"key": "astra.task_id", "value": map[string]any{"intValue": task.Id}},
			{"key": "astra.kind", "value": map[string]any{"stringValue": r.Kind}},
			{"key": "astra.payload", "value": map[string]any{"stringValue": astraTruncate(r.PayloadJson, 2000)}},
		}
		for _, k := range []string{"model", "action"} {
			if v := astraAgentTracePayloadString(r.PayloadJson, k); v != "" {
				attrName := "gen_ai.request.model"
				if k == "action" {
					attrName = "gen_ai.operation.name"
				}
				attrs = append(attrs, map[string]any{"key": attrName, "value": map[string]any{"stringValue": v}})
			}
		}
		for k, attrName := range map[string]string{"prompt_tokens": "gen_ai.usage.input_tokens", "completion_tokens": "gen_ai.usage.output_tokens"} {
			if n := astraAgentTracePayloadInt(r.PayloadJson, k); n > 0 {
				attrs = append(attrs, map[string]any{"key": attrName, "value": map[string]any{"intValue": n}})
			}
		}
		statusCode := "STATUS_CODE_UNSET"
		if r.Status == "error" {
			statusCode = "STATUS_CODE_ERROR"
		} else if r.Status == "ok" {
			statusCode = "STATUS_CODE_OK"
		}
		spans = append(spans, map[string]any{
			"traceId":           traceID,
			"spanId":            spanID,
			"parentSpanId":      r.ParentSpanId,
			"name":              r.Kind,
			"kind":              "SPAN_KIND_INTERNAL",
			"startTimeUnixNano": startNano,
			"endTimeUnixNano":   endNano,
			"attributes":        attrs,
			"status":            map[string]any{"code": statusCode},
		})
	}
	return map[string]any{
		"resourceSpans": []map[string]any{{
			"resource": map[string]any{"attributes": []map[string]any{
				{"key": "service.name", "value": map[string]any{"stringValue": "astra"}},
			}},
			"scopeSpans": []map[string]any{{
				"scope": map[string]any{"name": "astra.agent"},
				"spans": spans,
			}},
		}},
	}
}

func astraAgentTracePayloadString(payloadJSON, key string) string {
	var m map[string]any
	if json.Unmarshal([]byte(payloadJSON), &m) != nil {
		return ""
	}
	if v, ok := m[key]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

func astraAgentTracePayloadInt(payloadJSON, key string) int {
	var m map[string]any
	if json.Unmarshal([]byte(payloadJSON), &m) != nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	}
	return 0
}
