package model

import "strings"

// P14：Worker 心跳注册表与在线判定。Worker 进程每 5 秒心跳一次；30 秒未心跳视为离线/失联。
const AstraAgentWorkerOnlineSeconds = int64(30)

type AstraAgentWorker struct {
	WorkerId        string `gorm:"primaryKey;size:80" json:"worker_id"`
	Hostname        string `gorm:"size:160" json:"hostname"`
	Pid             int    `json:"pid"`
	StartedAt       int64  `json:"started_at"`
	LastHeartbeatAt int64  `json:"last_heartbeat_at"`
}

func (AstraAgentWorker) TableName() string { return "astra_agent_workers" }

// HeartbeatAstraAgentWorker 注册或刷新 Worker 心跳；首次写入记录启动时间，后续只续期心跳。
func HeartbeatAstraAgentWorker(workerId, hostname string, pid int, now int64) error {
	if DB == nil || workerId == "" {
		return nil
	}
	return DB.Exec(`INSERT INTO astra_agent_workers (worker_id, hostname, pid, started_at, last_heartbeat_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(worker_id) DO UPDATE SET
			hostname = excluded.hostname,
			pid = excluded.pid,
			last_heartbeat_at = excluded.last_heartbeat_at`, workerId, hostname, pid, now, now).Error
}

// PruneAstraAgentWorkers 清理超过 7 天没有再心跳的历史 Worker 记录。
func PruneAstraAgentWorkers(before int64) error {
	if DB == nil {
		return nil
	}
	return DB.Where("last_heartbeat_at < ?", before).Delete(&AstraAgentWorker{}).Error
}

// ListAstraAgentWorkers 返回 Worker 列表及在线状态（用于管理/诊断）。
func ListAstraAgentWorkers(now int64) ([]AstraAgentWorker, error) {
	if DB == nil {
		return nil, nil
	}
	var list []AstraAgentWorker
	err := DB.Model(&AstraAgentWorker{}).Order("last_heartbeat_at DESC").Find(&list).Error
	return list, err
}

// AstraAgentWorkerInfo 管理/诊断接口使用的 Worker 视图，附带在线判定与当前 running 任务数。
type AstraAgentWorkerInfo struct {
	AstraAgentWorker
	Online       bool  `json:"online"`
	RunningTasks int64 `json:"running_tasks"`
}

// ListAstraAgentWorkerInfos 返回 Worker 列表（在线优先、最近心跳在前）及负载。
func ListAstraAgentWorkerInfos(now int64) ([]AstraAgentWorkerInfo, error) {
	workers, err := ListAstraAgentWorkers(now)
	if err != nil {
		return nil, err
	}
	out := make([]AstraAgentWorkerInfo, 0, len(workers))
	for _, w := range workers {
		info := AstraAgentWorkerInfo{AstraAgentWorker: w, Online: w.LastHeartbeatAt >= now-AstraAgentWorkerOnlineSeconds}
		if DB != nil {
			DB.Model(&AstraAgentTask{}).Where("worker_id = ? AND status = ?", w.WorkerId, "running").Count(&info.RunningTasks)
		}
		out = append(out, info)
	}
	// 在线优先；同状态按最近心跳倒序
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if (out[j].Online && !out[i].Online) || (out[j].Online == out[i].Online && out[j].LastHeartbeatAt > out[i].LastHeartbeatAt) {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out, nil
}

// DeleteAstraAgentWorker 主动注销 Worker 记录（优雅下线时调用，避免留下 7 天失联记录）。
func DeleteAstraAgentWorker(workerId string) error {
	if DB == nil {
		return nil
	}
	workerId = strings.TrimSpace(workerId)
	if workerId == "" {
		return nil
	}
	return DB.Where("worker_id = ?", workerId).Delete(&AstraAgentWorker{}).Error
}
