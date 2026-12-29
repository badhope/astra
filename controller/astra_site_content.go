package controller

import (
	"net/http"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

var astraSiteContentKeys = []string{
	"Notice",
	"AstraWelcomeTitle",
	"AstraWelcomeDesc",
	"AstraSeoTitle",
	"AstraSeoDesc",
	"AstraAnnouncement",
	"AstraUpdateLog",
	"AstraHelpHtml",
}

// AstraGetSiteContent 返回聊天页/帮助中心可配置的文案，公开只读。
func AstraGetSiteContent(c *gin.Context) {
	options, err := model.AllOption()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取站点文案失败"})
		return
	}
	wanted := make(map[string]bool, len(astraSiteContentKeys))
	for _, k := range astraSiteContentKeys {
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
			"welcomeTitle": data["AstraWelcomeTitle"],
			"welcomeDesc":  data["AstraWelcomeDesc"],
			"seoTitle":     data["AstraSeoTitle"],
			"seoDesc":      data["AstraSeoDesc"],
			"announcement": data["AstraAnnouncement"],
			"updateLog":    data["AstraUpdateLog"],
			"faqHtml":      data["AstraHelpHtml"],
			"version":      common.Version,
		},
	})
}
