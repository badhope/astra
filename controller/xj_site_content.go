package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

var xjSiteContentKeys = []string{
	"Notice",
	"XjWelcomeTitle",
	"XjWelcomeDesc",
	"XjSeoTitle",
	"XjSeoDesc",
	"XjAnnouncement",
	"XjUpdateLog",
	"XjHelpHtml",
}

// XjGetSiteContent 返回聊天页/帮助中心可配置的文案，公开只读。
func XjGetSiteContent(c *gin.Context) {
	options, err := model.AllOption()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取站点文案失败"})
		return
	}
	wanted := make(map[string]bool, len(xjSiteContentKeys))
	for _, k := range xjSiteContentKeys {
		wanted[k] = true
	}
	data := map[string]string{}
	for _, opt := range options {
		if opt != nil && wanted[opt.Key] {
			data[opt.Key] = opt.Value
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"notice":       data["Notice"],
			"welcomeTitle": data["XjWelcomeTitle"],
			"welcomeDesc":  data["XjWelcomeDesc"],
			"seoTitle":     data["XjSeoTitle"],
			"seoDesc":      data["XjSeoDesc"],
			"announcement": data["XjAnnouncement"],
			"updateLog":    data["XjUpdateLog"],
			"faqHtml":      data["XjHelpHtml"],
			"version":      common.Version,
		},
	})
}
