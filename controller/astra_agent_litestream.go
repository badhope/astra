package controller

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/badhope/astra/common"
	"github.com/gin-gonic/gin"
)

const (
	astraLitestreamDBEnv        = "ASTRA_LITESTREAM_DB_PATH"
	astraLitestreamReplicaEnv   = "ASTRA_LITESTREAM_REPLICA_PATH"
	astraLitestreamConfigEnv    = "ASTRA_LITESTREAM_CONFIG"
	astraLitestreamServiceEnv   = "ASTRA_LITESTREAM_SERVICE"
	astraLitestreamStaleEnv     = "ASTRA_LITESTREAM_STALE_SECONDS"
	astraLitestreamDefaultDB    = "/opt/astra/one-api.db"
	astraLitestreamDefaultRep   = "/opt/astra/litestream-replica"
	astraLitestreamDefaultConf  = "/etc/astra-litestream.yml"
	astraLitestreamDefaultSvc   = "astra-litestream"
	astraLitestreamDefaultStale = 30
)

func astraLitestreamPathEnv(key, fallback string) string {
	if v := strings.TrimSpace(common.AgentEnv(key)); v != "" {
		return v
	}
	return fallback
}

func astraLitestreamStaleSeconds() int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(common.AgentEnv(astraLitestreamStaleEnv)), 10, 64)
	if err != nil || n <= 0 {
		return astraLitestreamDefaultStale
	}
	return n
}

// astraLitestreamServiceState 查询 systemd 单元状态；只读取 ActiveState，不返回环境或配置内容。
func astraLitestreamServiceState(service string) string {
	if service == "" || strings.EqualFold(service, "off") || strings.EqualFold(service, "none") {
		return "disabled"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "show", "-p", "ActiveState", "--value", service).Output()
	if err != nil {
		return "unknown"
	}
	state := strings.TrimSpace(string(out))
	if state == "" {
		return "unknown"
	}
	return state
}

// astraAgentLitestreamStatusSnapshot 读取数据库/replica 文件 mtime 与服务状态，计算复制延迟。
// 不读取配置文件内容，因此不会泄露 S3 URL 或凭据。
func astraAgentLitestreamStatusSnapshot(now time.Time) gin.H {
	dbPath := astraLitestreamPathEnv(astraLitestreamDBEnv, astraLitestreamDefaultDB)
	replicaPath := astraLitestreamPathEnv(astraLitestreamReplicaEnv, astraLitestreamDefaultRep)
	configPath := astraLitestreamPathEnv(astraLitestreamConfigEnv, astraLitestreamDefaultConf)
	service := astraLitestreamPathEnv(astraLitestreamServiceEnv, astraLitestreamDefaultSvc)
	staleSec := astraLitestreamStaleSeconds()

	res := gin.H{
		"db_path":           dbPath,
		"replica_path":      replicaPath,
		"config_path":       configPath,
		"config_exists":     false,
		"service_name":      service,
		"service_state":     astraLitestreamServiceState(service),
		"stale_after_sec":   staleSec,
		"db_exists":         false,
		"db_size":           int64(0),
		"wal_size":          int64(0),
		"replica_exists":    false,
		"replica_files":     0,
		"replica_bytes":     int64(0),
		"latest_replica_at": int64(0),
		"lag_seconds":       nil,
		"status":            "unavailable",
	}
	if fi, err := os.Stat(configPath); err == nil && fi.Mode().IsRegular() {
		res["config_exists"] = true
	}
	walSize := int64(0)
	if fi, err := os.Stat(dbPath); err == nil && fi.Mode().IsRegular() {
		res["db_exists"] = true
		res["db_size"] = fi.Size()
		if wf, werr := os.Stat(dbPath + "-wal"); werr == nil && wf.Mode().IsRegular() {
			walSize = wf.Size()
		}
	} else {
		return res
	}
	res["wal_size"] = walSize

	fi, err := os.Lstat(replicaPath)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		res["status"] = "no_replica"
		return res
	}
	res["replica_exists"] = true
	files := 0
	var total int64
	var latest time.Time
	_ = filepath.WalkDir(replicaPath, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		files++
		total += info.Size()
		if info.ModTime().After(latest) {
			latest = info.ModTime()
		}
		return nil
	})
	res["replica_files"] = files
	res["replica_bytes"] = total
	if files == 0 || latest.IsZero() {
		res["status"] = "no_replica"
		return res
	}
	lag := now.Sub(latest).Seconds()
	if lag < 0 {
		lag = 0
	}
	res["latest_replica_at"] = latest.Unix()
	res["lag_seconds"] = int64(lag)
	svcState, _ := res["service_state"].(string)
	switch {
	case lag > float64(staleSec):
		res["status"] = "stale"
	case svcState != "active" && svcState != "unknown" && svcState != "disabled":
		res["status"] = "degraded"
	default:
		res["status"] = "ok"
	}
	return res
}

// AstraAgentLitestreamStatus 返回 Litestream 复制状态（RootAuth 保护，不泄露密钥）。
func AstraAgentLitestreamStatus(c *gin.Context) {
	status := astraAgentLitestreamStatusSnapshot(time.Now())
	c.JSON(http.StatusOK, gin.H{"success": true, "data": status})
}
