package controller

import (
	"bufio"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

type xjAgentHostCapacity struct {
	CPUCount       int     `json:"cpu_count"`
	MemoryTotalMB  float64 `json:"memory_total_mb"`
	MemoryAvailMB  float64 `json:"memory_available_mb"`
	DiskTotalGB    float64 `json:"disk_total_gb"`
	DiskFreeGB     float64 `json:"disk_free_gb"`
	MemoryUsagePct float64 `json:"memory_usage_percent"`
	DiskUsagePct   float64 `json:"disk_usage_percent"`
	GoRoutines     int     `json:"goroutines"`
}

func xjAgentHostCapacitySnapshot() xjAgentHostCapacity {
	c := xjAgentHostCapacity{CPUCount: runtime.NumCPU(), GoRoutines: runtime.NumGoroutine()}
	if f, err := os.Open("/proc/meminfo"); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := sc.Text()
			var dst *float64
			if strings.HasPrefix(line, "MemTotal:") {
				dst = &c.MemoryTotalMB
			} else if strings.HasPrefix(line, "MemAvailable:") {
				dst = &c.MemoryAvailMB
			} else {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, err := strconv.ParseFloat(fields[1], 64); err == nil && kb > 0 {
					*dst = kb / 1024
				}
			}
		}
	}
	if c.MemoryTotalMB > 0 {
		c.MemoryUsagePct = (c.MemoryTotalMB - c.MemoryAvailMB) / c.MemoryTotalMB * 100
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err == nil {
		total := float64(st.Blocks) * float64(st.Bsize)
		free := float64(st.Bavail) * float64(st.Bsize)
		c.DiskTotalGB = total / 1024 / 1024 / 1024
		c.DiskFreeGB = free / 1024 / 1024 / 1024
		if total > 0 {
			c.DiskUsagePct = (total - free) / total * 100
		}
	}
	return c
}

func xjAgentPolicyEffectiveView() gin.H {
	policy := model.GetXjAgentResourcePolicy()
	active := model.XjAgentEffectiveMaxActivePerUser(policy)
	freeRunning := model.XjAgentEffectiveFreeUserConcurrency(policy)
	paidRunning := model.XjAgentEffectivePaidUserConcurrency(policy)
	if freeRunning > active {
		freeRunning = active
	}
	if paidRunning > active {
		paidRunning = active
	}
	return gin.H{
		"total_concurrency":     xjAgentTotalConcurrencyLimit(),
		"paid_concurrency":      xjAgentPaidConcurrencyLimit(),
		"free_concurrency":      xjAgentFreeConcurrencyLimit(),
		"max_active_per_user":   active,
		"free_user_concurrency": freeRunning,
		"paid_user_concurrency": paidRunning,
		"free_daily_tasks":      model.XjAgentEffectiveFreeDailyTasks(policy),
		"paid_daily_tasks":      model.XjAgentEffectivePaidDailyTasks(policy),
		"byok_daily_tasks":      model.XjAgentEffectiveByokDailyTasks(policy),
		"max_projects_per_user": model.XjAgentEffectiveMaxProjectsPerUser(policy),
	}
}

// XjAgentAdminGetResources 返回宿主机容量、当前生效资源策略与全站队列占用。
func XjAgentAdminGetResources(c *gin.Context) {
	policy := model.GetXjAgentResourcePolicy()
	stats, _ := model.GetXjAgentQueueStats(0)
	usage := gin.H{}
	if stats != nil {
		usage = gin.H{
			"active_total": stats.ActiveTotal, "queued": stats.Queued, "running": stats.Running,
			"waiting_approval": stats.WaitingApproval, "active_users": stats.ActiveUsers,
			"active_projects": stats.ActiveProjects, "running_workers": stats.RunningWorkers,
			"workers_online": stats.WorkersOnline, "workers_stale": stats.WorkersStale,
			"oldest_queued_seconds": stats.OldestQueuedSecs, "server_time": stats.ServerTime,
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"host":      xjAgentHostCapacitySnapshot(),
		"policy":    policy,
		"effective": xjAgentPolicyEffectiveView(),
		"usage":     usage,
		"notes": gin.H{
			"inherit":   "0 表示继承环境变量/内置默认值",
			"unlimited": "-1 表示每日额度不限制（仅每日任务字段）",
		},
	}})
}

func xjAgentValidateResourcePolicy(policy *model.XjAgentResourcePolicy) string {
	if policy.TotalConcurrency < 0 || policy.TotalConcurrency > 16 {
		return "全站总并发需在 0-16 之间（0 表示使用默认）"
	}
	if policy.PaidConcurrency < 0 || policy.PaidConcurrency > 16 {
		return "付费并发需在 0-16 之间"
	}
	if policy.FreeConcurrency < 0 || policy.FreeConcurrency > 16 {
		return "免费并发需在 0-16 之间"
	}
	if policy.MaxActivePerUser < 0 || policy.MaxActivePerUser > 50 {
		return "每用户活跃任务上限需在 0-50 之间"
	}
	if policy.FreeUserConcurrency < 0 || policy.FreeUserConcurrency > 50 {
		return "每用户免费并发需在 0-50 之间"
	}
	if policy.PaidUserConcurrency < 0 || policy.PaidUserConcurrency > 50 {
		return "每用户付费并发需在 0-50 之间"
	}
	for name, v := range map[string]int{
		"免费每日任务":    policy.FreeDailyTasks,
		"付费每日任务":    policy.PaidDailyTasks,
		"BYOK 每日任务": policy.ByokDailyTasks,
	} {
		if v < -1 || v > 10000 {
			return name + "额度需在 -1 到 10000 之间（-1 表示不限制，0 表示默认）"
		}
	}
	if policy.MaxProjectsPerUser < 0 || policy.MaxProjectsPerUser > 1000 {
		return "每用户项目上限需在 0-1000 之间"
	}
	total := policy.TotalConcurrency
	if total == 0 {
		// 预测保存后的全站并发默认值，避免仅重置总并发时与已填的付费/免费槽位冲突。
		total = xjAgentEnvIntInRange("XJ_AGENT_TOTAL_CONCURRENCY", xjAgentDefaultTotalConcurrency(), 1, 16)
	}
	if policy.PaidConcurrency > 0 && policy.PaidConcurrency > total {
		return fmt.Sprintf("付费并发（%d）不能高于全站总并发（%d）", policy.PaidConcurrency, total)
	}
	if policy.FreeConcurrency > 0 && policy.FreeConcurrency > total {
		return fmt.Sprintf("免费并发（%d）不能高于全站总并发（%d）", policy.FreeConcurrency, total)
	}
	active := policy.MaxActivePerUser
	if active == 0 {
		active = model.XjAgentEffectiveMaxActivePerUser(*policy)
	}
	if policy.FreeUserConcurrency > 0 && policy.FreeUserConcurrency > active {
		return fmt.Sprintf("每用户免费并发（%d）不能高于活跃任务上限（%d）", policy.FreeUserConcurrency, active)
	}
	if policy.PaidUserConcurrency > 0 && policy.PaidUserConcurrency > active {
		return fmt.Sprintf("每用户付费并发（%d）不能高于活跃任务上限（%d）", policy.PaidUserConcurrency, active)
	}
	return ""
}

// XjAgentAdminSaveResources 保存全局资源策略；保存后新任务/队列调度立即生效，无需重启。
func XjAgentAdminSaveResources(c *gin.Context) {
	var policy model.XjAgentResourcePolicy
	if err := c.ShouldBindJSON(&policy); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "参数格式不正确"})
		return
	}
	if msg := xjAgentValidateResourcePolicy(&policy); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": msg})
		return
	}
	policy.Normalize()
	if err := model.SaveXjAgentResourcePolicy(policy); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存资源策略失败：" + err.Error()})
		return
	}
	recordManageAudit(c, "xj_agent.resources.update", map[string]any{
		"total_concurrency": policy.TotalConcurrency, "paid_concurrency": policy.PaidConcurrency,
		"free_concurrency": policy.FreeConcurrency, "max_active_per_user": policy.MaxActivePerUser,
		"free_user_concurrency": policy.FreeUserConcurrency, "paid_user_concurrency": policy.PaidUserConcurrency,
		"free_daily_tasks": policy.FreeDailyTasks, "paid_daily_tasks": policy.PaidDailyTasks,
		"byok_daily_tasks": policy.ByokDailyTasks, "max_projects_per_user": policy.MaxProjectsPerUser,
	})
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "资源策略已保存", "data": gin.H{
		"policy": policy, "effective": xjAgentPolicyEffectiveView(),
	}})
}

type xjAgentUserResourceItem struct {
	Id             int                              `json:"id"`
	Username       string                           `json:"username"`
	DisplayName    string                           `json:"display_name"`
	Email          string                           `json:"email"`
	Role           int                              `json:"role"`
	Status         int                              `json:"status"`
	Group          string                           `json:"group"`
	Quota          int                              `json:"quota"`
	UsedQuota      int                              `json:"used_quota"`
	RequestCount   int                              `json:"request_count"`
	Plan           string                           `json:"plan"`
	Effective      model.XjAgentUserEffectiveLimits `json:"effective"`
	Overrides      *model.XjAgentUserLimit          `json:"overrides"`
	ActiveTasks    int64                            `json:"active_tasks"`
	RunningTasks   int64                            `json:"running_tasks"`
	QueuedTasks    int64                            `json:"queued_tasks"`
	WaitingTasks   int64                            `json:"waiting_approval"`
	TodayTasks     int64                            `json:"today_tasks"`
	TodayFollowups int64                            `json:"today_followups"`
	TodayCostQuota int64                            `json:"today_cost_quota"`
	ProjectCount   int64                            `json:"projects"`
	LastTaskAt     int64                            `json:"last_task_at"`
}

func xjAgentDayStartUnix(now int64) int64 {
	loc := time.FixedZone("CST", 8*3600)
	t := time.Unix(now, 0).In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc).Unix()
}

func xjAgentUserUsageSnapshot(userId int) (active, running, queued, waiting, todayTasks, todayFollowups, todayCost, lastTaskAt int64, projects int64) {
	if model.DB == nil || userId <= 0 {
		return
	}
	dayStart := xjAgentDayStartUnix(time.Now().Unix())
	_ = model.DB.Raw(`SELECT
		COALESCE(SUM(CASE WHEN status IN ('queued','running','waiting_approval') THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN status = 'running' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN status = 'queued' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN status = 'waiting_approval' THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN created_at >= ? THEN 1 ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN created_at >= ? THEN cost_quota ELSE 0 END),0),
		COALESCE(MAX(updated_at),0)
		FROM xj_agent_tasks WHERE user_id = ?`, dayStart, dayStart, userId).
		Row().Scan(&active, &running, &queued, &waiting, &todayTasks, &todayCost, &lastTaskAt)
	_ = model.DB.Raw(`SELECT COUNT(*) FROM xj_agent_trace_events e
		JOIN xj_agent_tasks t ON t.id = e.task_id
		WHERE t.user_id = ? AND e.kind = ? AND e.created_at >= ?`, userId, "task_followup", dayStart).
		Row().Scan(&todayFollowups)
	if model.DB.Migrator().HasTable(&model.XjAgentProject{}) {
		_ = model.DB.Model(&model.XjAgentProject{}).Where("user_id = ?", userId).Count(&projects).Error
	}
	return
}

// XjAgentAdminListUserResources 管理台用户资源页：用户基础信息 + 实际 Agent 用量 + 覆盖配额。
func XjAgentAdminListUserResources(c *gin.Context) {
	keyword := c.Query("keyword")
	group := c.Query("group")
	var role *int
	if roleStr := c.Query("role"); roleStr != "" {
		if parsed, err := strconv.Atoi(roleStr); err == nil {
			role = &parsed
		}
	}
	var status *int
	if statusStr := c.Query("status"); statusStr != "" {
		if parsed, err := strconv.Atoi(statusStr); err == nil {
			status = &parsed
		}
	}
	pageInfo := common.GetPageQuery(c)
	sortOptions := model.NewUserSortOptions(c.Query("sort_by"), c.Query("sort_order"))
	users, total, err := model.SearchUsers(keyword, group, role, status, pageInfo.GetStartIdx(), pageInfo.GetPageSize(), sortOptions)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	items := make([]xjAgentUserResourceItem, 0, len(users))
	for _, u := range users {
		if u == nil {
			continue
		}
		eff := model.GetXjAgentUserEffectiveLimits(u.Id)
		ov := model.GetXjAgentUserLimit(u.Id)
		active, running, queued, waiting, todayTasks, followups, todayCost, lastAt, projects := xjAgentUserUsageSnapshot(u.Id)
		items = append(items, xjAgentUserResourceItem{
			Id: u.Id, Username: u.Username, DisplayName: u.DisplayName, Email: u.Email,
			Role: u.Role, Status: u.Status, Group: u.Group, Quota: u.Quota, UsedQuota: u.UsedQuota,
			RequestCount: u.RequestCount, Plan: eff.Plan, Effective: eff, Overrides: ov,
			ActiveTasks: active, RunningTasks: running, QueuedTasks: queued, WaitingTasks: waiting,
			TodayTasks: todayTasks, TodayFollowups: followups, TodayCostQuota: todayCost,
			ProjectCount: projects, LastTaskAt: lastAt,
		})
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(items)
	common.ApiSuccess(c, pageInfo)
}

type xjAgentUserLimitsRequest struct {
	Plan           string `json:"plan"`
	MaxActiveTasks int    `json:"max_active_tasks"`
	FreeRunning    int    `json:"free_running"`
	PaidRunning    int    `json:"paid_running"`
	FreeDailyTasks int    `json:"free_daily_tasks"`
	PaidDailyTasks int    `json:"paid_daily_tasks"`
	ByokDailyTasks int    `json:"byok_daily_tasks"`
	MaxProjects    int    `json:"max_projects"`
	Note           string `json:"note"`
}

func xjAgentValidateUserLimits(req *xjAgentUserLimitsRequest) string {
	if len(strings.TrimSpace(req.Plan)) > 32 {
		return "资源档位名称不能超过 32 个字符"
	}
	if utf8.RuneCountInString(req.Note) > 500 {
		return "备注不能超过 500 字"
	}
	if req.MaxActiveTasks < 0 || req.MaxActiveTasks > 50 {
		return "活跃任务上限需在 0-50 之间（0 表示继承全局默认）"
	}
	if req.FreeRunning < 0 || req.FreeRunning > 50 || req.PaidRunning < 0 || req.PaidRunning > 50 {
		return "并发槽位需在 0-50 之间（0 表示继承全局默认）"
	}
	for name, v := range map[string]int{
		"免费每日额度":    req.FreeDailyTasks,
		"付费每日额度":    req.PaidDailyTasks,
		"BYOK 每日额度": req.ByokDailyTasks,
	} {
		if v < -1 || v > 10000 {
			return name + "需在 -1 到 10000 之间（-1 表示不限制，0 表示继承全局默认）"
		}
	}
	if req.MaxProjects < 0 || req.MaxProjects > 1000 {
		return "个人项目上限需在 0-1000 之间"
	}
	if req.MaxActiveTasks > 0 {
		if req.FreeRunning > req.MaxActiveTasks {
			return "免费并发不能高于该用户的活跃任务上限"
		}
		if req.PaidRunning > req.MaxActiveTasks {
			return "付费并发不能高于该用户的活跃任务上限"
		}
	}
	return ""
}

// XjAgentAdminSaveUserResources 设置单个用户的 Agent 资源档位/覆盖值；0 继承全局，-1 每日不限。
func XjAgentAdminSaveUserResources(c *gin.Context) {
	userId, err := strconv.Atoi(c.Param("id"))
	if err != nil || userId <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的用户 ID"})
		return
	}
	user, err := model.GetUserById(userId, false)
	if err != nil || user == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "用户不存在"})
		return
	}
	if !canManageTargetRole(c.GetInt("role"), user.Role) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "无权操作同级或更高级用户"})
		return
	}
	var req xjAgentUserLimitsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "参数格式不正确"})
		return
	}
	if msg := xjAgentValidateUserLimits(&req); msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": msg})
		return
	}
	limit := &model.XjAgentUserLimit{
		UserId: userId, Plan: strings.TrimSpace(req.Plan), MaxActiveTasks: req.MaxActiveTasks,
		FreeRunning: req.FreeRunning, PaidRunning: req.PaidRunning,
		FreeDailyTasks: req.FreeDailyTasks, PaidDailyTasks: req.PaidDailyTasks, ByokDailyTasks: req.ByokDailyTasks,
		MaxProjects: req.MaxProjects, Note: strings.TrimSpace(req.Note),
		UpdatedBy: c.GetInt("id"), UpdatedAt: time.Now().Unix(),
	}
	if err := model.UpsertXjAgentUserLimit(limit); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存用户资源配额失败：" + err.Error()})
		return
	}
	recordManageAuditFor(c, userId, "xj_agent.user_limits.update", map[string]any{
		"plan": limit.Plan, "max_active_tasks": limit.MaxActiveTasks,
		"free_running": limit.FreeRunning, "paid_running": limit.PaidRunning,
		"free_daily_tasks": limit.FreeDailyTasks, "paid_daily_tasks": limit.PaidDailyTasks,
		"byok_daily_tasks": limit.ByokDailyTasks, "max_projects": limit.MaxProjects,
	})
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "用户 Agent 资源配额已保存", "data": gin.H{
		"user_id": userId, "overrides": limit, "effective": model.GetXjAgentUserEffectiveLimits(userId),
	}})
}

// XjAgentAdminDeleteUserResources 移除用户覆盖，恢复继承全局默认。
func XjAgentAdminDeleteUserResources(c *gin.Context) {
	userId, err := strconv.Atoi(c.Param("id"))
	if err != nil || userId <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的用户 ID"})
		return
	}
	user, err := model.GetUserById(userId, false)
	if err != nil || user == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "用户不存在"})
		return
	}
	if !canManageTargetRole(c.GetInt("role"), user.Role) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "无权操作同级或更高级用户"})
		return
	}
	if err := model.DeleteXjAgentUserLimit(userId); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "重置用户资源配额失败：" + err.Error()})
		return
	}
	recordManageAuditFor(c, userId, "xj_agent.user_limits.reset", map[string]any{})
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "已重置为全局默认配额", "data": gin.H{
		"user_id": userId, "overrides": nil, "effective": model.GetXjAgentUserEffectiveLimits(userId),
	}})
}

// XjAgentUserQuota 返回当前登录用户生效的 Agent 资源额度与今日用量（用户侧透明展示）。
func XjAgentUserQuota(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "未登录"})
		return
	}
	active, running, queued, waiting, todayTasks, todayFollowups, todayCost, lastAt, projects := xjAgentUserUsageSnapshot(userId)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"limits": model.GetXjAgentUserEffectiveLimits(userId),
		"usage": gin.H{
			"active_tasks": active, "running_tasks": running, "queued_tasks": queued,
			"waiting_approval": waiting, "today_tasks": todayTasks, "today_followups": todayFollowups,
			"today_total": todayTasks + todayFollowups, "today_cost_quota": todayCost,
			"projects": projects, "last_task_at": lastAt,
		},
		"day_start":   xjAgentDayStartUnix(time.Now().Unix()),
		"server_time": time.Now().Unix(),
	}})
}
