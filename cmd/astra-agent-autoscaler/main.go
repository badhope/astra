package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/badhope/astra/common"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type autoscalerConfig struct {
	DBPath             string
	TotalLimitFallback int
	WorkerMaxTasks     int
	MaxExtra           int
	IdleSeconds        int
	StatePath          string
	BaseUnit           string
	ExtraUnitPrefix    string
	DryRun             bool
}

type workerSnapshot struct {
	Queued         int64
	Running        int64
	TotalLimit     int
	WorkerMaxTasks int
	OnlineWorkers  int64
	RunningByExtra map[int]int64
	ActiveExtra    map[int]bool
}

type scaleAction struct {
	Action string `json:"action"`
	Index  int    `json:"index"`
}

type autoscalerState struct {
	LastBusyAt int64 `json:"last_busy_at"`
}

func envInt(name string, def, min, max int) int {
	raw := strings.TrimSpace(common.AgentEnv(name))
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < min || n > max {
		return def
	}
	return n
}

func loadConfig() autoscalerConfig {
	return autoscalerConfig{
		DBPath:             envOr("ASTRA_AGENT_AUTOSCALER_DB", "/opt/astra/one-api.db"),
		TotalLimitFallback: envInt("ASTRA_AGENT_TOTAL_CONCURRENCY", 2, 1, 16),
		WorkerMaxTasks:     envInt("ASTRA_AGENT_WORKER_MAX_TASKS", 1, 1, 16),
		MaxExtra:           envInt("ASTRA_AGENT_AUTOSCALE_MAX_EXTRA", 2, 0, 8),
		IdleSeconds:        envInt("ASTRA_AGENT_AUTOSCALE_IDLE_SECONDS", 120, 10, 3600),
		StatePath:          envOr("ASTRA_AGENT_AUTOSCALE_STATE", "/var/lib/astra-agent-autoscaler/state.json"),
		BaseUnit:           envOr("ASTRA_AGENT_AUTOSCALE_BASE_UNIT", "astra-agent-worker.service"),
		ExtraUnitPrefix:    envOr("ASTRA_AGENT_AUTOSCALE_UNIT_PREFIX", "astra-agent-worker@"),
	}
}

func envOr(name, def string) string {
	if v := strings.TrimSpace(common.AgentEnv(name)); v != "" {
		return v
	}
	return def
}

func extraUnit(prefix string, index int) string {
	return fmt.Sprintf("%s%d.service", prefix, index)
}

func parseExtraIndex(workerID, prefix string, maxExtra int) int {
	for i := 2; i <= 1+maxExtra; i++ {
		if strings.HasPrefix(workerID, fmt.Sprintf("worker-extra-%d-", i)) {
			return i
		}
	}
	_ = prefix
	return 0
}

func loadSnapshot(cfg autoscalerConfig, now int64) (workerSnapshot, error) {
	out := workerSnapshot{
		TotalLimit:     cfg.TotalLimitFallback,
		WorkerMaxTasks: cfg.WorkerMaxTasks,
		RunningByExtra: map[int]int64{},
		ActiveExtra:    map[int]bool{},
	}
	if _, err := os.Stat(cfg.DBPath); err != nil {
		return out, fmt.Errorf("数据库不存在或不可读：%w", err)
	}
	db, err := gorm.Open(sqlite.Open(cfg.DBPath+"?_pragma=busy_timeout(5000)"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return out, fmt.Errorf("打开数据库失败：%w", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		defer sqlDB.Close()
	}
	if err := db.Table("astra_agent_tasks").Where("status = ?", "queued").Count(&out.Queued).Error; err != nil {
		return out, err
	}
	if err := db.Table("astra_agent_tasks").Where("status = ?", "running").Count(&out.Running).Error; err != nil {
		return out, err
	}
	if err := db.Table("astra_agent_workers").Where("last_heartbeat_at >= ?", now-30).Count(&out.OnlineWorkers).Error; err != nil {
		return out, err
	}
	rows := make([]struct {
		WorkerId string
		N        int64
	}, 0)
	if err := db.Table("astra_agent_tasks").
		Select("worker_id, COUNT(*) AS n").
		Where("status = ? AND worker_id LIKE ?", "running", "worker-extra-%").
		Group("worker_id").Scan(&rows).Error; err != nil {
		return out, err
	}
	for _, r := range rows {
		if idx := parseExtraIndex(r.WorkerId, cfg.ExtraUnitPrefix, cfg.MaxExtra); idx > 0 {
			out.RunningByExtra[idx] += r.N
		}
	}
	for i := 2; i <= 1+cfg.MaxExtra; i++ {
		out.ActiveExtra[i] = systemctlIsActive(extraUnit(cfg.ExtraUnitPrefix, i))
	}
	out.TotalLimit = loadTotalLimit(db, cfg.TotalLimitFallback)
	return out, nil
}

func loadTotalLimit(db *gorm.DB, fallback int) int {
	var value string
	row := db.Table("options").Select("value").Where("`key` = ?", "astra_agent_resource_policy").Row()
	if err := row.Scan(&value); err == nil && strings.TrimSpace(value) != "" {
		var policy struct {
			TotalConcurrency int `json:"total_concurrency"`
		}
		if json.Unmarshal([]byte(value), &policy) == nil && policy.TotalConcurrency > 0 {
			if policy.TotalConcurrency > 16 {
				return 16
			}
			return policy.TotalConcurrency
		}
	}
	if fallback < 1 {
		return 1
	}
	return fallback
}

func systemctlIsActive(unit string) bool {
	return exec.Command("systemctl", "is-active", "--quiet", unit).Run() == nil
}

func systemctlAction(action, unit string) error {
	out, err := exec.Command("systemctl", action, unit).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s %s 失败：%v %s", action, unit, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// planScaleActions 是纯决策函数，便于测试：按队列深度与总并发上限计算需要的本地 Worker 数，
// 优先补足 extras；所有额外 Worker 空闲超过冷却时间后才缩容，且不会停止仍有运行任务的 Worker。
func planScaleActions(s workerSnapshot, activeCount int, idleFor int, idleSeconds, maxExtra int) []scaleAction {
	if maxExtra < 0 {
		maxExtra = 0
	}
	workerMax := s.WorkerMaxTasks
	if workerMax < 1 {
		workerMax = 1
	}
	totalLimit := s.TotalLimit
	if totalLimit < 1 {
		totalLimit = 1
	}
	desiredTotal := 1
	if s.Queued > 0 && s.Running < int64(totalLimit) {
		need := s.Running + s.Queued
		if need > int64(totalLimit) {
			need = int64(totalLimit)
		}
		desiredTotal = int((need + int64(workerMax) - 1) / int64(workerMax))
		if desiredTotal < 1 {
			desiredTotal = 1
		}
	}
	targetExtras := desiredTotal - int(s.OnlineWorkers)
	if targetExtras < 0 {
		targetExtras = 0
	}
	if targetExtras > maxExtra {
		targetExtras = maxExtra
	}
	actions := make([]scaleAction, 0, 4)
	// 先补足：按索引从小到大启动未运行的额外 Worker。
	if activeCount < targetExtras {
		for i := 2; i <= 1+maxExtra && activeCount < targetExtras; i++ {
			if !s.ActiveExtra[i] {
				actions = append(actions, scaleAction{Action: "start", Index: i})
				activeCount++
			}
		}
	}
	// 缩容：队列与运行任务都清空且冷静期已过，停止没有运行任务的额外 Worker。
	if s.Queued == 0 && s.Running == 0 && idleFor >= idleSeconds {
		for i := 2; i <= 1+maxExtra && activeCount > 0; i++ {
			if s.ActiveExtra[i] && s.RunningByExtra[i] == 0 {
				actions = append(actions, scaleAction{Action: "stop", Index: i})
				activeCount--
			}
		}
		return actions
	}
	// 策略下调并发或已有其他节点补位时，允许停止空闲的额外 Worker（仍尊重冷静期）。
	if activeCount > targetExtras && idleFor >= idleSeconds {
		for i := 1 + maxExtra; i >= 2 && activeCount > targetExtras; i-- {
			if s.ActiveExtra[i] && s.RunningByExtra[i] == 0 {
				actions = append(actions, scaleAction{Action: "stop", Index: i})
				activeCount--
			}
		}
	}
	return actions
}

func readState(path string) autoscalerState {
	var st autoscalerState
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &st)
	}
	return st
}

func writeState(path string, st autoscalerState) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, _ := json.Marshal(st)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func reconcile(cfg autoscalerConfig, now time.Time) (workerSnapshot, []scaleAction, error) {
	snap, err := loadSnapshot(cfg, now.Unix())
	if err != nil {
		return snap, nil, err
	}
	st := readState(cfg.StatePath)
	if st.LastBusyAt == 0 {
		st.LastBusyAt = now.Unix()
		_ = writeState(cfg.StatePath, st)
	}
	busy := snap.Queued > 0 || snap.Running > 0
	for _, n := range snap.RunningByExtra {
		if n > 0 {
			busy = true
		}
	}
	if busy {
		st.LastBusyAt = now.Unix()
		_ = writeState(cfg.StatePath, st)
	}
	idleFor := int(now.Unix() - st.LastBusyAt)
	activeCount := 0
	for _, active := range snap.ActiveExtra {
		if active {
			activeCount++
		}
	}
	actions := planScaleActions(snap, activeCount, idleFor, cfg.IdleSeconds, cfg.MaxExtra)
	if !cfg.DryRun {
		for _, a := range actions {
			unit := extraUnit(cfg.ExtraUnitPrefix, a.Index)
			if err := systemctlAction(a.Action, unit); err != nil {
				return snap, actions, err
			}
		}
	}
	return snap, actions, nil
}

func main() {
	interval := flag.Duration("interval", time.Duration(envInt("ASTRA_AGENT_AUTOSCALE_POLL_SECONDS", 2, 1, 60))*time.Second, "轮询间隔")
	once := flag.Bool("once", false, "只执行一次调度并退出")
	dryRun := flag.Bool("dry-run", false, "只打印决策，不执行 systemctl")
	flag.Parse()
	cfg := loadConfig()
	cfg.DryRun = *dryRun
	runOnce := func() {
		snap, actions, err := reconcile(cfg, time.Now())
		if err != nil {
			fmt.Fprintf(os.Stderr, "[autoscaler] error: %v\n", err)
			return
		}
		raw, _ := json.Marshal(map[string]any{
			"queued": snap.Queued, "running": snap.Running, "online_workers": snap.OnlineWorkers,
			"total_limit": snap.TotalLimit, "worker_max_tasks": snap.WorkerMaxTasks,
			"actions": actions, "dry_run": cfg.DryRun,
		})
		fmt.Printf("[autoscaler] %s\n", raw)
		if !cfg.DryRun {
			for _, a := range actions {
				fmt.Printf("[autoscaler] %s %s%d.service\n", a.Action, cfg.ExtraUnitPrefix, a.Index)
			}
		}
	}
	runOnce()
	if *once {
		return
	}
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	ticker := time.NewTicker(*interval)
	defer ticker.Stop()
	for {
		select {
		case <-sigCh:
			return
		case <-ticker.C:
			runOnce()
		}
	}
}
