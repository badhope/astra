package controller

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// ---------- 跨对话长期记忆 ----------

func XjListMemories(c *gin.Context) {
	userId := c.GetInt("id")
	list, err := model.ListXjMemories(userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取记忆失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, m := range list {
		items = append(items, gin.H{"id": m.Id, "content": m.Content, "created_at": m.CreatedAt})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"memories": items}})
}

func XjAddMemory(c *gin.Context) {
	userId := c.GetInt("id")
	var req struct {
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式错误"})
		return
	}
	content := strings.TrimSpace(req.Content)
	content = strings.TrimPrefix(content, "记住")
	content = strings.TrimLeft(content, "：:,， ")
	if content == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "记忆内容不能为空"})
		return
	}
	if utf8.RuneCountInString(content) > 300 {
		content = string([]rune(content)[:300])
	}
	if n, _ := model.CountXjMemories(userId); n >= 80 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "长期记忆最多保存 80 条，请先删掉一些"})
		return
	}
	m := &model.XjUserMemory{UserId: userId, Content: content, CreatedAt: common.GetTimestamp()}
	if err := model.AddXjMemory(m); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存记忆失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"id": m.Id, "content": m.Content, "created_at": m.CreatedAt}})
}

func XjDeleteMemory(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	if err := model.DeleteXjMemory(id, userId); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除记忆失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// ---------- 只读分享链接 ----------

func XjCreateShare(c *gin.Context) {
	userId := c.GetInt("id")
	var req struct {
		Title string          `json:"title"`
		Data  json.RawMessage `json:"data"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式错误"})
		return
	}
	if len(req.Data) == 0 || len(req.Data) > 2<<20 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "对话内容为空或过大"})
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "Astra对话分享"
	}
	if utf8.RuneCountInString(title) > 80 {
		title = string([]rune(title)[:80])
	}
	var slug string
	for i := 0; i < 5; i++ {
		key, err := common.GenerateKey()
		if err != nil || len(key) < 12 {
			continue
		}
		slug = key[:12]
		if existing, _ := model.GetXjShareBySlug(slug); existing == nil {
			break
		}
		slug = ""
	}
	if slug == "" {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "生成分享链接失败，请重试"})
		return
	}
	now := common.GetTimestamp()
	s := &model.XjShare{
		Slug:      slug,
		UserId:    userId,
		Title:     title,
		Data:      string(req.Data),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := model.CreateXjShare(s); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存分享失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"slug": slug, "url": "/share/" + slug, "title": title}})
}

func XjGetShare(c *gin.Context) {
	slug := strings.TrimSpace(c.Param("slug"))
	if slug == "" || len(slug) > 32 {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "分享不存在或已过期"})
		return
	}
	s, err := model.GetXjShareBySlug(slug)
	if err != nil || s == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "分享不存在或已过期"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"slug":       s.Slug,
			"title":      s.Title,
			"data":       json.RawMessage(s.Data),
			"created_at": s.CreatedAt,
		},
	})
}
