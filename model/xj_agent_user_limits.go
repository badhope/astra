package model

import (
	"encoding/json"
	"errors"
	"strings"

	"gorm.io/gorm"
)

// XjAgentResourcePolicyOptionKey 全局 Agent 资源策略在 options 表中的键。
// 未设置或字段为 0 时继续沿用环境变量/内置默认值；字段为 -1 的每日额度表示“不限制”。
const XjAgentResourcePolicyOptionKey = "xj_agent_resource_policy"

// XjAgentResourcePolicy 全站 Agent 资源策略，管理员可在管理台动态调整，无需重启服务。
type XjAgentResourcePolicy struct {
	TotalConcurrency    int `json:"total_concurrency"`
	PaidConcurrency     int `json:"paid_concurrency"`
	FreeConcurrency     int `json:"free_concurrency"`
	MaxActivePerUser    int `json:"max_active_per_user"`
	FreeUserConcurrency int `json:"free_user_concurrency"`
	PaidUserConcurrency int `json:"paid_user_concurrency"`
	FreeDailyTasks      int `json:"free_daily_tasks"`
	PaidDailyTasks      int `json:"paid_daily_tasks"`
	ByokDailyTasks      int `json:"byok_daily_tasks"`
	MaxProjectsPerUser  int `json:"max_projects_per_user"`
}

func (p *XjAgentResourcePolicy) Normalize() {
	if p == nil {
		return
	}
	clamp := func(v, max int) int {
		if v <= 0 {
			return 0
		}
		if v > max {
			return max
		}
		return v
	}
	p.TotalConcurrency = clamp(p.TotalConcurrency, 16)
	p.PaidConcurrency = clamp(p.PaidConcurrency, 16)
	p.FreeConcurrency = clamp(p.FreeConcurrency, 16)
	p.MaxActivePerUser = clamp(p.MaxActivePerUser, 50)
	p.FreeUserConcurrency = clamp(p.FreeUserConcurrency, 50)
	p.PaidUserConcurrency = clamp(p.PaidUserConcurrency, 50)
	daily := func(v int) int {
		if v < 0 {
			return -1
		}
		if v > 10000 {
			return 10000
		}
		return v
	}
	p.FreeDailyTasks = daily(p.FreeDailyTasks)
	p.PaidDailyTasks = daily(p.PaidDailyTasks)
	p.ByokDailyTasks = daily(p.ByokDailyTasks)
	p.MaxProjectsPerUser = clamp(p.MaxProjectsPerUser, 1000)
}

// GetXjAgentResourcePolicy 读取已保存的全局资源策略；未配置时返回零值结构（所有字段走默认）。
func GetXjAgentResourcePolicy() XjAgentResourcePolicy {
	var p XjAgentResourcePolicy
	if DB == nil || !DB.Migrator().HasTable(&Option{}) {
		return p
	}
	var opt Option
	if err := DB.Where("`key` = ?", XjAgentResourcePolicyOptionKey).First(&opt).Error; err != nil {
		return p
	}
	if strings.TrimSpace(opt.Value) != "" {
		_ = json.Unmarshal([]byte(opt.Value), &p)
	}
	p.Normalize()
	return p
}

// SaveXjAgentResourcePolicy 持久化全局策略并刷新内存 OptionMap。
func SaveXjAgentResourcePolicy(p XjAgentResourcePolicy) error {
	p.Normalize()
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return UpdateOption(XjAgentResourcePolicyOptionKey, string(raw))
}

// XjAgentEffectiveMaxActivePerUser 每用户默认活跃任务上限：策略 > 环境变量 > 3。
func XjAgentEffectiveMaxActivePerUser(policy XjAgentResourcePolicy) int {
	if policy.MaxActivePerUser > 0 {
		return policy.MaxActivePerUser
	}
	return xjAgentEnvIntInRange("XJ_AGENT_MAX_ACTIVE_PER_USER", XjAgentMaxActiveTasksPerUser, 1, 50)
}

// XjAgentEffectiveFreeUserConcurrency 每用户免费任务默认运行槽位：策略 > 环境变量 > 1。
func XjAgentEffectiveFreeUserConcurrency(policy XjAgentResourcePolicy) int {
	if policy.FreeUserConcurrency > 0 {
		return policy.FreeUserConcurrency
	}
	return xjAgentEnvIntInRange("XJ_AGENT_FREE_USER_CONCURRENCY", 1, 1, 50)
}

// XjAgentEffectivePaidUserConcurrency 每用户付费/BYOK 任务默认运行槽位：策略 > 环境变量 > 2。
func XjAgentEffectivePaidUserConcurrency(policy XjAgentResourcePolicy) int {
	if policy.PaidUserConcurrency > 0 {
		return policy.PaidUserConcurrency
	}
	return xjAgentEnvIntInRange("XJ_AGENT_PAID_USER_CONCURRENCY", 2, 1, 50)
}

func xjAgentEffectiveDaily(configured int, envName string, def int) int {
	if configured < 0 {
		return 0 // 显式不限制
	}
	if configured > 0 {
		return configured
	}
	return xjAgentEnvIntInRange(envName, def, 0, 10000)
}

func XjAgentEffectiveFreeDailyTasks(policy XjAgentResourcePolicy) int {
	return xjAgentEffectiveDaily(policy.FreeDailyTasks, "XJ_AGENT_FREE_DAILY_TASKS", 10)
}

func XjAgentEffectivePaidDailyTasks(policy XjAgentResourcePolicy) int {
	return xjAgentEffectiveDaily(policy.PaidDailyTasks, "XJ_AGENT_PAID_DAILY_TASKS", 30)
}

func XjAgentEffectiveByokDailyTasks(policy XjAgentResourcePolicy) int {
	return xjAgentEffectiveDaily(policy.ByokDailyTasks, "XJ_AGENT_BYOK_DAILY_TASKS", 30)
}

// XjAgentEffectiveMaxProjectsPerUser 每用户默认可创建的个人项目数：策略 > 环境变量 > 20。
func XjAgentEffectiveMaxProjectsPerUser(policy XjAgentResourcePolicy) int {
	if policy.MaxProjectsPerUser > 0 {
		return policy.MaxProjectsPerUser
	}
	return xjAgentEnvIntInRange("XJ_AGENT_MAX_PROJECTS_PER_USER", 20, 1, 1000)
}

// XjAgentUserLimit 每用户 Agent 资源覆盖值。0 表示继承全局默认；每日额度 -1 表示不限制。
type XjAgentUserLimit struct {
	UserId         int    `gorm:"primaryKey;autoIncrement:false" json:"user_id"`
	Plan           string `gorm:"type:varchar(32);default:''" json:"plan"`
	MaxActiveTasks int    `gorm:"default:0" json:"max_active_tasks"`
	FreeRunning    int    `gorm:"default:0" json:"free_running"`
	PaidRunning    int    `gorm:"default:0" json:"paid_running"`
	FreeDailyTasks int    `gorm:"default:0" json:"free_daily_tasks"`
	PaidDailyTasks int    `gorm:"default:0" json:"paid_daily_tasks"`
	ByokDailyTasks int    `gorm:"default:0" json:"byok_daily_tasks"`
	MaxProjects    int    `gorm:"default:0" json:"max_projects"`
	Note           string `gorm:"type:text" json:"note"`
	UpdatedBy      int    `gorm:"default:0" json:"updated_by"`
	UpdatedAt      int64  `gorm:"bigint;default:0" json:"updated_at"`
}

func (XjAgentUserLimit) TableName() string {
	return "xj_agent_user_limits"
}

// GetXjAgentUserLimit 读取用户覆盖配置；无记录或表未迁移时返回 nil。
func GetXjAgentUserLimit(userId int) *XjAgentUserLimit {
	if DB == nil || userId <= 0 {
		return nil
	}
	if !DB.Migrator().HasTable(&XjAgentUserLimit{}) {
		return nil
	}
	var l XjAgentUserLimit
	err := DB.Where("user_id = ?", userId).First(&l).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err != nil {
		return nil
	}
	return &l
}

// UpsertXjAgentUserLimit 保存用户覆盖配置（幂等）。
func UpsertXjAgentUserLimit(l *XjAgentUserLimit) error {
	if DB == nil || l == nil || l.UserId <= 0 {
		return errors.New("无效的用户资源配额")
	}
	return DB.Save(l).Error
}

// DeleteXjAgentUserLimit 删除用户覆盖配置，恢复继承全局默认。
func DeleteXjAgentUserLimit(userId int) error {
	if DB == nil || userId <= 0 {
		return nil
	}
	if !DB.Migrator().HasTable(&XjAgentUserLimit{}) {
		return nil
	}
	return DB.Where("user_id = ?", userId).Delete(&XjAgentUserLimit{}).Error
}

func xjAgentUserOverrideRaw(userId int, get func(*XjAgentUserLimit) int) int {
	if l := GetXjAgentUserLimit(userId); l != nil && get != nil {
		return get(l)
	}
	return 0
}

// We do not expose a magic "infinite" number to clients: -1 means unlimited
// for administrators (0 continues to mean "inherit" for per-user overrides).
const XjAgentAdminUnlimited = -1

// XjAgentUserMaxActiveTasks 返回该用户生效的活跃任务上限；管理员返回 -1（不限）。
func XjAgentUserMaxActiveTasks(userId int) int {
	if IsAdminUser(userId) {
		return XjAgentAdminUnlimited
	}
	policy := GetXjAgentResourcePolicy()
	limit := XjAgentEffectiveMaxActivePerUser(policy)
	if v := xjAgentUserOverrideRaw(userId, func(l *XjAgentUserLimit) int { return l.MaxActiveTasks }); v > 0 {
		limit = v
	}
	if limit < 1 {
		limit = 1
	}
	return limit
}

// XjAgentUserMaxRunning 返回该用户生效的同运行槽位数（按优先级）；管理员返回 -1（不限）。
func XjAgentUserMaxRunning(userId int, priority int) int {
	if IsAdminUser(userId) {
		return XjAgentAdminUnlimited
	}
	policy := GetXjAgentResourcePolicy()
	active := XjAgentUserMaxActiveTasks(userId)
	var limit int
	if priority == 0 {
		limit = XjAgentEffectiveFreeUserConcurrency(policy)
		if v := xjAgentUserOverrideRaw(userId, func(l *XjAgentUserLimit) int { return l.FreeRunning }); v > 0 {
			limit = v
		}
	} else {
		limit = XjAgentEffectivePaidUserConcurrency(policy)
		if v := xjAgentUserOverrideRaw(userId, func(l *XjAgentUserLimit) int { return l.PaidRunning }); v > 0 {
			limit = v
		}
	}
	if limit < 1 {
		limit = 1
	}
	if limit > active {
		limit = active
	}
	return limit
}

func xjAgentUserDaily(configured int, fallback int) int {
	if configured < 0 {
		return 0
	}
	if configured > 0 {
		return configured
	}
	return fallback
}

// XjAgentUserDailyTaskLimit 返回该用户生效的每日任务/追问额度；0 表示不限制，管理员始终不限制。
func XjAgentUserDailyTaskLimit(userId int, group string, priority int) int {
	return xjAgentUserDailyTaskLimit(userId, group, priority, IsAdminUser(userId))
}

func xjAgentUserDailyTaskLimit(userId int, group string, priority int, admin bool) int {
	if admin {
		return 0
	}
	policy := GetXjAgentResourcePolicy()
	g := strings.ToLower(strings.TrimSpace(group))
	var configured, fallback int
	switch {
	case g == "provider":
		configured = xjAgentUserOverrideRaw(userId, func(l *XjAgentUserLimit) int { return l.ByokDailyTasks })
		fallback = XjAgentEffectiveByokDailyTasks(policy)
	case priority == 0 || g == "free":
		configured = xjAgentUserOverrideRaw(userId, func(l *XjAgentUserLimit) int { return l.FreeDailyTasks })
		fallback = XjAgentEffectiveFreeDailyTasks(policy)
	default:
		configured = xjAgentUserOverrideRaw(userId, func(l *XjAgentUserLimit) int { return l.PaidDailyTasks })
		fallback = XjAgentEffectivePaidDailyTasks(policy)
	}
	return xjAgentUserDaily(configured, fallback)
}

// XjAgentUserMaxProjects 返回该用户生效的个人项目上限；管理员返回 -1（不限）。
func XjAgentUserMaxProjects(userId int) int {
	if IsAdminUser(userId) {
		return XjAgentAdminUnlimited
	}
	policy := GetXjAgentResourcePolicy()
	limit := XjAgentEffectiveMaxProjectsPerUser(policy)
	if v := xjAgentUserOverrideRaw(userId, func(l *XjAgentUserLimit) int { return l.MaxProjects }); v > 0 {
		limit = v
	}
	if limit < 1 {
		limit = 1
	}
	return limit
}

// XjAgentUserEffectiveLimits 面向前端/API 的生效配额快照。
type XjAgentUserEffectiveLimits struct {
	UserId         int    `json:"user_id"`
	Plan           string `json:"plan"`
	MaxActiveTasks int    `json:"max_active_tasks"`
	FreeRunning    int    `json:"free_running"`
	PaidRunning    int    `json:"paid_running"`
	FreeDailyTasks int    `json:"free_daily_tasks"`
	PaidDailyTasks int    `json:"paid_daily_tasks"`
	ByokDailyTasks int    `json:"byok_daily_tasks"`
	MaxProjects    int    `json:"max_projects"`
}

// GetXjAgentUserEffectiveLimits 汇总该用户的最终生效配额（含覆盖值与全局默认）。
func GetXjAgentUserEffectiveLimits(userId int) XjAgentUserEffectiveLimits {
	out := XjAgentUserEffectiveLimits{
		UserId:         userId,
		Plan:           "default",
		MaxActiveTasks: XjAgentUserMaxActiveTasks(userId),
		FreeRunning:    XjAgentUserMaxRunning(userId, 0),
		PaidRunning:    XjAgentUserMaxRunning(userId, 1),
		FreeDailyTasks: XjAgentUserDailyTaskLimit(userId, "free", 0),
		PaidDailyTasks: XjAgentUserDailyTaskLimit(userId, "default", 1),
		ByokDailyTasks: XjAgentUserDailyTaskLimit(userId, "provider", 1),
		MaxProjects:    XjAgentUserMaxProjects(userId),
	}
	if l := GetXjAgentUserLimit(userId); l != nil && strings.TrimSpace(l.Plan) != "" {
		out.Plan = l.Plan
	}
	return out
}
