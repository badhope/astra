package controller

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

const (
	astraPromptTemplateMaxCount   = 50
	astraPromptTemplateMaxName    = 30
	astraPromptTemplateMaxTitle   = 40
	astraPromptTemplateMaxDesc    = 200
	astraPromptTemplateMaxContent = 8000
)

var astraPromptNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,29}$`)

type astraPromptBuiltin struct {
	Name        string
	Title       string
	Description string
	Content     string
}

// 内置只读斜杠指令：对标 Codex custom prompts，开箱即可在对话框输入 / 指令名 使用。
var astraPromptBuiltins = []astraPromptBuiltin{
	{
		Name: "review", Title: "代码审查",
		Description: "按严重程度审查代码或方案，给出文件位置与修改建议",
		Content:     "请审查下面的代码或方案，按严重程度（高/中/低）列出问题。每条写清：位置（文件:行或模块）、影响、触发条件、修改建议；没有发现问题的部分也简要说明检查范围。只指出真实存在的问题，不要泛泛而谈。\n\n待审查内容：\n{{args}}",
	},
	{
		Name: "explain", Title: "代码解释",
		Description: "逐段解释代码作用、数据流与潜在坑",
		Content:     "请解释下面代码的作用与执行流程：先给一句话概括，再按关键步骤说明数据流与状态变化，最后指出边界条件、潜在坑和可读性改进建议。\n\n代码：\n{{args}}",
	},
	{
		Name: "test", Title: "补测试",
		Description: "为功能或代码设计可运行测试，覆盖边界与错误输入",
		Content:     "请为下面的功能或代码设计可运行的测试用例，覆盖正常路径、边界条件和错误输入；说明每个用例验证什么，如果信息不足请先列出需要补充的假设，不要编造不存在的接口。\n\n目标：\n{{args}}",
	},
	{
		Name: "polish", Title: "润色文字",
		Description: "保持原意，去掉模板化腔调，增强画面感与节奏",
		Content:     "请润色下面的文字：保持事实、观点和确定程度不变，语言自然、有画面感与节奏，去掉空话、套话和模板化 AI 腔，直接给出润色后的版本，不要附加解释。\n\n原文：\n{{args}}",
	},
	{
		Name: "plan", Title: "拆解计划",
		Description: "把目标拆成可执行步骤，标出产出、依赖、验收与风险",
		Content:     "请把下面的目标拆成可执行的步骤清单：每一步写清要做什么、产出物、依赖和验收标准，并指出主要风险与需要提前确认的信息。\n\n目标：\n{{args}}",
	},
}

// 对话级系统命令名由前端直接拦截执行，提示词模板不能占用，避免 /compact 等命令行为冲突。
var astraPromptReservedSystemNames = map[string]string{
	"compact": "压缩上下文",
	"fork":    "创建分支",
	"rewind":  "回退一步",
	"new":     "新建对话",
	"export":  "导出 Markdown",
	"help":    "命令帮助",
}

func astraPromptReservedSystemName(name string) (string, bool) {
	label, ok := astraPromptReservedSystemNames[strings.ToLower(strings.TrimSpace(name))]
	return label, ok
}

func astraPromptBuiltinByName(name string) *astraPromptBuiltin {
	name = strings.ToLower(strings.TrimSpace(name))
	for i := range astraPromptBuiltins {
		if astraPromptBuiltins[i].Name == name {
			return &astraPromptBuiltins[i]
		}
	}
	return nil
}

func astraPromptTemplateItem(row *model.AstraPromptTemplate) gin.H {
	return gin.H{
		"id":          row.Id,
		"name":        row.Name,
		"title":       row.Title,
		"description": row.Description,
		"content":     row.Content,
		"source":      "user",
		"builtin":     false,
		"readonly":    false,
		"created_at":  row.CreatedAt,
		"updated_at":  row.UpdatedAt,
	}
}

func astraPromptBuiltinItem(b astraPromptBuiltin) gin.H {
	return gin.H{
		"id":          0,
		"name":        b.Name,
		"title":       b.Title,
		"description": b.Description,
		"content":     b.Content,
		"source":      "builtin",
		"builtin":     true,
		"readonly":    true,
		"created_at":  0,
		"updated_at":  0,
	}
}

func astraPromptValidateTemplate(name, title, description, content string) (string, string, string, string, string) {
	name = strings.ToLower(strings.TrimSpace(name))
	title = strings.TrimSpace(title)
	description = strings.TrimSpace(description)
	content = strings.TrimSpace(content)
	if utf8.RuneCountInString(name) < 2 || utf8.RuneCountInString(name) > astraPromptTemplateMaxName || !astraPromptNameRe.MatchString(name) {
		return "", "", "", "", "指令名需为 2–30 位小写字母、数字、下划线或连字符，且以字母或数字开头"
	}
	if title == "" {
		title = name
	}
	if utf8.RuneCountInString(title) > astraPromptTemplateMaxTitle {
		return "", "", "", "", "指令标题最多 40 个字符"
	}
	if utf8.RuneCountInString(description) > astraPromptTemplateMaxDesc {
		return "", "", "", "", "指令说明最多 200 个字符"
	}
	if content == "" {
		return "", "", "", "", "指令内容不能为空"
	}
	if utf8.RuneCountInString(content) > astraPromptTemplateMaxContent {
		return "", "", "", "", "指令内容最多 8000 个字符"
	}
	return name, title, description, content, ""
}

// AstraAgentListPromptTemplates 列出当前用户的自定义斜杠指令与内置只读指令。
func AstraAgentListPromptTemplates(c *gin.Context) {
	userId := c.GetInt("id")
	items := make([]gin.H, 0, 16)
	userCount := 0
	if userId > 0 {
		if rows, err := model.ListAstraPromptTemplates(userId); err == nil {
			for _, row := range rows {
				if row != nil {
					items = append(items, astraPromptTemplateItem(row))
					userCount++
				}
			}
		}
	}
	for _, b := range astraPromptBuiltins {
		items = append(items, astraPromptBuiltinItem(b))
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"items": items,
			"limits": gin.H{
				"max_count":     astraPromptTemplateMaxCount,
				"max_name":      astraPromptTemplateMaxName,
				"max_title":     astraPromptTemplateMaxTitle,
				"max_desc":      astraPromptTemplateMaxDesc,
				"max_content":   astraPromptTemplateMaxContent,
				"user_count":    userCount,
				"builtin_count": len(astraPromptBuiltins),
			},
		},
	})
}

// AstraAgentCreatePromptTemplate 新建当前用户的自定义斜杠指令。
func AstraAgentCreatePromptTemplate(c *gin.Context) {
	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	var req struct {
		Name        string `json:"name"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Content     string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式错误"})
		return
	}
	name, title, desc, content, msg := astraPromptValidateTemplate(req.Name, req.Title, req.Description, req.Content)
	if msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": msg})
		return
	}
	if astraPromptBuiltinByName(name) != nil {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该指令名与内置指令冲突，请换一个名称"})
		return
	}
	if label, reserved := astraPromptReservedSystemName(name); reserved {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该名称已被对话系统命令 /" + name + "（" + label + "）占用，请换一个名称"})
		return
	}
	existing, err := model.GetAstraPromptTemplateByName(userId, name)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取指令失败"})
		return
	}
	if existing != nil {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "已存在同名指令，请直接编辑或换一个名称"})
		return
	}
	rows, _ := model.ListAstraPromptTemplates(userId)
	if len(rows) >= astraPromptTemplateMaxCount {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "自定义指令数量已达上限（50 个），请先删除不用的指令"})
		return
	}
	now := common.GetTimestamp()
	row := &model.AstraPromptTemplate{
		UserId: userId, Name: name, Title: title, Description: desc, Content: content,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := model.CreateAstraPromptTemplate(row); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存指令失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "指令已创建", "data": gin.H{"template": astraPromptTemplateItem(row)}})
}

// AstraAgentUpdatePromptTemplate 修改当前用户的一条自定义斜杠指令。
func AstraAgentUpdatePromptTemplate(c *gin.Context) {
	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "指令不存在"})
		return
	}
	row, err := model.GetAstraPromptTemplateById(id, userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取指令失败"})
		return
	}
	if row == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "指令不存在"})
		return
	}
	var req struct {
		Name        string `json:"name"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Content     string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式错误"})
		return
	}
	name, title, desc, content, msg := astraPromptValidateTemplate(req.Name, req.Title, req.Description, req.Content)
	if msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": msg})
		return
	}
	if astraPromptBuiltinByName(name) != nil {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该指令名与内置指令冲突，请换一个名称"})
		return
	}
	if label, reserved := astraPromptReservedSystemName(name); reserved {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该名称已被对话系统命令 /" + name + "（" + label + "）占用，请换一个名称"})
		return
	}
	if other, e := model.GetAstraPromptTemplateByName(userId, name); e != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取指令失败"})
		return
	} else if other != nil && other.Id != id {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "已存在同名指令，请换一个名称"})
		return
	}
	now := common.GetTimestamp()
	if _, err := model.UpdateAstraPromptTemplateFields(id, userId, map[string]any{
		"name": name, "title": title, "description": desc, "content": content, "updated_at": now,
	}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存指令失败"})
		return
	}
	row.Name, row.Title, row.Description, row.Content, row.UpdatedAt = name, title, desc, content, now
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "指令已保存", "data": gin.H{"template": astraPromptTemplateItem(row)}})
}

// AstraAgentDeletePromptTemplate 删除当前用户的一条自定义斜杠指令。
func AstraAgentDeletePromptTemplate(c *gin.Context) {
	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "指令不存在"})
		return
	}
	ok, err := model.DeleteAstraPromptTemplate(id, userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除指令失败"})
		return
	}
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "指令不存在"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "指令已删除"})
}
