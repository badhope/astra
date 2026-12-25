package controller

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"

	"github.com/gin-gonic/gin"
)

// model-probe: 用户点“检测”时，真实打一次上游，判断这条模型线路现在能不能用。
// 走渠道级测试（testChannel），不经过用户分组路由，所以不会出现
// “分组里没配这个模型” 这种与线路无关的假失败。

var (
	probeMu        sync.Mutex
	probeLastByIP  = map[string]time.Time{}
	probeSemaphore = make(chan struct{}, 2)
)

const probePerIPInterval = 3 * time.Second
const probeMaxChannels = 3

type probeRow struct {
	ChannelId int `gorm:"column:channel_id"`
}

func ModelProbe(c *gin.Context) {
	name := strings.TrimSpace(c.Query("model"))
	if name == "" || len(name) > 200 {
		c.JSON(http.StatusOK, gin.H{"ok": false, "ms": 0, "error": "缺少模型名"})
		return
	}

	ip := c.ClientIP()
	probeMu.Lock()
	if last, ok := probeLastByIP[ip]; ok && time.Since(last) < probePerIPInterval {
		probeMu.Unlock()
		c.JSON(http.StatusOK, gin.H{"ok": false, "ms": 0, "error": "检测太频繁了，3 秒后再点一次"})
		return
	}
	probeLastByIP[ip] = time.Now()
	if len(probeLastByIP) > 5000 {
		probeLastByIP = map[string]time.Time{ip: time.Now()}
	}
	probeMu.Unlock()

	var rows []probeRow
	err := model.DB.Table("abilities").
		Select("DISTINCT abilities.channel_id AS channel_id").
		Joins("JOIN channels ON channels.id = abilities.channel_id").
		Where("abilities.model = ? AND abilities.enabled = ? AND channels.status = ?", name, true, 1).
		Limit(probeMaxChannels).
		Scan(&rows).Error
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"ok": false, "ms": 0, "error": "查询线路失败"})
		return
	}
	if len(rows) == 0 {
		c.JSON(http.StatusOK, gin.H{"ok": false, "ms": 0, "error": "这个模型目前没有启用中的线路"})
		return
	}

	testUserID, err := resolveChannelTestUserID(nil)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"ok": false, "ms": 0, "error": "检测环境未就绪"})
		return
	}

	ctx := context.Background()
	if c.Request != nil {
		ctx = c.Request.Context()
	}

	probeSemaphore <- struct{}{}
	defer func() { <-probeSemaphore }()

	start := time.Now()
	lastErr := "上游无响应"
	for _, row := range rows {
		channel, err := model.CacheGetChannel(row.ChannelId)
		if err != nil {
			channel, err = model.GetChannelById(row.ChannelId, true)
			if err != nil {
				continue
			}
		}
		if channel == nil {
			continue
		}
		tik := time.Now()
		result := testChannel(ctx, channel, testUserID, name, "", false)
		ms := time.Since(tik).Milliseconds()
		if result.localErr == nil && result.newAPIError == nil {
			c.JSON(http.StatusOK, gin.H{
				"ok":          true,
				"ms":          time.Since(start).Milliseconds(),
				"channel":     channel.Id,
				"upstream_ms": ms,
			})
			return
		}
		if result.newAPIError != nil {
			lastErr = truncateProbeError(result.newAPIError.Error())
		} else if result.localErr != nil {
			lastErr = truncateProbeError(result.localErr.Error())
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"ok":    false,
		"ms":    time.Since(start).Milliseconds(),
		"error": lastErr,
	})
}

func truncateProbeError(msg string) string {
	msg = strings.TrimSpace(msg)
	msg = strings.ReplaceAll(msg, "\n", " ")
	if len([]rune(msg)) > 160 {
		r := []rune(msg)
		return string(r[:160]) + "…"
	}
	return msg
}

var _ = common.ApiError
