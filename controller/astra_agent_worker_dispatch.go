package controller

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
)

// ---------- 调度器（独立 worker + DB 队列 + 并发限制） ----------

func StartAstraAgentWorker() {
	astraAgentWorkerOnce.Do(func() {
		_ = os.MkdirAll(astraAgentSandboxRoot, 0o711)
		_ = os.Chmod(astraAgentSandboxRoot, 0o711)
		astraAgentPrepareCacheRoot()
		host, _ := os.Hostname()
		if custom := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_WORKER_NAME")); custom != "" {
			host = custom
		}
		astraAgentWorkerID = fmt.Sprintf("%s-%d-%d", host, os.Getpid(), time.Now().UnixNano()%1000000)
		astraAgentInitExtensions()
		astraAgentHeartbeatWorker(time.Now().Unix())
		stopCh := make(chan struct{})
		doneCh := make(chan struct{})
		astraAgentLoopMu.Lock()
		astraAgentLoopStop = stopCh
		astraAgentLoopDone = doneCh
		astraAgentLoopMu.Unlock()
		go astraAgentDispatchLoop(stopCh, doneCh)
		go astraAgentResumeP7Work()
		go astraAgentStartP8Workers()
		common.SysLog("astra agent worker started: " + astraAgentWorkerID)
	})
}

// BeginAstraAgentWorkerDrain 进入 drain 状态：调度循环停止领取新任务，但继续心跳直到 Stop。
func BeginAstraAgentWorkerDrain() {
	astraAgentDraining.Store(true)
}

// astraAgentStartTrackedTask 跟踪运行中的任务 goroutine，供优雅下线等待。
func astraAgentStartTrackedTask(fn func()) {
	if fn == nil {
		return
	}
	astraAgentActiveTaskMu.Lock()
	astraAgentActiveTasks++
	astraAgentActiveTaskMu.Unlock()
	go func() {
		defer func() {
			astraAgentActiveTaskMu.Lock()
			if astraAgentActiveTasks > 0 {
				astraAgentActiveTasks--
			}
			astraAgentActiveTaskMu.Unlock()
		}()
		fn()
	}()
}

func astraAgentActiveTaskCount() int {
	astraAgentActiveTaskMu.Lock()
	defer astraAgentActiveTaskMu.Unlock()
	return astraAgentActiveTasks
}

// StopAstraAgentWorker 优雅下线：停止领取新任务，等待运行中任务直到 ctx 截止（期间继续心跳），
// 最后主动注销 Worker 记录，避免蓝绿发布/重启遗留 7 天失联 Worker 与持续告警。
func StopAstraAgentWorker(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	astraAgentDraining.Store(true)
	astraAgentLoopMu.Lock()
	stopCh, doneCh := astraAgentLoopStop, astraAgentLoopDone
	astraAgentLoopMu.Unlock()
	if stopCh == nil {
		return
	}
	astraAgentStopOnce.Do(func() {
		close(stopCh)
		if doneCh != nil {
			select {
			case <-doneCh:
			case <-ctx.Done():
				common.SysError("astra agent worker dispatch loop stop timeout")
			}
		}
		lastHB := int64(0)
		for {
			active := astraAgentActiveTaskCount()
			if active == 0 {
				common.SysLog("astra agent worker drain complete: " + astraAgentWorkerID)
				break
			}
			if ctx.Err() != nil {
				common.SysError(fmt.Sprintf("astra agent worker drain timeout with %d running task(s)", active))
				break
			}
			now := time.Now().Unix()
			if now-lastHB >= 5 {
				astraAgentHeartbeatWorker(now)
				lastHB = now
			}
			select {
			case <-ctx.Done():
			case <-time.After(200 * time.Millisecond):
			}
		}
		if astraAgentWorkerID != "" {
			if err := model.DeleteAstraAgentWorker(astraAgentWorkerID); err != nil {
				common.SysError("astra agent worker unregister failed: " + err.Error())
			} else {
				common.SysLog("astra agent worker unregistered: " + astraAgentWorkerID)
			}
		}
	})
}

func astraAgentDispatchLoop(stopCh <-chan struct{}, doneCh chan<- struct{}) {
	defer close(doneCh)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	lastHB := int64(0)
	lastPrune := int64(0)
	lastAlert := int64(0)
	lastCacheTrim := int64(0)
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			now := time.Now().Unix()
			if now-lastHB >= 5 {
				astraAgentHeartbeatWorker(now)
				lastHB = now
			}
			if now-lastPrune >= 60 {
				_ = model.PruneAstraAgentWorkers(now - astraAgentWorkerRetentionSeconds())
				lastPrune = now
			}
			if now-lastCacheTrim >= 6*3600 {
				lastCacheTrim = now
				go func() {
					if removed, err := astraAgentTrimDependencyCaches(time.Now()); err == nil && removed > 0 {
						common.SysLog(fmt.Sprintf("astra agent dependency caches trimmed: %d bytes", removed))
					}
				}()
			}
			if astraAgentDraining.Load() {
				continue
			}
			if now-lastAlert >= astraAgentAlertEvalSeconds() && astraAgentAlertEvalRunning.CompareAndSwap(false, true) {
				lastAlert = now
				go func(t int64) {
					defer astraAgentAlertEvalRunning.Store(false)
					astraAgentEvaluateQueueAlerts(t)
				}(now)
			}
			astraAgentDispatchOnce()
		}
	}
}

func astraAgentDispatchOnce() {
	now := time.Now().Unix()
	if last := astraAgentLastWorkspaceSweep.Load(); now-last >= 600 && astraAgentLastWorkspaceSweep.CompareAndSwap(last, now) {
		astraAgentSweepTerminalWorkspaces(now)
	}
	_, failed, err := model.RecoverExpiredAstraAgentTasks(now)
	if err == nil {
		for _, t := range failed {
			// 保留终态工作区 1 小时：超时/中断导致 failed 的任务仍可由用户手动断点续跑，
			// 之后由 astraAgentSweepTerminalWorkspaces 统一回收。
			astraAgentDeleteToken(t.TokenId)
		}
	}
	// 每个 Worker 每个调度 tick 最多领取 1 个任务：多实例并行时避免单个 Worker 在同一 tick
	// 抢空全局并发槽，让各在线 Worker 都能分担任务；单实例下 3 个并发槽会在约 3 秒内依次填满。
	if maxTasks := astraAgentWorkerMaxTasks(); maxTasks > 0 {
		if own, ownErr := model.CountRunningAstraAgentTasksByWorker(astraAgentWorkerID); ownErr == nil && own >= int64(maxTasks) {
			return
		}
	}
	now = time.Now().Unix()
	leaseUntil := now + astraAgentLeaseSeconds
	paidRunning, _ := model.CountRunningAstraAgentTasksByPriority(1)
	freeRunning, _ := model.CountRunningAstraAgentTasksByPriority(0)
	totalRunning := paidRunning + freeRunning
	totalLimit := int64(astraAgentTotalConcurrencyLimit())
	paidLimit := int64(astraAgentPaidConcurrencyLimit())
	freeLimit := int64(astraAgentFreeConcurrencyLimit())
	if totalRunning < totalLimit && paidRunning < paidLimit {
		if task, e := model.ClaimNextAstraAgentTask(1, astraAgentWorkerID, now, leaseUntil); e == nil && task != nil {
			taskId, userId := task.Id, task.UserId
			astraAgentStartTrackedTask(func() { astraRunAgentTask(taskId, userId, astraAgentWorkerID) })
			return
		}
	}
	paidQueued, _ := model.CountQueuedAstraAgentTasksByPriority(1)
	if paidQueued == 0 && totalRunning < totalLimit && freeRunning < freeLimit {
		if task, e := model.ClaimNextAstraAgentTask(0, astraAgentWorkerID, now, leaseUntil); e == nil && task != nil {
			taskId, userId := task.Id, task.UserId
			astraAgentStartTrackedTask(func() { astraRunAgentTask(taskId, userId, astraAgentWorkerID) })
		}
	}
}

var astraAgentLastWorkspaceSweep atomic.Int64

// astraAgentSweepTerminalWorkspaces 定时清理已结束/已删除任务遗留的工作区，避免长期占磁盘。
func astraAgentSweepTerminalWorkspaces(now int64) {
	entries, err := os.ReadDir(astraAgentSandboxRoot)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if strings.HasPrefix(e.Name(), "astra-sub-") {
			// 子 Agent 隔离工作区：正常情况下子任务结束即删除，异常退出遗留的目录 6 小时后回收。
			if info, err := e.Info(); err == nil && now-info.ModTime().Unix() >= 6*3600 {
				_ = os.RemoveAll(filepath.Join(astraAgentSandboxRoot, e.Name()))
			}
			continue
		}
		if !astraAgentWorkspaceNameRe.MatchString(e.Name()) {
			continue
		}
		var taskId int
		if _, err := fmt.Sscanf(e.Name(), "task-%d-", &taskId); err != nil || taskId <= 0 {
			continue
		}
		t, err := model.GetAstraAgentTaskById(taskId)
		if err != nil {
			continue
		}
		info, _ := e.Info()
		mod := now
		if info != nil {
			mod = info.ModTime().Unix()
		}
		shouldRemove := false
		if t == nil {
			shouldRemove = now-mod >= 3600
		} else {
			terminal := t.Status == "done" || t.Status == "failed" || t.Status == "stopped"
			if terminal && ((t.FinishedAt > 0 && now-t.FinishedAt >= 3600) || (t.FinishedAt == 0 && now-mod >= 3600)) {
				shouldRemove = true
			}
		}
		if shouldRemove {
			astraAgentRemoveWorkspace(taskId, e.Name())
		}
	}
}
