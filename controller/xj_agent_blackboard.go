package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const (
	xjAgentBlackboardMaxKey     = 80
	xjAgentBlackboardMaxContent = 4000
	xjAgentBlackboardMaxEntries = 100
)

func xjAgentBlackboardCleanKey(raw string) string {
	key := strings.TrimSpace(raw)
	key = strings.ReplaceAll(key, "\n", " ")
	key = strings.ReplaceAll(key, "\r", " ")
	if utf8.RuneCountInString(key) > xjAgentBlackboardMaxKey {
		key = string([]rune(key)[:xjAgentBlackboardMaxKey])
	}
	return strings.TrimSpace(key)
}

// xjAgentBlackboardWriteTool 写入或覆盖共享黑板条目。进程内/跨子 Agent 共享，按 task_id 隔离。
func xjAgentBlackboardWriteTool(taskId int, raw string) (string, error) {
	if taskId <= 0 {
		return "", fmt.Errorf("缺少任务上下文")
	}
	args := map[string]any{}
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "{") {
		_ = json.Unmarshal([]byte(raw), &args)
	}
	key := xjAgentBlackboardCleanKey(xjAgentArgString(args, raw, "key", "name", "title"))
	content := strings.TrimSpace(xjAgentArgString(args, "", "content", "value", "text", "note"))
	author := strings.TrimSpace(xjAgentArgString(args, "", "author", "from"))
	if key == "" {
		return "", fmt.Errorf("blackboard_write 需要 key 参数")
	}
	if content == "" {
		return "", fmt.Errorf("blackboard_write 需要 content 参数")
	}
	if utf8.RuneCountInString(content) > xjAgentBlackboardMaxContent {
		return "", fmt.Errorf("共享黑板单条内容不能超过 %d 字", xjAgentBlackboardMaxContent)
	}
	if author == "" {
		author = "main"
	}
	if utf8.RuneCountInString(author) > 40 {
		author = string([]rune(author)[:40])
	}
	if err := model.UpsertXjAgentBlackboardEntry(taskId, key, author, content, time.Now().Unix()); err != nil {
		return "", fmt.Errorf("写入共享黑板失败：%w", err)
	}
	return fmt.Sprintf("已写入共享黑板：%s（%d 字，后续步骤和子 Agent 可读取）", key, utf8.RuneCountInString(content)), nil
}

// xjAgentBlackboardReadTool 读取共享黑板，可按 key 精确查看或列出全部条目。
func xjAgentBlackboardReadTool(taskId int, raw string) (string, error) {
	if taskId <= 0 {
		return "", fmt.Errorf("缺少任务上下文")
	}
	args := map[string]any{}
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "{") {
		_ = json.Unmarshal([]byte(raw), &args)
	}
	key := xjAgentBlackboardCleanKey(xjAgentArgString(args, "", "key", "name"))
	if key != "" {
		row, err := model.GetXjAgentBlackboardEntry(taskId, key)
		if err != nil || row == nil {
			return fmt.Sprintf("共享黑板没有 key=%s 的条目", key), nil
		}
		return fmt.Sprintf("## %s（by %s）\n%s", row.Key, row.Author, row.Content), nil
	}
	rows, err := model.ListXjAgentBlackboardEntries(taskId, xjAgentBlackboardMaxEntries)
	if err != nil {
		return "", fmt.Errorf("读取共享黑板失败：%w", err)
	}
	if len(rows) == 0 {
		return "共享黑板为空。可用 blackboard_write 记录关键结论、文件清单或待办，方便并行子 Agent 复用。", nil
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("共享黑板（%d 条，按更新时间倒序）：\n", len(rows)))
	total := 0
	for _, row := range rows {
		entry := fmt.Sprintf("\n## %s（by %s）\n%s\n", row.Key, row.Author, row.Content)
		if total+utf8.RuneCountInString(entry) > 9000 {
			b.WriteString("\n…其余条目已截断，请用 key 精确读取。")
			break
		}
		b.WriteString(entry)
		total += utf8.RuneCountInString(entry)
	}
	return strings.TrimSpace(b.String()), nil
}

// XjAgentTaskBlackboard 返回任务的共享黑板内容（任务所有者可读）。
func XjAgentTaskBlackboard(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	task, err := model.GetXjAgentTask(id, userId)
	if err != nil || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	rows, err := model.ListXjAgentBlackboardEntries(task.Id, xjAgentBlackboardMaxEntries)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取共享黑板失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"task_id": task.Id, "entries": rows}})
}
