package model

import (
	"encoding/json"
	"errors"
	"strings"

	"gorm.io/gorm"
)

// AstraAgentResourcePolicyOptionKey 全局 Agent 资源策略在 options 表中的键。
// 未设置或字段为 0 时继续沿用环境变量/内置默认值；字段为 -1 的每日额度表示“不限制”。
const AstraAgentResourcePolicyOptionKey = "astra_agent_resource_policy"

// AstraAgentResourcePolicy 全站 Agent 资源策略，管理员可在管理台动态调整，无需重启服务。
type AstraAgentResourcePolicy struct {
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

func (p *AstraAgentResourcePolicy) Normalize() {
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

// GetAstraAgentResourcePolicy 读取已保存的全局资源策略；未配置时返回零值结构（所有字段走默认）。
func GetAstraAgentResourcePolicy() AstraAgentResourcePolicy {
	var p AstraAgentResourcePolicy
	if DB == nil || !DB.Migrator().HasTable(&Option{}) {
		return p
	}
	var opt Option
	if err := DB.Where("`key` = ?", AstraAgentResourcePolicyOptionKey).First(&opt).Error; err != nil {
		return p
	}
	if strings.TrimSpace(opt.Value) != "" {
		_ = json.Unmarshal([]byte(opt.Value), &p)
	}
	p.Normalize()
	return p
}

// SaveAstraAgentResourcePolicy 持久化全局策略并刷新内存 OptionMap。
func SaveAstraAgentResourcePolicy(p AstraAgentResourcePolicy) error {
	p.Normalize()
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return UpdateOption(AstraAgentResourcePolicyOptionKey, string(raw))
}

// AstraAgentEffectiveMaxActivePerUser 每用户默认活跃任务上限：策略 > 环境变量 > 3。
func AstraAgentEffectiveMaxActivePerUser(policy AstraAgentResourcePolicy) int {
	if policy.MaxActivePerUser > 0 {
		return policy.MaxActivePerUser
	}
	return astraAgentEnvIntInRange("ASTRA_AGENT_MAX_ACTIVE_PER_USER", AstraAgentMaxActiveTasksPerUser, 1, 50)
}

// AstraAgentEffectiveFreeUserConcurrency 每用户免费任务默认运行槽位：策略 > 环境变量 > 1。
func AstraAgentEffectiveFreeUserConcurrency(policy AstraAgentResourcePolicy) int {
	if policy.FreeUserConcurrency > 0 {
		return policy.FreeUserConcurrency
	}
	return astraAgentEnvIntInRange("ASTRA_AGENT_FREE_USER_CONCURRENCY", 1, 1, 50)
}

// AstraAgentEffectivePaidUserConcurrency 每用户付费/BYOK 任务默认运行槽位：策略 > 环境变量 > 2。
func AstraAgentEffectivePaidUserConcurrency(policy AstraAgentResourcePolicy) int {
	if policy.PaidUserConcurrency > 0 {
		return policy.PaidUserConcurrency
	}
	return astraAgentEnvIntInRange("ASTRA_AGENT_PAID_USER_CONCURRENCY", 2, 1, 50)
}

func astraAgentEffectiveDaily(configured int, envName string, def int) int {
	if configured < 0 {
		return 0 // 显式不限制
	}
	if configured > 0 {
		return configured
	}
	return astraAgentEnvIntInRange(envName, def, 0, 10000)
}

func AstraAgentEffectiveFreeDailyTasks(policy AstraAgentResourcePolicy) int {
	return astraAgentEffectiveDaily(policy.FreeDailyTasks, "ASTRA_AGENT_FREE_DAILY_TASKS", 10)
}

func AstraAgentEffectivePaidDailyTasks(policy AstraAgentResourcePolicy) int {
	return astraAgentEffectiveDaily(policy.PaidDailyTasks, "ASTRA_AGENT_PAID_DAILY_TASKS", 30)
}

func AstraAgentEffectiveByokDailyTasks(policy AstraAgentResourcePolicy) int {
	return astraAgentEffectiveDaily(policy.ByokDailyTasks, "ASTRA_AGENT_BYOK_DAILY_TASKS", 30)
}

// AstraAgentEffectiveMaxProjectsPerUser 每用户默认可创建的个人项目数：策略 > 环境变量 > 20。
func AstraAgentEffectiveMaxProjectsPerUser(policy AstraAgentResourcePolicy) int {
	if policy.MaxProjectsPerUser > 0 {
		return policy.MaxProjectsPerUser
	}
	return astraAgentEnvIntInRange("ASTRA_AGENT_MAX_PROJECTS_PER_USER", 20, 1, 1000)
}

// AstraAgentUserLimit 每用户 Agent 资源覆盖值。0 表示继承全局默认；每日额度 -1 表示不限制。
type AstraAgentUserLimit struct {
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

func (AstraAgentUserLimit) TableName() string {
	return "astra_agent_user_limits"
}

// GetAstraAgentUserLimit 读取用户覆盖配置；无记录或表未迁移时返回 nil。
func GetAstraAgentUserLimit(userId int) *AstraAgentUserLimit {
	if DB == nil || userId <= 0 {
		return nil
	}
	if !DB.Migrator().HasTable(&AstraAgentUserLimit{}) {
		return nil
	}
	var l AstraAgentUserLimit
	err := DB.Where("user_id = ?", userId).First(&l).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err != nil {
		return nil
	}
	return &l
}

// UpsertAstraAgentUserLimit 保存用户覆盖配置（幂等）。
func UpsertAstraAgentUserLimit(l *AstraAgentUserLimit) error {
	if DB == nil || l == nil || l.UserId <= 0 {
		return errors.New("无效的用户资源配额")
	}
	return DB.Save(l).Error
}

// DeleteAstraAgentUserLimit 删除用户覆盖配置，恢复继承全局默认。
func DeleteAstraAgentUserLimit(userId int) error {
	if DB == nil || userId <= 0 {
		return nil
	}
	if !DB.Migrator().HasTable(&AstraAgentUserLimit{}) {
		return nil
	}
	return DB.Where("user_id = ?", userId).Delete(&AstraAgentUserLimit{}).Error
}

func astraAgentUserOverrideRaw(userId int, get func(*AstraAgentUserLimit) int) int {
	if l := GetAstraAgentUserLimit(userId); l != nil && get != nil {
		return get(l)
	}
	return 0
}

// We do not expose a magic "infinite" number to clients: -1 means unlimited
// for administrators (0 continues to mean "inherit" for per-user overrides).
const AstraAgentAdminUnlimited = -1

// AstraAgentUserMaxActiveTasks 返回该用户生效的活跃任务上限；管理员返回 -1（不限）。
func AstraAgentUserMaxActiveTasks(userId int) int {
	if IsAdminUser(userId) {
		return AstraAgentAdminUnlimited
	}
	policy := GetAstraAgentResourcePolicy()
	limit := AstraAgentEffectiveMaxActivePerUser(policy)
	if v := astraAgentUserOverrideRaw(userId, func(l *AstraAgentUserLimit) int { return l.MaxActiveTasks }); v > 0 {
		limit = v
	}
	if limit < 1 {
		limit = 1
	}
	return limit
}

// AstraAgentUserMaxRunning 返回该用户生效的同运行槽位数（按优先级）；管理员返回 -1（不限）。
func AstraAgentUserMaxRunning(userId int, priority int) int {
	if IsAdminUser(userId) {
		return AstraAgentAdminUnlimited
	}
	policy := GetAstraAgentResourcePolicy()
	active := AstraAgentUserMaxActiveTasks(userId)
	var limit int
	if priority == 0 {
		limit = AstraAgentEffectiveFreeUserConcurrency(policy)
		if v := astraAgentUserOverrideRaw(userId, func(l *AstraAgentUserLimit) int { return l.FreeRunning }); v > 0 {
			limit = v
		}
	} else {
		limit = AstraAgentEffectivePaidUserConcurrency(policy)
		if v := astraAgentUserOverrideRaw(userId, func(l *AstraAgentUserLimit) int { return l.PaidRunning }); v > 0 {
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

func astraAgentUserDaily(configured int, fallback int) int {
	if configured < 0 {
		return 0
	}
	if configured > 0 {
		return configured
	}
	return fallback
}

// AstraAgentUserDailyTaskLimit 返回该用户生效的每日任务/追问额度；0 表示不限制，管理员始终不限制。
func AstraAgentUserDailyTaskLimit(userId int, group string, priority int) int {
	return astraAgentUserDailyTaskLimit(userId, group, priority, IsAdminUser(userId))
}

func astraAgentUserDailyTaskLimit(userId int, group string, priority int, admin bool) int {
	if admin {
		return 0
	}
	policy := GetAstraAgentResourcePolicy()
	g := strings.ToLower(strings.TrimSpace(group))
	var configured, fallback int
	switch {
	case g == "provider":
		configured = astraAgentUserOverrideRaw(userId, func(l *AstraAgentUserLimit) int { return l.ByokDailyTasks })
		fallback = AstraAgentEffectiveByokDailyTasks(policy)
	case priority == 0 || g == "free":
		configured = astraAgentUserOverrideRaw(userId, func(l *AstraAgentUserLimit) int { return l.FreeDailyTasks })
		fallback = AstraAgentEffectiveFreeDailyTasks(policy)
	default:
		configured = astraAgentUserOverrideRaw(userId, func(l *AstraAgentUserLimit) int { return l.PaidDailyTasks })
		fallback = AstraAgentEffectivePaidDailyTasks(policy)
	}
	return astraAgentUserDaily(configured, fallback)
}

// AstraAgentUserMaxProjects 返回该用户生效的个人项目上限；管理员返回 -1（不限）。
func AstraAgentUserMaxProjects(userId int) int {
	if IsAdminUser(userId) {
		return AstraAgentAdminUnlimited
	}
	policy := GetAstraAgentResourcePolicy()
	limit := AstraAgentEffectiveMaxProjectsPerUser(policy)
	if v := astraAgentUserOverrideRaw(userId, func(l *AstraAgentUserLimit) int { return l.MaxProjects }); v > 0 {
		limit = v
	}
	if limit < 1 {
		limit = 1
	}
	return limit
}

// AstraAgentUserEffectiveLimits 面向前端/API 的生效配额快照。
type AstraAgentUserEffectiveLimits struct {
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

// GetAstraAgentUserEffectiveLimits 汇总该用户的最终生效配额（含覆盖值与全局默认）。
func GetAstraAgentUserEffectiveLimits(userId int) AstraAgentUserEffectiveLimits {
	out := AstraAgentUserEffectiveLimits{
		UserId:         userId,
		Plan:           "default",
		MaxActiveTasks: AstraAgentUserMaxActiveTasks(userId),
		FreeRunning:    AstraAgentUserMaxRunning(userId, 0),
		PaidRunning:    AstraAgentUserMaxRunning(userId, 1),
		FreeDailyTasks: AstraAgentUserDailyTaskLimit(userId, "free", 0),
		PaidDailyTasks: AstraAgentUserDailyTaskLimit(userId, "default", 1),
		ByokDailyTasks: AstraAgentUserDailyTaskLimit(userId, "provider", 1),
		MaxProjects:    AstraAgentUserMaxProjects(userId),
	}
	if l := GetAstraAgentUserLimit(userId); l != nil && strings.TrimSpace(l.Plan) != "" {
		out.Plan = l.Plan
	}
	return out
}
