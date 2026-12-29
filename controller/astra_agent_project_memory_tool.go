package controller

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
)

const astraAgentRememberMaxNote = 500

var astraAgentRememberCategories = map[string]string{
	"":             "备注",
	"note":         "备注",
	"convention":   "约定",
	"architecture": "架构",
	"command":      "命令",
	"gotcha":       "坑点",
	"decision":     "决策",
	"pitfall":      "坑点",
	"约定":           "约定",
	"架构":           "架构",
	"命令":           "命令",
	"坑点":           "坑点",
	"决策":           "决策",
	"备注":           "备注",
}

// astraAgentRememberProjectTool 让 Agent 把跨任务可复用的项目知识追加到项目长期记忆。
// 这是有界写入：单条最多 500 字、总记忆不超过项目上限，重复内容会被去重，不能覆盖用户原有记忆。
func astraAgentRememberProjectTool(taskId, userId int, raw string) (string, error) {
	task, err := model.GetAstraAgentTaskById(taskId)
	if err != nil || task == nil {
		return "", fmt.Errorf("读取当前任务失败")
	}
	if task.ProjectId <= 0 {
		return "", fmt.Errorf("当前任务没有绑定项目工作区，无法写入项目记忆")
	}
	if !astraAgentCanWriteTask(task, userId) {
		return "", fmt.Errorf("当前用户没有该项目工作区的写权限")
	}
	project, err := model.GetAstraAgentProjectById(task.ProjectId)
	if err != nil || project == nil {
		return "", fmt.Errorf("项目工作区不存在")
	}
	var payload struct {
		Note     string `json:"note"`
		Content  string `json:"content"`
		Text     string `json:"text"`
		Category string `json:"category"`
		Kind     string `json:"kind"`
	}
	note := ""
	category := ""
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "{") && json.Unmarshal([]byte(trimmed), &payload) == nil {
		note = strings.TrimSpace(payload.Note)
		if note == "" {
			note = strings.TrimSpace(payload.Content)
		}
		if note == "" {
			note = strings.TrimSpace(payload.Text)
		}
		category = strings.TrimSpace(payload.Category)
		if category == "" {
			category = strings.TrimSpace(payload.Kind)
		}
	} else {
		note = trimmed
	}
	note = strings.ReplaceAll(note, "\r\n", "\n")
	note = strings.ReplaceAll(note, "\r", "\n")
	note = strings.TrimSpace(note)
	if note == "" {
		return "", fmt.Errorf("remember_project 需要 note（要记住的项目约定、测试命令、架构要点或坑点）")
	}
	if strings.ContainsRune(note, 0) {
		return "", fmt.Errorf("记忆内容包含非法字符")
	}
	if utf8.RuneCountInString(note) > astraAgentRememberMaxNote {
		return "", fmt.Errorf("单条项目记忆最多 %d 字，请压缩成一条可复用的结论", astraAgentRememberMaxNote)
	}
	label, ok := astraAgentRememberCategories[strings.ToLower(category)]
	if !ok {
		label = astraAgentRememberCategories[category]
	}
	if label == "" {
		label = "备注"
	}
	line := fmt.Sprintf("- [%s] %s", label, note)
	current := strings.TrimSpace(project.Memory)
	if strings.Contains(current, line) || strings.Contains(current, note) {
		return "项目记忆里已经存在相同内容，无需重复记录。", nil
	}
	next := line
	if current != "" {
		next = current + "\n" + line
	}
	if utf8.RuneCountInString(next) > astraAgentProjectMaxMemory {
		return "", fmt.Errorf("项目记忆已接近或超过 %d 字上限，请先让用户在项目设置里精简旧记忆后再记录", astraAgentProjectMaxMemory)
	}
	now := common.GetTimestamp()
	if err := model.UpdateAstraAgentProjectById(project.Id, map[string]any{"memory": next, "updated_at": now}); err != nil {
		return "", fmt.Errorf("写入项目记忆失败：%v", err)
	}
	astraTraceEvent(taskId, "project_memory_remembered", map[string]any{"category": label, "note": astraTruncate(note, 200)}, 0)
	return fmt.Sprintf("已追加到项目长期记忆（当前约 %d/%d 字）：\n%s\n后续同项目任务会自动看到这条记忆。", utf8.RuneCountInString(next), astraAgentProjectMaxMemory, line), nil
}

// 保持 time 引用，便于后续加入记忆时间戳与过期清理。
var _ = time.Now
