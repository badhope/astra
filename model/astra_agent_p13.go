package model

import "time"

// AstraAgentQueueStats 任务队列与 Worker 概况（全局聚合 + 当前用户活跃任务数）。
type AstraAgentQueueStats struct {
	ActiveTotal      int64 `json:"active_total"`
	Queued           int64 `json:"queued"`
	Running          int64 `json:"running"`
	WaitingApproval  int64 `json:"waiting_approval"`
	ActiveUsers      int64 `json:"active_users"`
	ActiveProjects   int64 `json:"active_projects"`
	RunningWorkers   int64 `json:"running_workers"`
	StaleLeases      int64 `json:"stale_leases"`
	OldestQueuedAt   int64 `json:"oldest_queued_at"`
	OldestQueuedSecs int64 `json:"oldest_queued_seconds"`
	MyActiveTasks    int64 `json:"my_active_tasks"`
	MyQueued         int64 `json:"my_queued"`
	MyRunning        int64 `json:"my_running"`
	MyWaiting        int64 `json:"my_waiting_approval"`
	WorkersTotal     int64 `json:"workers_total"`
	WorkersOnline    int64 `json:"workers_online"`
	WorkersStale     int64 `json:"workers_stale"`
	ServerTime       int64 `json:"server_time"`
}

func GetAstraAgentQueueStats(userId int) (*AstraAgentQueueStats, error) {
	out := &AstraAgentQueueStats{ServerTime: time.Now().Unix()}
	if DB == nil {
		return out, nil
	}
	activeStatuses := []string{"queued", "running", "waiting_approval"}
	DB.Model(&AstraAgentTask{}).Where("status IN ?", activeStatuses).Count(&out.ActiveTotal)
	DB.Model(&AstraAgentTask{}).Where("status = ?", "queued").Count(&out.Queued)
	DB.Model(&AstraAgentTask{}).Where("status = ?", "running").Count(&out.Running)
	DB.Model(&AstraAgentTask{}).Where("status = ?", "waiting_approval").Count(&out.WaitingApproval)
	DB.Model(&AstraAgentTask{}).Where("status IN ?", activeStatuses).Distinct("user_id").Count(&out.ActiveUsers)
	DB.Model(&AstraAgentTask{}).Where("status IN ? AND project_id > 0", activeStatuses).Distinct("project_id").Count(&out.ActiveProjects)
	DB.Model(&AstraAgentTask{}).Where("status = ? AND worker_id <> ''", "running").Distinct("worker_id").Count(&out.RunningWorkers)
	now := out.ServerTime
	DB.Model(&AstraAgentTask{}).Where("status = ? AND lease_until > 0 AND lease_until < ?", "running", now).Count(&out.StaleLeases)
	var oldest struct{ MinCreated int64 }
	DB.Model(&AstraAgentTask{}).Select("MIN(created_at) AS min_created").Where("status = ?", "queued").Scan(&oldest)
	out.OldestQueuedAt = oldest.MinCreated
	if oldest.MinCreated > 0 && now > oldest.MinCreated {
		out.OldestQueuedSecs = now - oldest.MinCreated
	}
	if userId > 0 {
		DB.Model(&AstraAgentTask{}).Where("user_id = ? AND status IN ?", userId, activeStatuses).Count(&out.MyActiveTasks)
		DB.Model(&AstraAgentTask{}).Where("user_id = ? AND status = ?", userId, "queued").Count(&out.MyQueued)
		DB.Model(&AstraAgentTask{}).Where("user_id = ? AND status = ?", userId, "running").Count(&out.MyRunning)
		DB.Model(&AstraAgentTask{}).Where("user_id = ? AND status = ?", userId, "waiting_approval").Count(&out.MyWaiting)
	}
	DB.Model(&AstraAgentWorker{}).Count(&out.WorkersTotal)
	DB.Model(&AstraAgentWorker{}).Where("last_heartbeat_at >= ?", now-AstraAgentWorkerOnlineSeconds).Count(&out.WorkersOnline)
	if out.WorkersTotal > out.WorkersOnline {
		out.WorkersStale = out.WorkersTotal - out.WorkersOnline
	}
	return out, nil
}
