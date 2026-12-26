package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

var xjBackupNameRe = regexp.MustCompile(`^one-api-\d{8}\.db(?:\.gz\.enc)?$`)

const (
	xjBackupDir         = "/opt/astra/backups"
	xjVaultBackupDir    = "/opt/astra/infra-ops/astra/backups/daily"
	xjRestoreReportPath = "/opt/astra/backups/restore-drill.json"
)

type xjRestoreReport struct {
	OK         bool             `json:"ok"`
	CheckedAt  int64            `json:"checked_at"`
	Backup     string           `json:"backup"`
	Checks     map[string]bool  `json:"checks"`
	Counts     map[string]int64 `json:"counts"`
	DurationMs int64            `json:"duration_ms"`
	Error      string           `json:"error,omitempty"`
}

// xjLatestBackupSnapshot 同时识别本地明文快照和 infra-ops 私人仓里的加密快照。
// 每日自动备份写入 /opt/astra/infra-ops/astra/backups/daily/one-api-*.db.gz.enc；
// 旧逻辑只扫 /opt/astra/backups/*.db，导致状态页长期误报「自动备份需关注」。
func xjLatestBackupSnapshot(now time.Time, dirs []string) (float64, float64, bool) {
	var files []os.FileInfo
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if !xjBackupNameRe.MatchString(name) {
				continue
			}
			if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
				files = append(files, info)
			}
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].ModTime().After(files[j].ModTime()) })
	if len(files) == 0 {
		return -1, 0, false
	}
	ageHours := now.Sub(files[0].ModTime()).Hours()
	sizeMB := float64(files[0].Size()) / (1024 * 1024)
	return ageHours, sizeMB, ageHours <= 30
}

// XjHealth 公开只读健康状态：只暴露聚合指标，不泄露路径、密钥或内部拓扑。
func XjHealth(c *gin.Context) {
	now := time.Now()
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()

	dbOK := true
	dbStart := time.Now()
	if sqlDB, err := model.DB.DB(); err != nil {
		dbOK = false
	} else if err := sqlDB.PingContext(ctx); err != nil {
		dbOK = false
	} else {
		var one int
		if err := model.DB.WithContext(ctx).Raw("SELECT 1").Scan(&one).Error; err != nil || one != 1 {
			dbOK = false
		}
	}
	dbLatencyMs := time.Since(dbStart).Milliseconds()

	var diskTotalGB, diskFreeGB float64
	diskOK := false
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err == nil && st.Blocks > 0 {
		diskTotalGB = float64(st.Blocks) * float64(st.Bsize) / (1024 * 1024 * 1024)
		diskFreeGB = float64(st.Bavail) * float64(st.Bsize) / (1024 * 1024 * 1024)
		diskOK = true
	}
	diskUsedPct := 0.0
	if diskTotalGB > 0 {
		diskUsedPct = (diskTotalGB - diskFreeGB) / diskTotalGB * 100
	}

	backupAgeHours, backupSizeMB, backupOK := xjLatestBackupSnapshot(now, []string{xjBackupDir, xjVaultBackupDir})

	restoreOK := false
	restoreCheckedAt := int64(0)
	restoreAgeHours := -1.0
	var restoreReport xjRestoreReport
	if data, err := os.ReadFile(xjRestoreReportPath); err == nil {
		if json.Unmarshal(data, &restoreReport) == nil && restoreReport.CheckedAt > 0 {
			restoreCheckedAt = restoreReport.CheckedAt
			restoreAgeHours = now.Sub(time.Unix(restoreReport.CheckedAt, 0)).Hours()
			restoreOK = restoreReport.OK && restoreAgeHours <= 72
		}
	}

	var memTotalMB, memAvailMB uint64
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			val, _ := strconv.ParseUint(fields[1], 10, 64)
			switch fields[0] {
			case "MemTotal:":
				memTotalMB = val / 1024
			case "MemAvailable:":
				memAvailMB = val / 1024
			}
		}
	}

	var sysUptimeHours float64
	if data, err := os.ReadFile("/proc/uptime"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) > 0 {
			if sec, err := strconv.ParseFloat(fields[0], 64); err == nil {
				sysUptimeHours = sec / 3600
			}
		}
	}

	overallOK := dbOK && diskOK && diskFreeGB >= 1 && diskUsedPct < 92 && backupOK && restoreOK
	status := "operational"
	if !overallOK {
		status = "degraded"
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"status":        status,
			"time":          now.Unix(),
			"version":       common.Version,
			"uptime_hours":  sysUptimeHours,
			"database":      gin.H{"ok": dbOK, "latency_ms": dbLatencyMs},
			"disk":          gin.H{"ok": diskOK, "total_gb": diskTotalGB, "free_gb": diskFreeGB, "used_pct": diskUsedPct},
			"memory":        gin.H{"total_mb": memTotalMB, "available_mb": memAvailMB},
			"backup":        gin.H{"ok": backupOK, "age_hours": backupAgeHours, "size_mb": backupSizeMB},
			"restore_drill": gin.H{"ok": restoreOK, "checked_at": restoreCheckedAt, "age_hours": restoreAgeHours, "duration_ms": restoreReport.DurationMs, "checks": restoreReport.Checks, "counts": restoreReport.Counts},
		},
	})
}
