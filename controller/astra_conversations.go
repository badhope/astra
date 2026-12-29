package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

const (
	astraMaxConversationBodyBytes = 40 << 20
	astraMaxImportBodyBytes       = 45 << 20
	astraMaxConversationsPerUser  = 2000
	astraMaxImportCount           = 100
)

type astraConversationInput struct {
	Id        string            `json:"id"`
	Title     string            `json:"title"`
	CreatedAt int64             `json:"createdAt"`
	UpdatedAt int64             `json:"updatedAt"`
	Turns     []json.RawMessage `json:"turns"`
}

func parseAstraConversation(raw []byte, expectedId string) (*astraConversationInput, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, errors.New("对话内容不能为空")
	}
	if len(raw) > astraMaxConversationBodyBytes {
		return nil, errors.New("对话内容过大")
	}
	if !json.Valid(raw) {
		return nil, errors.New("对话格式错误")
	}
	var in astraConversationInput
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, errors.New("对话格式错误")
	}
	in.Id = strings.TrimSpace(in.Id)
	if in.Id == "" || len(in.Id) > 64 {
		return nil, errors.New("对话 ID 不合法")
	}
	if expectedId != "" && in.Id != expectedId {
		return nil, errors.New("对话 ID 不匹配")
	}
	if in.Turns == nil {
		return nil, errors.New("缺少对话内容")
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		in.Title = "新对话"
	}
	if utf8.RuneCountInString(in.Title) > 120 {
		in.Title = string([]rune(in.Title)[:120])
	}
	now := time.Now().UnixMilli()
	if in.UpdatedAt <= 0 {
		in.UpdatedAt = now
	}
	if in.CreatedAt <= 0 {
		in.CreatedAt = in.UpdatedAt
	}
	return &in, nil
}

func saveAstraConversation(userId int, raw []byte, expectedId string) (string, error) {
	in, err := parseAstraConversation(raw, expectedId)
	if err != nil {
		return "", err
	}
	if existing, err := model.GetAstraConversation(userId, in.Id); err != nil {
		return "", err
	} else if existing == nil {
		if n, err := model.CountAstraConversations(userId); err == nil && n >= astraMaxConversationsPerUser {
			return "", errors.New("云端对话数量已达上限，请先删除一些旧对话")
		}
	}
	rec := &model.AstraConversation{
		UserId:    userId,
		ConvId:    in.Id,
		Title:     in.Title,
		CreatedMs: in.CreatedAt,
		UpdatedMs: in.UpdatedAt,
		Data:      string(bytes.TrimSpace(raw)),
	}
	if err := model.UpsertAstraConversation(rec); err != nil {
		return "", err
	}
	return in.Id, nil
}

func AstraListConversations(c *gin.Context) {
	userId := c.GetInt("id")
	list, err := model.ListAstraConversations(userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取云端对话失败"})
		return
	}
	items := make([]json.RawMessage, 0, len(list))
	for _, rec := range list {
		data := []byte(rec.Data)
		if json.Valid(data) {
			items = append(items, json.RawMessage(data))
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"conversations": items}})
}

func AstraSaveConversation(c *gin.Context) {
	userId := c.GetInt("id")
	convId := strings.TrimSpace(c.Param("id"))
	if convId == "" || len(convId) > 64 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "对话 ID 不合法"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, astraMaxConversationBodyBytes+1)
	raw, err := readAllLimited(c, astraMaxConversationBodyBytes)
	if err != nil {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "message": "对话内容过大"})
		return
	}
	if _, err := saveAstraConversation(userId, raw, convId); err != nil {
		if strings.Contains(err.Error(), "上限") {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		msg := "保存云端对话失败"
		if strings.Contains(err.Error(), "不合法") || strings.Contains(err.Error(), "格式") || strings.Contains(err.Error(), "不能为空") || strings.Contains(err.Error(), "过大") || strings.Contains(err.Error(), "缺少") || strings.Contains(err.Error(), "不匹配") {
			msg = err.Error()
		}
		code := http.StatusInternalServerError
		if msg == err.Error() {
			code = http.StatusBadRequest
		}
		c.JSON(code, gin.H{"success": false, "message": msg})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func AstraDeleteConversation(c *gin.Context) {
	userId := c.GetInt("id")
	convId := strings.TrimSpace(c.Param("id"))
	if convId == "" || len(convId) > 64 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "对话 ID 不合法"})
		return
	}
	if err := model.DeleteAstraConversation(userId, convId); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除云端对话失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func AstraImportConversations(c *gin.Context) {
	userId := c.GetInt("id")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, astraMaxImportBodyBytes+1)
	raw, err := readAllLimited(c, astraMaxImportBodyBytes)
	if err != nil {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "message": "导入内容过大"})
		return
	}
	var req struct {
		Conversations []json.RawMessage `json:"conversations"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式错误"})
		return
	}
	if len(req.Conversations) == 0 {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"count": 0}})
		return
	}
	if len(req.Conversations) > astraMaxImportCount {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "单次最多导入 100 条对话"})
		return
	}
	saved := 0
	for _, item := range req.Conversations {
		if _, err := saveAstraConversation(userId, item, ""); err != nil {
			msg := "导入云端对话失败"
			if strings.Contains(err.Error(), "上限") || strings.Contains(err.Error(), "不合法") || strings.Contains(err.Error(), "格式") || strings.Contains(err.Error(), "不能为空") || strings.Contains(err.Error(), "过大") || strings.Contains(err.Error(), "缺少") || strings.Contains(err.Error(), "不匹配") {
				msg = err.Error()
			}
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": msg})
			return
		}
		saved++
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"count": saved}})
}

func readAllLimited(c *gin.Context, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, errors.New("内容过大")
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, errors.New("内容过大")
	}
	return raw, nil
}
