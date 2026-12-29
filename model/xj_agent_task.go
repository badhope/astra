package model

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/badhope/astra/common"

	"gorm.io/gorm"
)

// XjAgentTask 记录对话站里的 Agent 自主多步任务（后台队列执行，可在任务面板查看/停止/下载产物）。
type XjAgentTask struct {
	Id                   int    `gorm:"primaryKey" json:"id"`
	UserId               int    `gorm:"index;not null" json:"user_id"`
	Title                string `gorm:"size:255" json:"title"`
	Prompt               string `gorm:"type:text" json:"prompt"`
	Model                string `gorm:"size:128" json:"model"`
	Group                string `gorm:"size:64" json:"group"`
	PermissionMode       string `gorm:"size:20;default:'build'" json:"permission_mode"` // plan / edit / build / guarded / yolo
	Status               string `gorm:"size:20;index" json:"status"`                    // queued / running / waiting_approval / done / failed / stopped
	PendingApprovalJson  string `gorm:"type:text" json:"-"`
	TrustedHooksDigest   string `gorm:"size:64" json:"-"`
	StepsJson            string `gorm:"type:text" json:"-"`
	Result               string `gorm:"type:text" json:"result"`
	Error                string `gorm:"type:text" json:"error"`
	ArtifactsJson        string `gorm:"type:text" json:"-"`
	PlanJson             string `gorm:"type:text" json:"-"`
	AttachmentsJson      string `gorm:"type:text" json:"-"`
	RouteJson            string `gorm:"type:text" json:"-"`
	GrantedToolsJson     string `gorm:"type:text" json:"-"`
	StepCount            int    `gorm:"default:0" json:"step_count"`
	QuotaBefore          int64  `gorm:"default:0" json:"-"`
	QuotaAfter           int64  `gorm:"default:0" json:"-"`
	CostQuota            int64  `gorm:"default:0" json:"cost_quota"`
	MaxSteps             int    `gorm:"default:30" json:"max_steps"`
	MaxCostQuota         int64  `gorm:"default:0" json:"max_cost_quota"`
	Priority             int    `gorm:"not null" json:"priority"`               // 1 付费优先，0 免费低优先级
	QueueWeight          int    `gorm:"not null;default:0" json:"queue_weight"` // 同计费优先级内的调度权重：交互任务 > 修复/CI > 审查/MCP > Webhook > 定时
	Confirmed            bool   `gorm:"default:false" json:"confirmed"`
	GoalMode             bool   `gorm:"default:false" json:"goal_mode"`
	Goal                 string `gorm:"type:text" json:"goal"`
	AcceptanceCriteria   string `gorm:"type:text" json:"acceptance_criteria"`
	GoalStatus           string `gorm:"size:20;default:''" json:"goal_status"` // pending / passed / failed
	NetworkAllowlistJson string `gorm:"type:text" json:"-"`                    // 任务级额外出站域名白名单（JSON 字符串数组）
	VerificationJson     string `gorm:"type:text" json:"-"`
	ResumeCount          int    `gorm:"default:0" json:"resume_count"`
	TokenId              int    `gorm:"default:0" json:"-"`
	ProjectId            int    `gorm:"index;default:0" json:"project_id"`       // 关联持久化项目工作区；0 表示一次性任务工作区
	SpecId               int    `gorm:"index;default:0" json:"spec_id"`          // 关联需求 Spec；0 表示未关联
	Branch               string `gorm:"size:120;index;default:''" json:"branch"` // 任务实际使用的分支；空表示历史任务按项目默认分支归属
	BaseBranch           string `gorm:"size:120;default:''" json:"base_branch"`
	Worktree             string `gorm:"size:120;default:''" json:"-"`           // branch 任务的独立工作树目录名（位于 .worktrees/<项目工作区>/ 下）
	MergeStatus          string `gorm:"size:20;default:''" json:"merge_status"` // pending / merged / conflict
	MergeConflictJson    string `gorm:"type:text" json:"-"`
	MergedAt             int64  `json:"merged_at"`
	MergeCommit          string `gorm:"size:64" json:"merge_commit"`
	PRUrl                string `gorm:"size:500;default:''" json:"pr_url"`         // 由任务分支创建的远端 PR/MR 链接
	PRNumber             int    `gorm:"default:0" json:"pr_number"`                // 远端 PR/MR 编号
	PRProvider           string `gorm:"size:20;default:''" json:"pr_provider"`     // github / gitlab / gitee
	PRState              string `gorm:"size:20;default:''" json:"pr_state"`        // open / merged / closed
	PRBaseBranch         string `gorm:"size:120;default:''" json:"pr_base_branch"` // PR/MR 目标分支
	PRCommit             string `gorm:"size:64;default:''" json:"pr_commit"`       // 创建 PR/MR 时的头提交
	PRCreatedAt          int64  `gorm:"default:0" json:"pr_created_at"`
	Workspace            string `gorm:"size:255" json:"-"` // 持久化工作区目录名（随机后缀，避免跨任务猜测）
	WorkerId             string `gorm:"size:64" json:"-"`
	LeaseUntil           int64  `gorm:"default:0;index" json:"-"`
	HeartbeatAt          int64  `gorm:"default:0" json:"-"`
	LastProgressAt       int64  `gorm:"default:0" json:"-"`
	StartedAt            int64  `gorm:"default:0" json:"started_at"`
	FinishedAt           int64  `gorm:"default:0" json:"finished_at"`
	CreatedAt            int64  `gorm:"index" json:"created_at"`
	UpdatedAt            int64  `json:"updated_at"`
}

func (XjAgentTask) TableName() string {
	return "xj_agent_tasks"
}

func CreateXjAgentTask(t *XjAgentTask) error {
	return DB.Create(t).Error
}

// UpdateXjAgentTaskGoal 更新任务 Goal 验收状态与最近一次验证明细。
func UpdateXjAgentTaskGoal(taskId int, workerId, status, verificationJSON string) error {
	now := time.Now().Unix()
	q := DB.Model(&XjAgentTask{}).Where("id = ?", taskId)
	if strings.TrimSpace(workerId) != "" {
		q = q.Where("worker_id = ?", workerId)
	}
	res := q.Updates(map[string]any{
		"goal_status": status, "verification_json": verificationJSON,
		"updated_at": now, "last_progress_at": now,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("任务状态已变化，无权写入验收结果")
	}
	return nil
}

// XjAgentMaxActiveTasksPerUser 同一用户最多同时存在的活跃 Agent 任务数（排队/运行/待审批）。
// 任务可并行推进，超过上限时提示用户等待或先停止其中一个。
const XjAgentMaxActiveTasksPerUser = 3

// ErrXjAgentDailyTaskLimit 当日 Agent 任务次数配额已用完（按北京时间零点重置）。
var ErrXjAgentDailyTaskLimit = errors.New("今日 Agent 任务配额已用完")

func xjAgentEnvIntInRange(name string, def, min, max int) int {
	raw := strings.TrimSpace(common.AgentEnv(name))
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < min || v > max {
		return def
	}
	return v
}

// XjAgentMaxRunningPerUser 全站默认的每用户同运行槽位数（策略 > 环境变量 > 1/2），会被每用户覆盖值进一步收敛。
// waiting_approval 不占用运行槽位，但仍占用活跃任务名额。
func XjAgentMaxRunningPerUser(priority int) int {
	policy := GetXjAgentResourcePolicy()
	active := XjAgentEffectiveMaxActivePerUser(policy)
	limit := XjAgentEffectivePaidUserConcurrency(policy)
	if priority == 0 {
		limit = XjAgentEffectiveFreeUserConcurrency(policy)
	}
	if limit > active {
		limit = active
	}
	if limit < 1 {
		limit = 1
	}
	return limit
}

// XjAgentDailyTaskLimit 全站默认每用户每日新建任务上限：策略 > 免费 10 / 付费 30 / BYOK 30；0 表示不限制。
func XjAgentDailyTaskLimit(group string, priority int) int {
	policy := GetXjAgentResourcePolicy()
	g := strings.ToLower(strings.TrimSpace(group))
	switch {
	case g == "provider":
		return XjAgentEffectiveByokDailyTasks(policy)
	case priority == 0 || g == "free":
		return XjAgentEffectiveFreeDailyTasks(policy)
	default:
		return XjAgentEffectivePaidDailyTasks(policy)
	}
}

func xjAgentDayStartCST(now int64) int64 {
	loc := time.FixedZone("CST", 8*3600)
	t := time.Unix(now, 0).In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc).Unix()
}

func xjAgentDailyTaskCountWithDB(db *gorm.DB, userId int, group string, priority int, now int64) int64 {
	if db == nil {
		return 0
	}
	var n int64
	q := db.Model(&XjAgentTask{}).Where("user_id = ? AND created_at >= ?", userId, xjAgentDayStartCST(now))
	g := strings.ToLower(strings.TrimSpace(group))
	switch {
	case g == "provider":
		q = q.Where("`group` = ? AND priority = ?", "provider", 1)
	case priority == 0 || g == "free":
		q = q.Where("priority = ?", 0)
	default:
		q = q.Where("priority = ? AND `group` <> ?", 1, "provider")
	}
	q.Count(&n)
	return n
}

func xjAgentDailyTaskCount(userId int, group string, priority int, now int64) int64 {
	return xjAgentDailyTaskCountWithDB(DB, userId, group, priority, now)
}

func xjAgentDailyFollowupCountWithDB(db *gorm.DB, userId int, group string, priority int, now int64) int64 {
	if db == nil {
		return 0
	}
	var n int64
	q := db.Table("xj_agent_trace_events AS e").
		Joins("JOIN xj_agent_tasks AS t ON t.id = e.task_id").
		Where("t.user_id = ? AND e.kind IN ? AND e.created_at >= ?", userId, []string{"task_followup", "task_resumed"}, xjAgentDayStartCST(now))
	g := strings.ToLower(strings.TrimSpace(group))
	switch {
	case g == "provider":
		q = q.Where("t.`group` = ? AND t.priority = ?", "provider", 1)
	case priority == 0 || g == "free":
		q = q.Where("t.priority = ?", 0)
	default:
		q = q.Where("t.priority = ? AND t.`group` <> ?", 1, "provider")
	}
	q.Count(&n)
	return n
}

func xjAgentDailyFollowupCount(userId int, group string, priority int, now int64) int64 {
	return xjAgentDailyFollowupCountWithDB(DB, userId, group, priority, now)
}

func xjAgentDailyQuotaError(t *XjAgentTask, limit int) error {
	if limit <= 0 || t == nil {
		return nil
	}
	label := "付费"
	g := strings.ToLower(strings.TrimSpace(t.Group))
	if g == "provider" {
		label = "自带 Key "
	} else if t.Priority == 0 || g == "free" {
		label = "免费"
	}
	return fmt.Errorf("%w：%s任务每天最多 %d 个（北京时间零点重置），请明天再试或切换计费方式", ErrXjAgentDailyTaskLimit, label, limit)
}

// CheckXjAgentDailyTaskLimitTx 在数据库事务内校验当日新建任务配额。
func CheckXjAgentDailyTaskLimitTx(tx *gorm.DB, t *XjAgentTask) error {
	if tx == nil || t == nil {
		return nil
	}
	if isAdminUserWithDB(tx, t.UserId) {
		return nil
	}
	limit := xjAgentUserDailyTaskLimit(t.UserId, t.Group, t.Priority, false)
	if limit <= 0 {
		return nil
	}
	now := time.Now().Unix()
	used := xjAgentDailyTaskCountWithDB(tx, t.UserId, t.Group, t.Priority, now) + xjAgentDailyFollowupCountWithDB(tx, t.UserId, t.Group, t.Priority, now)
	if used >= int64(limit) {
		return xjAgentDailyQuotaError(t, limit)
	}
	return nil
}

// CheckXjAgentDailyTaskLimit 校验当日新建任务配额（在创建任务锁内调用）。
func CheckXjAgentDailyTaskLimit(t *XjAgentTask) error {
	if DB == nil || t == nil {
		return nil
	}
	return CheckXjAgentDailyTaskLimitTx(DB, t)
}

// CheckXjAgentDailyFollowupLimitTx 在数据库事务内校验追加追问/续跑是否超出当日任务配额。
func CheckXjAgentDailyFollowupLimitTx(tx *gorm.DB, t *XjAgentTask) error {
	if tx == nil || t == nil {
		return nil
	}
	if isAdminUserWithDB(tx, t.UserId) {
		return nil
	}
	limit := xjAgentUserDailyTaskLimit(t.UserId, t.Group, t.Priority, false)
	if limit <= 0 {
		return nil
	}
	now := time.Now().Unix()
	used := xjAgentDailyTaskCountWithDB(tx, t.UserId, t.Group, t.Priority, now) + xjAgentDailyFollowupCountWithDB(tx, t.UserId, t.Group, t.Priority, now)
	if used >= int64(limit) {
		return xjAgentDailyQuotaError(t, limit)
	}
	return nil
}

// CheckXjAgentDailyFollowupLimit 校验追加追问/续跑是否超出当日任务配额。
func CheckXjAgentDailyFollowupLimit(t *XjAgentTask) error {
	if DB == nil || t == nil {
		return nil
	}
	return CheckXjAgentDailyFollowupLimitTx(DB, t)
}

// EnsureXjAgentActiveUniqueIndex 兼容历史迁移：旧版本用部分唯一索引限制每用户 1 个活跃任务，
// 现在允许多任务并行，因此移除该唯一索引，仅保留非唯一的部分索引用于队列查询。
func EnsureXjAgentActiveUniqueIndex() error {
	if err := DB.Exec(`DROP INDEX IF EXISTS idx_xj_agent_tasks_active_user`).Error; err != nil {
		return err
	}
	return DB.Exec(`CREATE INDEX IF NOT EXISTS idx_xj_agent_tasks_user_active ON xj_agent_tasks(user_id) WHERE status IN ('queued','running','waiting_approval')`).Error
}

var xjAgentActiveCreateMu sync.Mutex

// xjAgentLockUserRowTx takes a write lock on the user row inside tx. The no-op
// UPDATE acquires SQLite's write lock and MySQL/PostgreSQL's row lock, so task
// creation and requeue quota checks stay atomic across multiple server instances.
func xjAgentLockUserRowTx(tx *gorm.DB, userId int) error {
	if tx == nil || userId <= 0 {
		return errors.New("用户信息无效")
	}
	if !tx.Migrator().HasTable("users") {
		// 仅用于未迁移 users 表的单元测试库；生产库始终存在 users 表并由行锁串行化。
		return nil
	}
	res := tx.Exec("UPDATE users SET id = id WHERE id = ?", userId)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		// MySQL 默认只统计真正变更的行，无变化 UPDATE 会返回 0；回查用户是否存在。
		var cnt int64
		if err := tx.Table("users").Where("id = ?", userId).Count(&cnt).Error; err != nil {
			return err
		}
		if cnt == 0 {
			return errors.New("任务所属用户不存在")
		}
	}
	return nil
}

// CreateXjAgentTaskWithActiveLimit 在数据库事务内锁定用户行，串行检查每日配额与
// 活跃任务上限并创建任务，跨进程/多实例下也不会超发。返回 false 表示该用户活跃任务数已达上限。
func CreateXjAgentTaskWithActiveLimit(t *XjAgentTask, limit int) (bool, error) {
	if t == nil {
		return false, errors.New("任务信息无效")
	}
	if limit <= 0 {
		limit = XjAgentUserMaxActiveTasks(t.UserId)
	}
	xjAgentActiveCreateMu.Lock()
	defer xjAgentActiveCreateMu.Unlock()
	created := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := xjAgentLockUserRowTx(tx, t.UserId); err != nil {
			return err
		}
		if err := CheckXjAgentDailyTaskLimitTx(tx, t); err != nil {
			return err
		}
		var n int64
		if err := tx.Model(&XjAgentTask{}).
			Where("user_id = ? AND status IN ?", t.UserId, []string{"queued", "running", "waiting_approval"}).
			Count(&n).Error; err != nil {
			return err
		}
		if limit >= 0 && n >= int64(limit) {
			return nil
		}
		if err := tx.Create(t).Error; err != nil {
			return err
		}
		created = true
		return nil
	})
	return created, err
}

// CreateXjAgentTaskIfNoActive 保留兼容入口：按当前每用户活跃上限创建任务。
func CreateXjAgentTaskIfNoActive(t *XjAgentTask) (bool, error) {
	return CreateXjAgentTaskWithActiveLimit(t, 0)
}

// UpdateXjAgentTaskIfStatusWithActiveLimit 在数据库事务内检查其他活跃任务数并更新任务状态，
// 避免同一用户并发提交多个 followup 绕过每用户活跃任务上限。
// 返回 updated=false, limitHit=true 表示已达活跃上限。
func UpdateXjAgentTaskIfStatusWithActiveLimit(id, userId int, statuses []string, fields map[string]any, limit int) (updated bool, limitHit bool, err error) {
	return updateXjAgentTaskIfStatusWithActiveLimitDB(id, userId, statuses, fields, limit, false)
}

func updateXjAgentTaskIfStatusWithActiveLimitDB(id, userId int, statuses []string, fields map[string]any, limit int, anyOwner bool) (updated bool, limitHit bool, err error) {
	if limit <= 0 {
		limit = XjAgentUserMaxActiveTasks(userId)
	}
	xjAgentActiveCreateMu.Lock()
	defer xjAgentActiveCreateMu.Unlock()
	err = DB.Transaction(func(tx *gorm.DB) error {
		if err := xjAgentLockUserRowTx(tx, userId); err != nil {
			return err
		}
		var n int64
		if err := tx.Model(&XjAgentTask{}).
			Where("user_id = ? AND id <> ? AND status IN ?", userId, id, []string{"queued", "running", "waiting_approval"}).
			Count(&n).Error; err != nil {
			return err
		}
		if limit >= 0 && n >= int64(limit) {
			limitHit = true
			return nil
		}
		q := tx.Model(&XjAgentTask{}).Where("id = ? AND status IN ?", id, statuses)
		if !anyOwner {
			q = q.Where("user_id = ?", userId)
		}
		res := q.Updates(fields)
		if res.Error != nil {
			return res.Error
		}
		updated = res.RowsAffected == 1
		return nil
	})
	return updated, limitHit, err
}

// XjAgentRequeueOptions 描述把已结束任务重新入队的原子操作参数。
type XjAgentRequeueOptions struct {
	TaskId                    int
	OwnerUserId               int
	Statuses                  []string
	Fields                    map[string]any
	ActiveLimit               int
	EnforceDailyFollowupLimit bool
	TraceKind                 string
	TracePayloadJson          string
	TraceNow                  int64
	TraceDurationMs           int64
}

// RequeueXjAgentTaskWithLimits 在数据库事务内锁定任务所属用户行，依次校验任务状态、
// 每日追问/续跑配额与活跃任务上限，更新任务状态并写入本次续跑轨迹事件。
// 跨实例并发下同一用户的追问/续跑也会串行，不会突破每日额度或重复入队。
func RequeueXjAgentTaskWithLimits(opts XjAgentRequeueOptions) (updated bool, activeLimitHit bool, dailyLimitHit bool, err error) {
	if DB == nil || opts.TaskId <= 0 || opts.OwnerUserId <= 0 {
		return false, false, false, errors.New("任务信息无效")
	}
	if opts.ActiveLimit <= 0 {
		opts.ActiveLimit = XjAgentUserMaxActiveTasks(opts.OwnerUserId)
	}
	xjAgentActiveCreateMu.Lock()
	defer xjAgentActiveCreateMu.Unlock()
	err = DB.Transaction(func(tx *gorm.DB) error {
		if err := xjAgentLockUserRowTx(tx, opts.OwnerUserId); err != nil {
			return err
		}
		var task XjAgentTask
		if err := tx.Where("id = ? AND status IN ?", opts.TaskId, opts.Statuses).First(&task).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		if task.UserId != opts.OwnerUserId {
			return nil
		}
		if opts.EnforceDailyFollowupLimit {
			if err := CheckXjAgentDailyFollowupLimitTx(tx, &task); err != nil {
				if errors.Is(err, ErrXjAgentDailyTaskLimit) {
					dailyLimitHit = true
					return nil
				}
				return err
			}
		}
		var n int64
		if err := tx.Model(&XjAgentTask{}).
			Where("user_id = ? AND id <> ? AND status IN ?", opts.OwnerUserId, opts.TaskId, []string{"queued", "running", "waiting_approval"}).
			Count(&n).Error; err != nil {
			return err
		}
		if opts.ActiveLimit >= 0 && n >= int64(opts.ActiveLimit) {
			activeLimitHit = true
			return nil
		}
		res := tx.Model(&XjAgentTask{}).
			Where("id = ? AND user_id = ? AND status IN ?", opts.TaskId, opts.OwnerUserId, opts.Statuses).
			Updates(opts.Fields)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return nil
		}
		if opts.TraceKind != "" {
			now := opts.TraceNow
			if now == 0 {
				now = time.Now().Unix()
			}
			payload := opts.TracePayloadJson
			if payload == "" {
				payload = "{}"
			}
			if err := tx.Create(&XjAgentTraceEvent{
				TaskId: opts.TaskId, Kind: opts.TraceKind, PayloadJson: payload,
				DurationMs: opts.TraceDurationMs, CreatedAt: now,
			}).Error; err != nil {
				return err
			}
		}
		updated = true
		return nil
	})
	return updated, activeLimitHit, dailyLimitHit, err
}

// CountOtherActiveXjAgentTasks 统计用户除指定任务外的活跃任务数（继续追问重新入队前检查上限）。
func CountOtherActiveXjAgentTasks(userId, excludeTaskId int) (int64, error) {
	var n int64
	err := DB.Model(&XjAgentTask{}).
		Where("user_id = ? AND id <> ? AND status IN ?", userId, excludeTaskId, []string{"queued", "running", "waiting_approval"}).
		Count(&n).Error
	return n, err
}

func GetXjAgentTask(id, userId int) (*XjAgentTask, error) {
	return getXjAgentTaskVisible(id, userId)
}

func GetXjAgentTaskById(id int) (*XjAgentTask, error) {
	var t XjAgentTask
	err := DB.Where("id = ?", id).First(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func ListXjAgentTasks(userId, limit int) ([]*XjAgentTask, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	var list []*XjAgentTask
	err := DB.Where("user_id = ?", userId).Order("id DESC").Limit(limit).Find(&list).Error
	return list, err
}

// CountActiveXjAgentTasks 统计用户正在排队或运行的任务数。
func CountActiveXjAgentTasks(userId int) (int64, error) {
	var n int64
	err := DB.Model(&XjAgentTask{}).Where("user_id = ? AND status IN ?", userId, []string{"queued", "running", "waiting_approval"}).Count(&n).Error
	return n, err
}

func CountRunningXjAgentTasks(userId int) (int64, error) {
	var n int64
	err := DB.Model(&XjAgentTask{}).Where("user_id = ? AND status = ?", userId, "running").Count(&n).Error
	return n, err
}

func CountRunningXjAgentTasksByPriority(priority int) (int64, error) {
	var n int64
	err := DB.Model(&XjAgentTask{}).Where("status = ? AND priority = ?", "running", priority).Count(&n).Error
	return n, err
}

func CountRunningXjAgentTasksByWorker(workerId string) (int64, error) {
	var n int64
	if DB == nil || strings.TrimSpace(workerId) == "" {
		return 0, nil
	}
	err := DB.Model(&XjAgentTask{}).Where("status = ? AND worker_id = ?", "running", workerId).Count(&n).Error
	return n, err
}

func CountQueuedXjAgentTasksByPriority(priority int) (int64, error) {
	var n int64
	err := DB.Model(&XjAgentTask{}).Where("status = ? AND priority = ?", "queued", priority).Count(&n).Error
	return n, err
}

// ClaimNextXjAgentTask 原子领取下一个可执行的排队任务；priority=1 付费优先，0 免费低优先级。
func ClaimNextXjAgentTask(priority int, workerId string, now, leaseUntil int64) (*XjAgentTask, error) {
	for attempt := 0; attempt < 5; attempt++ {
		var t XjAgentTask
		// P14 公平调度：同计费优先级内，先让当前运行任务更少的用户出队（防单用户占满），
		// 再按调度权重（交互 > 修复/CI > 审查/MCP > Webhook > 定时）和创建时间排序。
		runningCap := XjAgentMaxRunningPerUser(priority)
		activeCap := XjAgentEffectiveMaxActivePerUser(GetXjAgentResourcePolicy())
		// 管理员不受每用户活跃/并发配额限制（仍受全站总并发与优先级槽位约束）。
		adminBypass := ""
		if DB.Migrator().HasTable("users") && DB.Migrator().HasColumn("users", "role") {
			adminBypass = ` OR EXISTS (SELECT 1 FROM users au WHERE au.id = t.user_id AND au.role >= 10)`
		}
		var q *gorm.DB
		if DB.Migrator().HasTable(&XjAgentUserLimit{}) {
			// 每用户覆盖优先；覆盖值为 0 时回退全站默认。运行列固定来自代码，不拼接外部输入。
			runningCol := "paid_running"
			if priority == 0 {
				runningCol = "free_running"
			}
			q = DB.Raw(`SELECT t.* FROM xj_agent_tasks t
				WHERE t.status = ? AND t.priority = ?
				AND ((SELECT COUNT(*) FROM xj_agent_tasks rt WHERE rt.user_id = t.user_id AND rt.status = 'running') < COALESCE(NULLIF((SELECT `+runningCol+` FROM xj_agent_user_limits WHERE user_id = t.user_id), 0), ?)
				AND (SELECT COUNT(*) FROM xj_agent_tasks rt WHERE rt.user_id = t.user_id AND rt.status IN ('running','waiting_approval')) < COALESCE(NULLIF((SELECT max_active_tasks FROM xj_agent_user_limits WHERE user_id = t.user_id), 0), ?)`+adminBypass+`)
				ORDER BY (SELECT COUNT(*) FROM xj_agent_tasks rt WHERE rt.user_id = t.user_id AND rt.status IN ('running','waiting_approval')) ASC,
					(SELECT COUNT(*) FROM xj_agent_tasks rt WHERE rt.user_id = t.user_id AND rt.status = 'running') ASC,
					t.queue_weight DESC, t.created_at ASC, t.id ASC
				LIMIT 1`, "queued", priority, runningCap, activeCap).Scan(&t)
		} else {
			q = DB.Raw(`SELECT t.* FROM xj_agent_tasks t
				WHERE t.status = ? AND t.priority = ?
				AND ((SELECT COUNT(*) FROM xj_agent_tasks rt WHERE rt.user_id = t.user_id AND rt.status = 'running') < ?
				AND (SELECT COUNT(*) FROM xj_agent_tasks rt WHERE rt.user_id = t.user_id AND rt.status IN ('running','waiting_approval')) < ?`+adminBypass+`)
				ORDER BY (SELECT COUNT(*) FROM xj_agent_tasks rt WHERE rt.user_id = t.user_id AND rt.status IN ('running','waiting_approval')) ASC,
					(SELECT COUNT(*) FROM xj_agent_tasks rt WHERE rt.user_id = t.user_id AND rt.status = 'running') ASC,
					t.queue_weight DESC, t.created_at ASC, t.id ASC
				LIMIT 1`, "queued", priority, runningCap, activeCap).Scan(&t)
		}
		if q.Error != nil {
			return nil, q.Error
		}
		if t.Id == 0 {
			return nil, nil
		}
		updates := map[string]any{
			"status":       "running",
			"worker_id":    workerId,
			"lease_until":  leaseUntil,
			"heartbeat_at": now,
			"updated_at":   now,
			"error":        "",
		}
		if t.StartedAt == 0 {
			updates["started_at"] = now
		}
		if t.LastProgressAt == 0 {
			updates["last_progress_at"] = now
		}
		res := DB.Model(&XjAgentTask{}).Where("id = ? AND status = ?", t.Id, "queued").Updates(updates)
		if res.Error != nil {
			return nil, res.Error
		}
		if res.RowsAffected == 1 {
			t.Status = "running"
			t.WorkerId = workerId
			t.LeaseUntil = leaseUntil
			t.HeartbeatAt = now
			if t.StartedAt == 0 {
				t.StartedAt = now
			}
			if t.LastProgressAt == 0 {
				t.LastProgressAt = now
			}
			return &t, nil
		}
	}
	return nil, nil
}

// HeartbeatXjAgentTask 更新租约心跳；返回 false 表示任务已被停止/被其他 worker 接管。
func HeartbeatXjAgentTask(id int, workerId string, now, leaseUntil int64) (bool, error) {
	res := DB.Model(&XjAgentTask{}).
		Where("id = ? AND status = ? AND worker_id = ?", id, "running", workerId).
		Updates(map[string]any{"heartbeat_at": now, "lease_until": leaseUntil})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// UpdateXjAgentTaskOwned 带租约归属校验的更新，避免已被接管/停止的旧 worker 覆盖新状态。
func UpdateXjAgentTaskOwned(id int, workerId string, fields map[string]any) (bool, error) {
	res := DB.Model(&XjAgentTask{}).
		Where("id = ? AND status = ? AND worker_id = ?", id, "running", workerId).
		Updates(fields)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// RecoverExpiredXjAgentTasks 把租约过期的 running 任务放回队列（最多自动续跑一次），否则标记失败。
func RecoverExpiredXjAgentTasks(now int64) (requeued []*XjAgentTask, failed []*XjAgentTask, err error) {
	var list []*XjAgentTask
	if err = DB.Where("status = ? AND (lease_until < ? OR lease_until = 0)", "running", now).Find(&list).Error; err != nil {
		return nil, nil, err
	}
	for _, t := range list {
		if t.ResumeCount < 1 {
			res := DB.Model(&XjAgentTask{}).
				Where("id = ? AND status = ? AND (lease_until < ? OR lease_until = 0)", t.Id, "running", now).
				Updates(map[string]any{
					"status":           "queued",
					"resume_count":     gorm.Expr("resume_count + 1"),
					"worker_id":        "",
					"lease_until":      0,
					"error":            "上次执行中断，系统正在从断点续跑",
					"updated_at":       now,
					"last_progress_at": now,
				})
			if res.Error == nil && res.RowsAffected == 1 {
				requeued = append(requeued, t)
			}
		} else {
			res := DB.Model(&XjAgentTask{}).
				Where("id = ? AND status = ? AND (lease_until < ? OR lease_until = 0)", t.Id, "running", now).
				Updates(map[string]any{
					"status":      "failed",
					"error":       "任务执行中断，且自动续跑次数已用完，请重新发起",
					"finished_at": now,
					"updated_at":  now,
					"worker_id":   "",
					"lease_until": 0,
				})
			if res.Error == nil && res.RowsAffected == 1 {
				failed = append(failed, t)
			}
		}
	}
	// waiting_approval 任务超过审批时限（默认 24 小时，可用 XJ_AGENT_APPROVAL_TTL_HOURS 配置）无人审批则自动结束，释放用户唯一活跃任务名额与任务令牌。
	ttlHours := int64(24)
	if rawTTL := strings.TrimSpace(common.AgentEnv("XJ_AGENT_APPROVAL_TTL_HOURS")); rawTTL != "" {
		if v, convErr := strconv.ParseInt(rawTTL, 10, 64); convErr == nil && v >= 1 && v <= 720 {
			ttlHours = v
		}
	}
	var waiting []*XjAgentTask
	if err2 := DB.Where("status = ? AND updated_at < ?", "waiting_approval", now-ttlHours*3600).Find(&waiting).Error; err2 == nil {
		tokenIds := make([]int, 0, len(waiting))
		for _, t := range waiting {
			res := DB.Model(&XjAgentTask{}).
				Where("id = ? AND status = ?", t.Id, "waiting_approval").
				Updates(map[string]any{
					"status":                "failed",
					"error":                 "等待审批超时，任务已自动结束",
					"pending_approval_json": "",
					"finished_at":           now,
					"updated_at":            now,
					"worker_id":             "",
					"lease_until":           0,
				})
			if res.Error == nil && res.RowsAffected == 1 {
				failed = append(failed, t)
				if t.TokenId > 0 {
					tokenIds = append(tokenIds, t.TokenId)
				}
			}
		}
		if len(tokenIds) > 0 {
			_ = DB.Where("id IN ?", tokenIds).Delete(&Token{}).Error
		}
	}
	return requeued, failed, nil
}

func UpdateXjAgentTask(id int, fields map[string]any) error {
	return DB.Model(&XjAgentTask{}).Where("id = ?", id).Updates(fields).Error
}

// UpdateXjAgentTaskIfStatus 按指定状态条件更新任务，用于审批等状态机跃迁。
func UpdateXjAgentTaskIfStatus(id, userId int, statuses []string, fields map[string]any) (bool, error) {
	res := DB.Model(&XjAgentTask{}).
		Where("id = ? AND user_id = ? AND status IN ?", id, userId, statuses).
		Updates(fields)
	return res.RowsAffected == 1, res.Error
}

// UpdateXjAgentTaskIfActive 仅当任务仍处于 queued/running/waiting_approval 时更新，避免用户点「停止」时
// 与 worker 的收尾写入竞争，把已经 done/failed 的任务错误覆盖成 stopped。
func UpdateXjAgentTaskIfActive(id, userId int, fields map[string]any) (bool, error) {
	return UpdateXjAgentTaskIfStatus(id, userId, []string{"queued", "running", "waiting_approval"}, fields)
}

// MarkStaleXjAgentTasksFailed 保留函数供历史调用；现在由租约恢复机制处理，不能在新旧蓝绿实例并行时直接判失败。
func MarkStaleXjAgentTasksFailed() {
	// no-op: RecoverExpiredXjAgentTasks 负责按租约自动续跑/收尾，避免蓝绿并行时误伤仍在执行的任务。
}

// SumConsumeQuotaByTokenId 汇总某任务令牌的消费日志，避免异步令牌计数延迟导致任务费用少记。
func SumConsumeQuotaByTokenId(tokenId int) int64 {
	if tokenId <= 0 {
		return 0
	}
	var sum int64
	DB.Model(&Log{}).Where("token_id = ? AND type = ?", tokenId, LogTypeConsume).
		Select("COALESCE(SUM(quota), 0)").Scan(&sum)
	return sum
}

// ---------- 用户技能 / 子 Agent 子任务 / 跨进程任务事件 ----------

type XjAgentSkill struct {
	Id          int    `gorm:"primaryKey" json:"id"`
	UserId      int    `gorm:"index;not null" json:"user_id"`
	Name        string `gorm:"size:80;not null" json:"name"`
	Description string `gorm:"size:300" json:"description"`
	Content     string `gorm:"type:text" json:"content"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

func (XjAgentSkill) TableName() string { return "xj_agent_skills" }

func ListXjAgentSkills(userId int) ([]*XjAgentSkill, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*XjAgentSkill
	err := DB.Where("user_id = ?", userId).Order("name ASC").Find(&list).Error
	return list, err
}

func GetXjAgentSkillByName(userId int, name string) (*XjAgentSkill, error) {
	if DB == nil {
		return nil, nil
	}
	var sk XjAgentSkill
	err := DB.Where("user_id = ? AND LOWER(name) = ?", userId, strings.ToLower(strings.TrimSpace(name))).First(&sk).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &sk, nil
}

func SaveXjAgentSkill(userId int, name, description, content string) (*XjAgentSkill, error) {
	if DB == nil {
		return nil, errors.New("数据库未初始化")
	}
	now := time.Now().Unix()
	existing, err := GetXjAgentSkillByName(userId, name)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		if err := DB.Model(&XjAgentSkill{}).Where("id = ? AND user_id = ?", existing.Id, userId).Updates(map[string]any{
			"name": name, "description": description, "content": content, "updated_at": now,
		}).Error; err != nil {
			return nil, err
		}
		existing.Name, existing.Description, existing.Content, existing.UpdatedAt = name, description, content, now
		return existing, nil
	}
	sk := &XjAgentSkill{UserId: userId, Name: name, Description: description, Content: content, CreatedAt: now, UpdatedAt: now}
	if err := DB.Create(sk).Error; err != nil {
		return nil, err
	}
	return sk, nil
}

func DeleteXjAgentSkill(id, userId int) (bool, error) {
	if DB == nil {
		return false, nil
	}
	var deleted bool
	err := DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Where("id = ? AND user_id = ?", id, userId).Delete(&XjAgentSkill{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return nil
		}
		deleted = true
		return tx.Where("skill_id = ? AND user_id = ?", id, userId).Delete(&XjAgentSkillFile{}).Error
	})
	return deleted, err
}

// XjAgentSkillFile 技能包里的参考文件（文档、模板、代码片段）；load_skill 只返回正文与文件清单，
// 模型需要细节时再用 read_skill_file 按路径按需读取，避免一次性塞满上下文。
type XjAgentSkillFile struct {
	Id        int    `gorm:"primaryKey" json:"id"`
	UserId    int    `gorm:"index;not null" json:"-"`
	SkillId   int    `gorm:"index;not null;uniqueIndex:idx_xj_skill_file_path" json:"-"`
	Path      string `gorm:"size:160;not null;uniqueIndex:idx_xj_skill_file_path" json:"path"`
	Content   string `gorm:"type:text" json:"content,omitempty"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

func (XjAgentSkillFile) TableName() string { return "xj_agent_skill_files" }

func ListXjAgentSkillFiles(skillId int) ([]*XjAgentSkillFile, error) {
	if DB == nil || skillId <= 0 {
		return nil, nil
	}
	var list []*XjAgentSkillFile
	err := DB.Where("skill_id = ?", skillId).Order("path ASC").Limit(50).Find(&list).Error
	return list, err
}

// ReplaceXjAgentSkillFiles 原子替换某条技能的参考文件；files 为空时清空。
func ReplaceXjAgentSkillFiles(userId, skillId int, files []*XjAgentSkillFile) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("skill_id = ? AND user_id = ?", skillId, userId).Delete(&XjAgentSkillFile{}).Error; err != nil {
			return err
		}
		for _, f := range files {
			if f == nil {
				continue
			}
			f.UserId = userId
			f.SkillId = skillId
			if err := tx.Create(f).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

type XjPromptTemplate struct {
	Id          int    `gorm:"primaryKey" json:"id"`
	UserId      int    `gorm:"index;not null;uniqueIndex:idx_xj_prompt_user_name" json:"user_id"`
	Name        string `gorm:"size:32;not null;uniqueIndex:idx_xj_prompt_user_name" json:"name"`
	Title       string `gorm:"size:80" json:"title"`
	Description string `gorm:"size:300" json:"description"`
	Content     string `gorm:"type:text" json:"content"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

func (XjPromptTemplate) TableName() string { return "xj_prompt_templates" }

func ListXjPromptTemplates(userId int) ([]*XjPromptTemplate, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*XjPromptTemplate
	err := DB.Where("user_id = ?", userId).Order("updated_at DESC, id DESC").Find(&list).Error
	return list, err
}

func GetXjPromptTemplateById(id, userId int) (*XjPromptTemplate, error) {
	if DB == nil {
		return nil, nil
	}
	var row XjPromptTemplate
	err := DB.Where("id = ? AND user_id = ?", id, userId).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func GetXjPromptTemplateByName(userId int, name string) (*XjPromptTemplate, error) {
	if DB == nil {
		return nil, nil
	}
	var row XjPromptTemplate
	err := DB.Where("user_id = ? AND LOWER(name) = ?", userId, strings.ToLower(strings.TrimSpace(name))).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func CreateXjPromptTemplate(row *XjPromptTemplate) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(row).Error
}

func UpdateXjPromptTemplateFields(id, userId int, fields map[string]any) (bool, error) {
	if DB == nil {
		return false, nil
	}
	res := DB.Model(&XjPromptTemplate{}).Where("id = ? AND user_id = ?", id, userId).Updates(fields)
	return res.RowsAffected > 0, res.Error
}

func DeleteXjPromptTemplate(id, userId int) (bool, error) {
	if DB == nil {
		return false, nil
	}
	res := DB.Where("id = ? AND user_id = ?", id, userId).Delete(&XjPromptTemplate{})
	return res.RowsAffected == 1, res.Error
}

type XjAgentSubtask struct {
	Id            int    `gorm:"primaryKey" json:"id"`
	ParentTaskId  int    `gorm:"index;not null" json:"parent_task_id"`
	UserId        int    `gorm:"index;not null" json:"user_id"`
	Prompt        string `gorm:"type:text" json:"prompt"`
	Role          string `gorm:"size:30" json:"role"`
	Mode          string `gorm:"size:20" json:"mode"`
	Status        string `gorm:"size:20;index" json:"status"`
	Result        string `gorm:"type:text" json:"result"`
	Error         string `gorm:"type:text" json:"error"`
	StepsJson     string `gorm:"type:text" json:"-"`
	StepCount     int    `gorm:"default:0" json:"step_count"`
	Isolated      bool   `gorm:"default:false" json:"isolated"`
	Background    bool   `gorm:"default:false" json:"background"`
	Workflow      string `gorm:"size:60" json:"workflow"`
	Phase         string `gorm:"size:60" json:"phase"`
	ChangedFiles  int    `gorm:"default:0" json:"changed_files"`
	FilesJson     string `gorm:"type:text" json:"-"`
	ConflictsJson string `gorm:"type:text" json:"-"`
	DurationMs    int64  `gorm:"default:0" json:"duration_ms"`
	CreatedAt     int64  `json:"created_at"`
	FinishedAt    int64  `json:"finished_at"`
}

func (XjAgentSubtask) TableName() string { return "xj_agent_subtasks" }

func CreateXjAgentSubtask(s *XjAgentSubtask) error {
	if DB == nil {
		return nil
	}
	return DB.Create(s).Error
}

func UpdateXjAgentSubtask(id int, fields map[string]any) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Model(&XjAgentSubtask{}).Where("id = ?", id).Updates(fields).Error
}

func GetXjAgentSubtask(id int) *XjAgentSubtask {
	if DB == nil || id <= 0 {
		return nil
	}
	var sub XjAgentSubtask
	if err := DB.Where("id = ?", id).First(&sub).Error; err != nil {
		return nil
	}
	return &sub
}

func ListXjAgentSubtasks(parentTaskId int) []*XjAgentSubtask {
	if DB == nil {
		return nil
	}
	var list []*XjAgentSubtask
	_ = DB.Where("parent_task_id = ?", parentTaskId).Order("id ASC").Limit(30).Find(&list).Error
	return list
}

type XjAgentTaskEvent struct {
	Id        int64 `gorm:"primaryKey;autoIncrement" json:"id"`
	TaskId    int   `gorm:"index;not null" json:"task_id"`
	CreatedAt int64 `json:"created_at"`
}

func (XjAgentTaskEvent) TableName() string { return "xj_agent_task_events" }

// PublishXjAgentTaskEvent 持久化跨进程事件信号，供多实例 SSE 在 500ms 内感知任务变化。
func PublishXjAgentTaskEvent(taskId int) {
	if DB == nil || taskId <= 0 {
		return
	}
	now := time.Now().Unix()
	_ = DB.Create(&XjAgentTaskEvent{TaskId: taskId, CreatedAt: now}).Error
	if now%30 == 0 {
		_ = DB.Where("created_at < ?", now-86400).Delete(&XjAgentTaskEvent{}).Error
	}
}

func LatestXjAgentTaskEventId(taskId int) int64 {
	if DB == nil || taskId <= 0 {
		return 0
	}
	var maxId int64
	_ = DB.Model(&XjAgentTaskEvent{}).Where("task_id = ?", taskId).Select("COALESCE(MAX(id), 0)").Scan(&maxId).Error
	return maxId
}

// ---------- Agent 运行轨迹 Trace 与计划持久化（模块 11） ----------

type XjAgentTraceEvent struct {
	Id          int64  `gorm:"primaryKey;autoIncrement" json:"id"`
	TaskId      int    `gorm:"index;not null" json:"task_id"`
	Kind        string `gorm:"size:40;index" json:"kind"`
	PayloadJson string `gorm:"type:text" json:"-"`
	DurationMs  int64  `gorm:"default:0" json:"duration_ms"`
	CreatedAt   int64  `gorm:"index" json:"created_at"`
}

func (XjAgentTraceEvent) TableName() string { return "xj_agent_trace_events" }

func CreateXjAgentTraceEvent(e *XjAgentTraceEvent) error {
	if DB == nil || e == nil || e.TaskId <= 0 {
		return nil
	}
	return DB.Create(e).Error
}

func ListXjAgentTraceEvents(taskId int, limit int) []*XjAgentTraceEvent {
	if DB == nil || taskId <= 0 {
		return []*XjAgentTraceEvent{}
	}
	if limit <= 0 || limit > 500 {
		limit = 300
	}
	var list []*XjAgentTraceEvent
	_ = DB.Where("task_id = ?", taskId).Order("id ASC").Limit(limit).Find(&list).Error
	if list == nil {
		list = []*XjAgentTraceEvent{}
	}
	return list
}

// PruneXjAgentTraceEvents 清理 7 天前轨迹，并在单任务超过 400 条时只保留最新部分。
func PruneXjAgentTraceEvents(taskId int, now int64) {
	if DB == nil {
		return
	}
	_ = DB.Where("created_at < ?", now-7*86400).Delete(&XjAgentTraceEvent{}).Error
	if taskId <= 0 {
		return
	}
	var count int64
	if DB.Model(&XjAgentTraceEvent{}).Where("task_id = ?", taskId).Count(&count).Error == nil && count > 400 {
		var cutoff int64
		_ = DB.Model(&XjAgentTraceEvent{}).Where("task_id = ?", taskId).
			Order("id DESC").Offset(300).Limit(1).Pluck("id", &cutoff).Error
		if cutoff > 0 {
			_ = DB.Where("task_id = ? AND id < ?", taskId, cutoff).Delete(&XjAgentTraceEvent{}).Error
		}
	}
}
