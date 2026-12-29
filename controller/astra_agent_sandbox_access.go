package controller

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/badhope/astra/pkg/egressauth"
)

const (
	astraAgentEgressSecretDefaultPath = "/etc/astra-egress-secret"
	astraAgentEgressTokenTTL          = 24 * time.Hour
	astraAgentCacheRootDefault        = "/var/lib/astra-agent-cache"
	astraAgentCacheMaxBytesDefault    = int64(4) << 30
	astraAgentCacheTrimTargetRatio    = 0.8
	astraAgentCacheTrimGraceSeconds   = 600
)

var (
	astraAgentCacheSubdirs = []string{"pip", "npm", "go-build", "go-mod", "uv", "yarn", "xdg"}
	astraAgentCacheTrimMu  sync.Mutex
)

func astraAgentEgressSecretPath() string {
	if p := strings.TrimSpace(os.Getenv("ASTRA_EGRESS_TOKEN_SECRET_FILE")); p != "" {
		return p
	}
	return astraAgentEgressSecretDefaultPath
}

func astraAgentEgressSecret() ([]byte, error) {
	raw, err := os.ReadFile(astraAgentEgressSecretPath())
	if err != nil {
		return nil, fmt.Errorf("读取沙箱出站令牌密钥失败：%w", err)
	}
	secret := []byte(strings.TrimSpace(string(raw)))
	if _, err := egressauth.NewSecret(secret); err != nil {
		return nil, fmt.Errorf("沙箱出站令牌密钥无效：%w", err)
	}
	return secret, nil
}

// astraAgentTaskAllowlist 返回任务级额外域名白名单（已规范化）。
func astraAgentTaskAllowlist(t *model.AstraAgentTask) []string {
	if t == nil || strings.TrimSpace(t.NetworkAllowlistJson) == "" {
		return nil
	}
	var raw []string
	if err := json.Unmarshal([]byte(t.NetworkAllowlistJson), &raw); err != nil {
		return nil
	}
	domains, err := egressauth.NormalizeDomains(raw)
	if err != nil {
		return nil
	}
	return domains
}

// astraAgentTaskEgressProxyURL 为携带任务级白名单的任务签发短期代理地址。
// 令牌只包含任务 ID、附加域名与过期时间，代理无需访问数据库即可校验。
func astraAgentTaskEgressProxyURL(taskId int, domains []string) (string, error) {
	if len(domains) == 0 {
		return astraAgentEgressProxyURL, nil
	}
	secret, err := astraAgentEgressSecret()
	if err != nil {
		return "", err
	}
	now := time.Now()
	tok, err := egressauth.Sign(secret, egressauth.Claims{
		TaskID:    taskId,
		Domains:   domains,
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(astraAgentEgressTokenTTL).Unix(),
	})
	if err != nil {
		return "", fmt.Errorf("签发任务网络白名单令牌失败：%w", err)
	}
	u := &url.URL{Scheme: "http", Host: "127.0.0.99:3128", User: url.UserPassword("astra-task", tok)}
	return u.String(), nil
}

func astraAgentCacheRoot() string {
	if root := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_CACHE_ROOT")); root != "" {
		return filepath.Clean(root)
	}
	return astraAgentCacheRootDefault
}

func astraAgentCacheMaxBytes() int64 {
	raw := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_CACHE_MAX_BYTES"))
	if raw == "" {
		return astraAgentCacheMaxBytesDefault
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 1<<20 || n > 64<<30 {
		return astraAgentCacheMaxBytesDefault
	}
	return n
}

// astraAgentEnsureDependencyCacheDir 为指定用户准备可写的依赖缓存目录（按用户隔离，避免跨用户缓存投毒）。
// 返回用户缓存根目录；失败时调用方应跳过缓存注入，不影响任务执行。
func astraAgentEnsureDependencyCacheDir(userId int) (string, error) {
	if userId <= 0 {
		return "", fmt.Errorf("无效的用户 ID")
	}
	uid, gid, err := astraAgentSandboxIDs()
	if err != nil {
		return "", err
	}
	root := astraAgentCacheRoot()
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	userDir := filepath.Join(root, "u"+strconv.Itoa(userId))
	for _, dir := range append([]string{userDir}, astraAgentCacheSubdirs...) {
		full := dir
		if dir != userDir {
			full = filepath.Join(userDir, dir)
		}
		if err := os.MkdirAll(full, 0o755); err != nil {
			return "", err
		}
		if err := astraAgentChown(full, uid, gid); err != nil {
			return "", err
		}
		if err := os.Chmod(full, 0o755); err != nil {
			return "", err
		}
	}
	return userDir, nil
}

func astraAgentDependencyCacheEnv(userDir string) []string {
	if strings.TrimSpace(userDir) == "" {
		return nil
	}
	return []string{
		"--setenv=PIP_CACHE_DIR=" + filepath.Join(userDir, "pip"),
		"--setenv=UV_CACHE_DIR=" + filepath.Join(userDir, "uv"),
		"--setenv=npm_config_cache=" + filepath.Join(userDir, "npm"),
		"--setenv=NPM_CONFIG_CACHE=" + filepath.Join(userDir, "npm"),
		"--setenv=YARN_CACHE_FOLDER=" + filepath.Join(userDir, "yarn"),
		"--setenv=GOMODCACHE=" + filepath.Join(userDir, "go-mod"),
		"--setenv=GOCACHE=" + filepath.Join(userDir, "go-build"),
		"--setenv=XDG_CACHE_HOME=" + filepath.Join(userDir, "xdg"),
	}
}

func astraAgentPrepareCacheRoot() {
	root := astraAgentCacheRoot()
	if err := os.MkdirAll(root, 0o755); err != nil {
		commonLogCacheError("创建依赖缓存根目录失败：" + err.Error())
	}
}

// astraAgentTrimDependencyCaches 在缓存总量超过上限时按最久未修改优先清理普通文件。
// 仅删除普通文件、跳过符号链接与最近修改的文件，避免破坏正在进行的下载/构建。
func astraAgentTrimDependencyCaches(now time.Time) (int64, error) {
	astraAgentCacheTrimMu.Lock()
	defer astraAgentCacheTrimMu.Unlock()
	root := astraAgentCacheRoot()
	fi, err := os.Lstat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return 0, fmt.Errorf("依赖缓存根目录异常")
	}
	type cacheFile struct {
		path string
		size int64
		mod  time.Time
	}
	var files []cacheFile
	var total int64
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if path == root {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		total += info.Size()
		files = append(files, cacheFile{path: path, size: info.Size(), mod: info.ModTime()})
		return nil
	})
	if err != nil {
		return 0, err
	}
	limit := astraAgentCacheMaxBytes()
	if total <= limit {
		return 0, nil
	}
	target := int64(float64(limit) * astraAgentCacheTrimTargetRatio)
	sort.Slice(files, func(i, j int) bool {
		if files[i].mod.Equal(files[j].mod) {
			return files[i].path < files[j].path
		}
		return files[i].mod.Before(files[j].mod)
	})
	var removed int64
	for _, f := range files {
		if total <= target {
			break
		}
		if now.Sub(f.mod) < astraAgentCacheTrimGraceSeconds*time.Second {
			continue
		}
		if err := os.Remove(f.path); err == nil || os.IsNotExist(err) {
			total -= f.size
			removed += f.size
		}
	}
	return removed, nil
}

var astraAgentCacheLogOnce sync.Once

func commonLogCacheError(msg string) {
	astraAgentCacheLogOnce.Do(func() {
		fmt.Fprintln(os.Stderr, "[astra-agent-cache] "+msg)
	})
}
