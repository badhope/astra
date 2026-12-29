package model

import "strings"

// ListAstraAgentTeamAuditsForExport 按时间范围导出团队审计日志（最多 5000 条，按 id 倒序）。
func ListAstraAgentTeamAuditsForExport(teamId int, action, resourceType string, startTs, endTs int64, limit int) ([]*AstraAgentTeamAudit, error) {
	if DB == nil || teamId <= 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 5000 {
		limit = 5000
	}
	var list []*AstraAgentTeamAudit
	q := DB.Where("team_id = ?", teamId)
	if strings.TrimSpace(action) != "" {
		q = q.Where("action = ?", strings.TrimSpace(action))
	}
	if strings.TrimSpace(resourceType) != "" {
		q = q.Where("resource_type = ?", strings.TrimSpace(resourceType))
	}
	if startTs > 0 {
		q = q.Where("created_at >= ?", startTs)
	}
	if endTs > 0 {
		q = q.Where("created_at < ?", endTs)
	}
	err := q.Order("id DESC").Limit(limit).Find(&list).Error
	return list, err
}

// ListAstraAgentTeamTasksForCost 读取团队在时间范围内已结束任务，用于成本中心聚合。
func ListAstraAgentTeamTasksForCost(teamId int, startTs, endTs int64, limit int) ([]*AstraAgentTask, error) {
	if DB == nil || teamId <= 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 5000 {
		limit = 5000
	}
	var list []*AstraAgentTask
	err := DB.Raw(`SELECT t.* FROM astra_agent_tasks t JOIN astra_agent_projects p ON p.id = t.project_id
		WHERE p.team_id = ? AND t.created_at >= ? AND t.created_at < ?
		ORDER BY t.created_at DESC LIMIT ?`, teamId, startTs, endTs, limit).Scan(&list).Error
	return list, err
}
