package controller

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

const (
	astraAgentUserSkillMaxCount       = 20
	astraAgentUserSkillMaxContent     = 12000
	astraAgentUserSkillMaxFiles       = 12
	astraAgentUserSkillMaxFileContent = 8000
	astraAgentUserSkillMaxFilesTotal  = 30000
)

func astraAgentSkillFileItems(skillId int) []gin.H {
	if skillId <= 0 {
		return []gin.H{}
	}
	rows, err := model.ListAstraAgentSkillFiles(skillId)
	if err != nil {
		return []gin.H{}
	}
	out := make([]gin.H, 0, len(rows))
	for _, f := range rows {
		if f == nil {
			continue
		}
		out = append(out, gin.H{"path": f.Path, "content": f.Content, "size": len(f.Content)})
	}
	return out
}

func astraAgentSkillItem(row *model.AstraAgentSkill) gin.H {
	return gin.H{
		"id":          row.Id,
		"name":        row.Name,
		"description": row.Description,
		"content":     row.Content,
		"files":       astraAgentSkillFileItems(row.Id),
		"source":      "user",
		"created_at":  row.CreatedAt,
		"updated_at":  row.UpdatedAt,
	}
}

func astraAgentNormalizeSkillFilePath(raw string) (string, string) {
	path := strings.Trim(strings.TrimSpace(raw), "/")
	if path == "" || len(path) > 120 {
		return "", "参考文件路径需为 1–120 个字符"
	}
	if strings.Contains(path, "\\") || strings.Contains(path, "//") || strings.Contains(path, "..") || strings.ContainsAny(path, "\x00\r\n") {
		return "", "参考文件路径不能包含反斜杠、//、.. 或换行"
	}
	if strings.HasPrefix(path, "/") || strings.HasSuffix(path, "/") {
		return "", "参考文件路径必须是技能包内的相对路径"
	}
	for _, seg := range strings.Split(path, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
			return "", "参考文件路径不能包含空段、. 或隐藏目录"
		}
		for _, r := range seg {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-') {
				return "", "参考文件路径只能包含字母、数字、点、下划线、连字符和 /"
			}
		}
	}
	if !astraAgentSkillRefExtAllowed(path) {
		return "", "参考文件仅支持文本类扩展名（md、txt、json、yaml、py、js、ts、sh、sql、html、css、go 等）"
	}
	return path, ""
}

// AstraAgentListSkills 列出当前用户的技能库与服务器内置只读技能。
func AstraAgentListSkills(c *gin.Context) {
	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	items := make([]gin.H, 0, 24)
	userCount := 0
	if rows, err := model.ListAstraAgentSkills(userId); err == nil {
		for _, row := range rows {
			if row == nil {
				continue
			}
			items = append(items, astraAgentSkillItem(row))
			userCount++
		}
	}
	for _, sk := range astraAgentLoadSkills() {
		items = append(items, gin.H{
			"id":          0,
			"name":        sk.Name,
			"description": sk.Description,
			"content":     sk.Body,
			"source":      "server",
			"readonly":    true,
		})
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"items": items,
			"limits": gin.H{
				"max_count":        astraAgentUserSkillMaxCount,
				"max_name":         60,
				"max_description":  200,
				"max_content":      astraAgentUserSkillMaxContent,
				"max_files":        astraAgentUserSkillMaxFiles,
				"max_file_content": astraAgentUserSkillMaxFileContent,
				"max_files_total":  astraAgentUserSkillMaxFilesTotal,
				"user_count":       userCount,
			},
		},
	})
}

// AstraAgentSaveSkill 新建或更新当前用户的 Agent 技能（同名覆盖）。
func AstraAgentSaveSkill(c *gin.Context) {
	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Content     string `json:"content"`
		Files       []struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		} `json:"files"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式错误"})
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Description = strings.TrimSpace(req.Description)
	req.Content = strings.TrimSpace(req.Content)
	if n := utf8.RuneCountInString(req.Name); n < 1 || n > 60 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "技能名称需为 1–60 个字符"})
		return
	}
	if strings.ContainsAny(req.Name, "/\\\n\r\t") {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "技能名称不能包含斜杠或换行符"})
		return
	}
	if utf8.RuneCountInString(req.Description) > 200 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "技能说明不能超过 200 个字符"})
		return
	}
	if n := utf8.RuneCountInString(req.Content); n < 1 || n > astraAgentUserSkillMaxContent {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "技能内容需为 1–12000 个字符"})
		return
	}
	var fileRows []*model.AstraAgentSkillFile
	if req.Files != nil {
		if len(req.Files) > astraAgentUserSkillMaxFiles {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "参考文件最多 12 个"})
			return
		}
		seen := map[string]bool{}
		total := 0
		for _, f := range req.Files {
			path, msg := astraAgentNormalizeSkillFilePath(f.Path)
			if msg != "" {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": msg})
				return
			}
			if seen[path] {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "参考文件路径重复：" + path})
				return
			}
			seen[path] = true
			content := strings.TrimSpace(f.Content)
			if content == "" {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "参考文件 " + path + " 内容不能为空"})
				return
			}
			if utf8.RuneCountInString(content) > astraAgentUserSkillMaxFileContent {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "参考文件 " + path + " 内容最多 8000 个字符"})
				return
			}
			total += utf8.RuneCountInString(content)
			if total > astraAgentUserSkillMaxFilesTotal {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "参考文件总内容最多 30000 个字符"})
				return
			}
			now := common.GetTimestamp()
			fileRows = append(fileRows, &model.AstraAgentSkillFile{Path: path, Content: content, CreatedAt: now, UpdatedAt: now})
		}
	}
	existing, err := model.GetAstraAgentSkillByName(userId, req.Name)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取技能失败"})
		return
	}
	if existing == nil {
		rows, _ := model.ListAstraAgentSkills(userId)
		if len(rows) >= astraAgentUserSkillMaxCount {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "技能数量已达上限（20 个），请先删除不用的技能"})
			return
		}
	}
	sk, err := model.SaveAstraAgentSkill(userId, req.Name, req.Description, req.Content)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存技能失败"})
		return
	}
	if req.Files != nil {
		if err := model.ReplaceAstraAgentSkillFiles(userId, sk.Id, fileRows); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存技能参考文件失败"})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "技能已保存", "data": astraAgentSkillItem(sk)})
}

// AstraAgentDeleteSkill 删除当前用户的技能。
func AstraAgentDeleteSkill(c *gin.Context) {
	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "技能编号无效"})
		return
	}
	ok, err := model.DeleteAstraAgentSkill(id, userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除技能失败"})
		return
	}
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "技能不存在"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "技能已删除"})
}

// AstraAgentTrustHooks 让当前任务信任工作区 .agents/hooks.json 的当前摘要；digest 不一致时拒绝，
// 避免用户确认后文件又被改成其它命令。传 trusted=false 可撤销信任。
func AstraAgentTrustHooks(c *gin.Context) {
	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "任务编号无效"})
		return
	}
	var req struct {
		Digest  string `json:"digest"`
		Trusted *bool  `json:"trusted"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式错误"})
		return
	}
	req.Digest = strings.ToLower(strings.TrimSpace(req.Digest))
	trusted := true
	if req.Trusted != nil {
		trusted = *req.Trusted
	}
	t, err := model.GetAstraAgentTask(id, userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取任务失败"})
		return
	}
	if t == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	if !astraAgentCanWriteTask(t, userId) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能修改任务 Hooks 信任状态"})
		return
	}
	ws, ok := astraAgentTaskWorkspace(t)
	if !ok {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务工作区不存在或已回收"})
		return
	}
	hooks, digest, events, herr := astraAgentProjectHooks(ws)
	if herr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "项目 hooks.json 无法读取或格式错误"})
		return
	}
	if digest == "" || len(hooks) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "任务工作区没有可用的 .agents/hooks.json"})
		return
	}
	newDigest := ""
	if trusted {
		if req.Digest == "" || req.Digest != digest {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "hooks.json 已变化，请刷新后重新确认", "data": gin.H{"digest": digest, "count": len(hooks), "events": events}})
			return
		}
		newDigest = digest
	}
	okUpdate, err := model.UpdateAstraAgentTaskIfActiveAny(id, map[string]any{
		"trusted_hooks_digest": newDigest,
		"updated_at":           common.GetTimestamp(),
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存信任设置失败"})
		return
	}
	if !okUpdate {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务已结束，无法再修改 Hooks 信任状态"})
		return
	}
	astraAgentEventPublish(id)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": map[bool]string{true: "已信任当前项目 Hooks", false: "已撤销项目 Hooks 信任"}[trusted],
		"data": gin.H{
			"digest":  digest,
			"count":   len(hooks),
			"events":  events,
			"trusted": trusted,
		},
	})
}
