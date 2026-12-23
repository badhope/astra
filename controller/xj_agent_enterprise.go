package controller

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func xjAgentCSVSafe(s string) string {
	// 防止 CSV 公式注入：以 = + - @ 开头的单元格加前缀单引号。
	s = strings.TrimSpace(s)
	if s != "" && strings.ContainsAny(s[:1], "=+-@") {
		return "'" + s
	}
	return s
}

// XjAgentTeamAuditExport 导出团队审计日志 CSV（团队所有者/管理员）。
func XjAgentTeamAuditExport(c *gin.Context) {
	teamId, _ := strconv.Atoi(c.Param("id"))
	if _, role, ok := xjAgentTeamAccess(c, teamId); !ok {
		return
	} else if model.XjAgentTeamRoleRank(role) < 3 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "仅团队所有者或管理员可以导出审计日志"})
		return
	}
	action := strings.TrimSpace(c.Query("action"))
	resourceType := strings.TrimSpace(c.Query("resource_type"))
	var startTs, endTs int64
	if v := strings.TrimSpace(c.Query("start")); v != "" {
		startTs, _ = strconv.ParseInt(v, 10, 64)
	}
	if v := strings.TrimSpace(c.Query("end")); v != "" {
		endTs, _ = strconv.ParseInt(v, 10, 64)
	}
	rows, err := model.ListXjAgentTeamAuditsForExport(teamId, action, resourceType, startTs, endTs, 5000)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "导出审计日志失败"})
		return
	}
	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF") // UTF-8 BOM，方便 Excel 直接打开中文
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"id", "created_at", "time", "user_id", "username", "action", "resource_type", "resource_id", "detail", "ip"})
	for _, a := range rows {
		_ = w.Write([]string{
			strconv.Itoa(a.Id), strconv.FormatInt(a.CreatedAt, 10),
			time.Unix(a.CreatedAt, 0).Format(time.RFC3339),
			strconv.Itoa(a.UserId), xjAgentCSVSafe(a.Username), xjAgentCSVSafe(a.Action),
			xjAgentCSVSafe(a.ResourceType), strconv.Itoa(a.ResourceId), xjAgentCSVSafe(a.Detail), xjAgentCSVSafe(a.Ip),
		})
	}
	w.Flush()
	filename := fmt.Sprintf("astra-team-%d-audit-%s.csv", teamId, time.Now().Format("20060102-150405"))
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
}

// XjAgentTeamCostCenter 团队成本中心：按日、成员、项目聚合任务数与金额，并列出高成本任务。
// 普通成员可见汇总，成员/项目明细只对所有者和管理员展示，避免跨成员成本泄露。
func XjAgentTeamCostCenter(c *gin.Context) {
	teamId, _ := strconv.Atoi(c.Param("id"))
	team, role, ok := xjAgentTeamAccess(c, teamId)
	if !ok {
		return
	}
	days := 30
	if v, err := strconv.Atoi(c.Query("days")); err == nil && v > 0 && v <= 90 {
		days = v
	}
	now := time.Now()
	endTs := now.Unix() + 1
	startTs := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -(days - 1)).Unix()
	tasks, err := model.ListXjAgentTeamTasksForCost(teamId, startTs, endTs, 5000)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取团队成本数据失败"})
		return
	}
	type agg struct {
		tasks int64
		quota int64
	}
	dayAgg := map[string]*agg{}
	for i := 0; i < days; i++ {
		d := time.Unix(startTs, 0).AddDate(0, 0, i).Format("2006-01-02")
		dayAgg[d] = &agg{}
	}
	memberAgg := map[int]*agg{}
	projectAgg := map[int]*agg{}
	totalTasks, totalQuota := int64(0), int64(0)
	modelAgg := map[string]*agg{}
	type costTask struct {
		Id        int     `json:"id"`
		Title     string  `json:"title"`
		UserId    int     `json:"user_id"`
		ProjectId int     `json:"project_id"`
		Model     string  `json:"model"`
		Cost      float64 `json:"cost"`
		CostQuota int64   `json:"cost_quota"`
		StepCount int     `json:"step_count"`
		CreatedAt int64   `json:"created_at"`
		Status    string  `json:"status"`
	}
	top := make([]costTask, 0, len(tasks))
	isManager := model.XjAgentTeamRoleRank(role) >= 3
	for _, t := range tasks {
		if t == nil {
			continue
		}
		totalTasks++
		totalQuota += t.CostQuota
		d := time.Unix(t.CreatedAt, 0).Format("2006-01-02")
		if a := dayAgg[d]; a != nil {
			a.tasks++
			a.quota += t.CostQuota
		}
		if memberAgg[t.UserId] == nil {
			memberAgg[t.UserId] = &agg{}
		}
		memberAgg[t.UserId].tasks++
		memberAgg[t.UserId].quota += t.CostQuota
		if projectAgg[t.ProjectId] == nil {
			projectAgg[t.ProjectId] = &agg{}
		}
		projectAgg[t.ProjectId].tasks++
		projectAgg[t.ProjectId].quota += t.CostQuota
		if modelAgg[t.Model] == nil {
			modelAgg[t.Model] = &agg{}
		}
		modelAgg[t.Model].tasks++
		modelAgg[t.Model].quota += t.CostQuota
		top = append(top, costTask{
			Id: t.Id, Title: t.Title, UserId: t.UserId, ProjectId: t.ProjectId, Model: t.Model,
			Cost: math.Round(float64(t.CostQuota)/xjAgentQuotaPerCNY*100) / 100, CostQuota: t.CostQuota,
			StepCount: t.StepCount, CreatedAt: t.CreatedAt, Status: t.Status,
		})
	}
	// 按成本排序取前 10。
	sort.Slice(top, func(i, j int) bool { return top[i].CostQuota > top[j].CostQuota })
	if len(top) > 10 {
		top = top[:10]
	}
	dayItems := make([]gin.H, 0, days)
	peakDay, peakCost := "", int64(0)
	for i := 0; i < days; i++ {
		d := time.Unix(startTs, 0).AddDate(0, 0, i).Format("2006-01-02")
		a := dayAgg[d]
		if a.quota > peakCost {
			peakCost, peakDay = a.quota, d
		}
		dayItems = append(dayItems, gin.H{"date": d, "task_count": a.tasks, "cost": math.Round(float64(a.quota)/xjAgentQuotaPerCNY*100) / 100, "cost_quota": a.quota})
	}
	modelItems := make([]gin.H, 0, len(modelAgg))
	for name, a := range modelAgg {
		modelItems = append(modelItems, gin.H{"model": name, "task_count": a.tasks, "cost": math.Round(float64(a.quota)/xjAgentQuotaPerCNY*100) / 100, "cost_quota": a.quota})
	}
	sort.Slice(modelItems, func(i, j int) bool { return modelItems[i]["cost_quota"].(int64) > modelItems[j]["cost_quota"].(int64) })
	data := gin.H{
		"team_id": teamId, "team_name": team.Name, "role": role, "days": days,
		"start": startTs, "end": endTs, "task_count": totalTasks,
		"total_cost": math.Round(float64(totalQuota)/xjAgentQuotaPerCNY*100) / 100, "total_cost_quota": totalQuota,
		"avg_cost": func() float64 {
			if totalTasks == 0 {
				return 0
			}
			return math.Round(float64(totalQuota)/xjAgentQuotaPerCNY/float64(totalTasks)*100) / 100
		}(),
		"peak_day": peakDay, "peak_day_cost": math.Round(float64(peakCost)/xjAgentQuotaPerCNY*100) / 100,
		"monthly_quota": math.Round(float64(team.MonthlyQuotaQuota)/xjAgentQuotaPerCNY*100) / 100,
		"by_day":        dayItems, "by_model": modelItems,
	}
	if isManager {
		memberItems := make([]gin.H, 0, len(memberAgg))
		for uid, a := range memberAgg {
			name, display := xjAgentUserDisplayName(uid)
			memberItems = append(memberItems, gin.H{"user_id": uid, "username": name, "display_name": display, "task_count": a.tasks, "cost": math.Round(float64(a.quota)/xjAgentQuotaPerCNY*100) / 100, "cost_quota": a.quota})
		}
		projectItems := make([]gin.H, 0, len(projectAgg))
		for pid, a := range projectAgg {
			p, _ := model.GetXjAgentProjectById(pid)
			pname := ""
			if p != nil {
				pname = p.Name
			}
			projectItems = append(projectItems, gin.H{"project_id": pid, "project_name": pname, "task_count": a.tasks, "cost": math.Round(float64(a.quota)/xjAgentQuotaPerCNY*100) / 100, "cost_quota": a.quota})
		}
		data["by_member"] = memberItems
		data["by_project"] = projectItems
		data["top_tasks"] = top
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// XjAgentTeamCostExport 导出团队成本明细 CSV（所有者/管理员）。
func XjAgentTeamCostExport(c *gin.Context) {
	teamId, _ := strconv.Atoi(c.Param("id"))
	if _, role, ok := xjAgentTeamAccess(c, teamId); !ok {
		return
	} else if model.XjAgentTeamRoleRank(role) < 3 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "仅团队所有者或管理员可以导出成本明细"})
		return
	}
	days := 30
	if v, err := strconv.Atoi(c.Query("days")); err == nil && v > 0 && v <= 90 {
		days = v
	}
	now := time.Now()
	startTs := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -(days - 1)).Unix()
	tasks, err := model.ListXjAgentTeamTasksForCost(teamId, startTs, now.Unix()+1, 5000)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取团队成本数据失败"})
		return
	}
	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"task_id", "created_at", "time", "title", "model", "status", "step_count", "cost_cny", "cost_quota", "user_id", "project_id"})
	for _, t := range tasks {
		if t == nil {
			continue
		}
		_ = w.Write([]string{
			strconv.Itoa(t.Id), strconv.FormatInt(t.CreatedAt, 10), time.Unix(t.CreatedAt, 0).Format(time.RFC3339),
			xjAgentCSVSafe(t.Title), xjAgentCSVSafe(t.Model), xjAgentCSVSafe(t.Status),
			strconv.Itoa(t.StepCount), strconv.FormatFloat(float64(t.CostQuota)/xjAgentQuotaPerCNY, 'f', 4, 64),
			strconv.FormatInt(t.CostQuota, 10), strconv.Itoa(t.UserId), strconv.Itoa(t.ProjectId),
		})
	}
	w.Flush()
	filename := fmt.Sprintf("astra-team-%d-cost-%s.csv", teamId, time.Now().Format("20060102-150405"))
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
}
