package model

import (
	"errors"
	"strings"

	"github.com/badhope/astra/common"
)

// AstraAgentGroupModelStat 描述某个分组下单个模型在网关中的真实可用状态。
// 仅统计 abilities 已启用且所属 channel 也处于启用状态的渠道；abilities 可能因
// 渠道被删除/禁用而残留，因此不能只看 abilities 表本身。
type AstraAgentGroupModelStat struct {
	Model        string `json:"model"`
	ChannelCount int64  `json:"channel_count"`
	MaxPriority  int64  `json:"max_priority"`
	TotalWeight  int64  `json:"total_weight"`
}

// GetGroupModelGatewayStats 返回分组内每个模型当前可用的渠道数量、最高优先级与总权重，
// 供 Agent 路由/失败降级在选模型时感知真实网关能力，避免选中已无健康渠道的残留模型。
func GetGroupModelGatewayStats(group string, models []string) (map[string]AstraAgentGroupModelStat, error) {
	out := make(map[string]AstraAgentGroupModelStat)
	group = strings.TrimSpace(group)
	if DB == nil {
		return out, errors.New("database is not initialized")
	}
	if group == "" {
		return out, errors.New("group is empty")
	}
	var rows []AstraAgentGroupModelStat
	q := DB.Table("abilities").
		Select("abilities.model AS model, COUNT(DISTINCT abilities.channel_id) AS channel_count, COALESCE(MAX(abilities.priority), 0) AS max_priority, COALESCE(SUM(abilities.weight), 0) AS total_weight").
		Joins("JOIN channels ON channels.id = abilities.channel_id").
		Where("abilities."+commonGroupCol+" = ? AND abilities.enabled = ? AND channels.status = ?", group, true, common.ChannelStatusEnabled)
	if len(models) > 0 {
		cleaned := make([]string, 0, len(models))
		seen := make(map[string]bool, len(models))
		for _, m := range models {
			m = strings.TrimSpace(m)
			if m == "" || seen[m] {
				continue
			}
			seen[m] = true
			cleaned = append(cleaned, m)
		}
		if len(cleaned) == 0 {
			return out, nil
		}
		q = q.Where("abilities.model IN ?", cleaned)
	}
	if err := q.Group("abilities.model").Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		if strings.TrimSpace(row.Model) == "" {
			continue
		}
		out[row.Model] = row
	}
	return out, nil
}
