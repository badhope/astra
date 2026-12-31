package controller

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

// 运行时快照：文件级 checkpoint 之外，提供 CRIU 进程内存快照与 Firecracker
// microVM 快照的创建、校验与恢复接口。清单存放在任务
// .checkpoints/<id>/runtime/runtime-snapshot.json；每次恢复前都会校验文件列表、
// 大小与 SHA256，路径只允许 runtime 目录下的单层普通文件，防止路径逃逸与符号链接。

const (
	astraAgentRuntimeSnapshotFileName   = "runtime-snapshot.json"
	astraAgentSnapshotMaxManifestBytes  = 2 * 1024 * 1024
	astraAgentSnapshotMaxFiles          = 512
	astraAgentSnapshotMaxFileBytes      = 512 * 1024 * 1024
	astraAgentSnapshotMaxTotalBytes     = 1024 * 1024 * 1024
	astraAgentSnapshotWorkspaceMaxFiles = 5000
	astraAgentSnapshotDumpTimeout       = 60 * time.Second
	astraAgentSnapshotRestoreTimeout    = 60 * time.Second
	astraAgentSnapshotFirecrackerEnv    = "ASTRA_AGENT_FIRECRACKER_SOCKET"
	astraAgentSnapshotBackendEnv        = "ASTRA_AGENT_MEMORY_SNAPSHOT_BACKEND"
	astraAgentSnapshotCRIUBinEnv        = "ASTRA_AGENT_CRIU_BIN"
	astraAgentSnapshotCheckpointHookEnv = "ASTRA_AGENT_CHECKPOINT_RUNTIME_SNAPSHOT"
	astraAgentSnapshotPIDEnv            = "ASTRA_AGENT_SNAPSHOT_PID"
)

var (
	errAstraRuntimeSnapshotInvalid     = errors.New("运行时快照参数无效")
	errAstraRuntimeSnapshotUnavailable = errors.New("运行时快照不可用")
	errAstraRuntimeSnapshotConflict    = errors.New("运行时快照冲突")
	errAstraRuntimeSnapshotNotFound    = errors.New("运行时快照不存在")
	// 测试可覆盖产物根目录，避免依赖 /opt/astra 写入权限；生产保持为空。
	astraAgentSnapshotRootOverride string
)

type astraAgentRuntimeSnapshotFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type astraAgentRuntimeSnapshot struct {
	ID              string                          `json:"id"`
	TaskID          int                             `json:"task_id"`
	CheckpointID    string                          `json:"checkpoint_id,omitempty"`
	Backend         string                          `json:"backend"`
	Name            string                          `json:"name,omitempty"`
	CreatedAt       int64                           `json:"created_at"`
	WorkspaceDigest string                          `json:"workspace_digest,omitempty"`
	WorkspaceFiles  int                             `json:"workspace_files,omitempty"`
	Files           []astraAgentRuntimeSnapshotFile `json:"files"`
	RestoreCommand  []string                        `json:"restore_command,omitempty"`
	RestoreStatus   string                          `json:"restore_status"`
	RestoredAt      int64                           `json:"restored_at,omitempty"`
	LastError       string                          `json:"last_error,omitempty"`
}

type astraAgentRuntimeSnapshotRequest struct {
	CheckpointID string `json:"checkpoint_id"`
	Backend      string `json:"backend"`
	PID          int    `json:"pid"`
	Name         string `json:"name"`
}

func astraAgentSnapshotTaskBase(taskId int) string {
	if astraAgentSnapshotRootOverride != "" {
		return filepath.Join(astraAgentSnapshotRootOverride, strconv.Itoa(taskId))
	}
	return astraAgentArtifactTaskDir(taskId)
}

func astraAgentRuntimeSnapshotDir(taskId int, sid string) (string, error) {
	if taskId <= 0 || !astraAgentCheckpointValidID(sid) {
		return "", fmt.Errorf("%w: 快照 ID 无效", errAstraRuntimeSnapshotInvalid)
	}
	return filepath.Join(astraAgentSnapshotTaskBase(taskId), ".checkpoints", sid, "runtime"), nil
}

func astraAgentSnapshotValidFileName(name string) bool {
	if name == "" || name == "." || name == ".." || len(name) > 255 {
		return false
	}
	if filepath.Base(name) != name || strings.ContainsAny(name, "/\\\x00") {
		return false
	}
	return name != astraAgentRuntimeSnapshotFileName
}

func astraAgentSnapshotReadLimited(path string, max int64) ([]byte, error) {
	li, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !li.Mode().IsRegular() || li.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("文件类型不安全")
	}
	if li.Size() > max {
		return nil, fmt.Errorf("文件超过大小上限")
	}
	f, err := os.OpenFile(path, os.O_RDONLY|openNoFollow, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() || fi.Size() > max {
		return nil, fmt.Errorf("文件状态不安全")
	}
	data, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("文件超过大小上限")
	}
	return data, nil
}

func astraAgentSnapshotWriteManifest(taskId int, m *astraAgentRuntimeSnapshot) error {
	if m == nil {
		return fmt.Errorf("%w: 清单为空", errAstraRuntimeSnapshotInvalid)
	}
	dir, err := astraAgentRuntimeSnapshotDir(taskId, m.ID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > astraAgentSnapshotMaxManifestBytes {
		return fmt.Errorf("%w: 清单过大", errAstraRuntimeSnapshotInvalid)
	}
	f, err := os.CreateTemp(dir, ".runtime-manifest-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp) }()
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, astraAgentRuntimeSnapshotFileName)); err != nil {
		return err
	}
	return nil
}

func astraAgentSnapshotValidateEntries(files []astraAgentRuntimeSnapshotFile) error {
	if len(files) == 0 {
		return fmt.Errorf("%w: 快照没有文件", errAstraRuntimeSnapshotInvalid)
	}
	if len(files) > astraAgentSnapshotMaxFiles {
		return fmt.Errorf("%w: 快照文件过多", errAstraRuntimeSnapshotInvalid)
	}
	seen := map[string]bool{}
	var total int64
	for _, f := range files {
		if !astraAgentSnapshotValidFileName(f.Path) || seen[f.Path] {
			return fmt.Errorf("%w: 快照文件路径非法", errAstraRuntimeSnapshotInvalid)
		}
		seen[f.Path] = true
		if f.Size < 0 || f.Size > astraAgentSnapshotMaxFileBytes {
			return fmt.Errorf("%w: 快照文件大小非法", errAstraRuntimeSnapshotInvalid)
		}
		if len(f.SHA256) != 64 {
			return fmt.Errorf("%w: 快照文件摘要非法", errAstraRuntimeSnapshotInvalid)
		}
		if _, err := hex.DecodeString(f.SHA256); err != nil {
			return fmt.Errorf("%w: 快照文件摘要非法", errAstraRuntimeSnapshotInvalid)
		}
		total += f.Size
		if total > astraAgentSnapshotMaxTotalBytes {
			return fmt.Errorf("%w: 快照总体积超过上限", errAstraRuntimeSnapshotInvalid)
		}
	}
	return nil
}

func astraAgentSnapshotReadManifest(taskId int, sid string) (*astraAgentRuntimeSnapshot, error) {
	dir, err := astraAgentRuntimeSnapshotDir(taskId, sid)
	if err != nil {
		return nil, err
	}
	data, err := astraAgentSnapshotReadLimited(filepath.Join(dir, astraAgentRuntimeSnapshotFileName), astraAgentSnapshotMaxManifestBytes)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: 快照不存在", errAstraRuntimeSnapshotNotFound)
		}
		return nil, fmt.Errorf("%w: 读取快照清单失败：%v", errAstraRuntimeSnapshotInvalid, err)
	}
	var m astraAgentRuntimeSnapshot
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("%w: 快照清单损坏", errAstraRuntimeSnapshotInvalid)
	}
	if m.ID != sid || m.TaskID != taskId {
		return nil, fmt.Errorf("%w: 快照清单与任务不匹配", errAstraRuntimeSnapshotInvalid)
	}
	if m.Backend != "criu" && m.Backend != "firecracker" {
		return nil, fmt.Errorf("%w: 未知快照后端", errAstraRuntimeSnapshotInvalid)
	}
	if err := astraAgentSnapshotValidateEntries(m.Files); err != nil {
		return nil, err
	}
	return &m, nil
}

func astraAgentSnapshotList(taskId int) ([]*astraAgentRuntimeSnapshot, error) {
	if taskId <= 0 {
		return nil, fmt.Errorf("%w: 任务 ID 无效", errAstraRuntimeSnapshotInvalid)
	}
	base := filepath.Join(astraAgentSnapshotTaskBase(taskId), ".checkpoints")
	entries, err := os.ReadDir(base)
	if err != nil {
		if os.IsNotExist(err) {
			return []*astraAgentRuntimeSnapshot{}, nil
		}
		return nil, err
	}
	out := make([]*astraAgentRuntimeSnapshot, 0)
	for _, ent := range entries {
		if !ent.IsDir() || !astraAgentCheckpointValidID(ent.Name()) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(base, ent.Name(), "runtime", astraAgentRuntimeSnapshotFileName)); err != nil {
			continue
		}
		m, err := astraAgentSnapshotReadManifest(taskId, ent.Name())
		if err != nil {
			continue
		}
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func astraAgentSnapshotNextID(taskId int) string {
	base := filepath.Join(astraAgentSnapshotTaskBase(taskId), ".checkpoints")
	maxNum := 0
	if entries, err := os.ReadDir(base); err == nil {
		for _, ent := range entries {
			name := ent.Name()
			if !ent.IsDir() || strings.ContainsAny(name, "-") {
				continue
			}
			n, err := strconv.Atoi(name)
			if err != nil || n < 0 {
				continue
			}
			if n > maxNum {
				maxNum = n
			}
		}
	}
	for n := maxNum + 1; ; n++ {
		sid := fmt.Sprintf("%03d", n)
		dir, err := astraAgentRuntimeSnapshotDir(taskId, sid)
		if err != nil {
			continue
		}
		if _, err := os.Lstat(filepath.Dir(dir)); os.IsNotExist(err) {
			return sid
		}
	}
}

func astraAgentSnapshotHashFile(path string) (int64, string, error) {
	li, err := os.Lstat(path)
	if err != nil {
		return 0, "", err
	}
	if !li.Mode().IsRegular() || li.Mode()&os.ModeSymlink != 0 {
		return 0, "", fmt.Errorf("快照文件不是普通文件")
	}
	if li.Size() > astraAgentSnapshotMaxFileBytes {
		return 0, "", fmt.Errorf("快照单文件超过大小上限")
	}
	f, err := os.OpenFile(path, os.O_RDONLY|openNoFollow, 0)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > astraAgentSnapshotMaxFileBytes {
		return 0, "", fmt.Errorf("快照文件状态不安全")
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, astraAgentSnapshotMaxFileBytes+1))
	if err != nil {
		return 0, "", err
	}
	if n > astraAgentSnapshotMaxFileBytes {
		return 0, "", fmt.Errorf("快照单文件超过大小上限")
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

func astraAgentSnapshotCollectFiles(dir string) ([]astraAgentRuntimeSnapshotFile, int64, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, err
	}
	files := make([]astraAgentRuntimeSnapshotFile, 0, len(entries))
	var total int64
	for _, ent := range entries {
		name := ent.Name()
		if name == astraAgentRuntimeSnapshotFileName || strings.HasPrefix(name, ".") {
			continue
		}
		if !astraAgentSnapshotValidFileName(name) {
			return nil, 0, fmt.Errorf("快照目录包含非法文件名")
		}
		if ent.Type()&os.ModeSymlink != 0 {
			return nil, 0, fmt.Errorf("快照目录不允许符号链接")
		}
		if ent.Type().IsRegular() == false {
			return nil, 0, fmt.Errorf("快照目录包含非普通文件")
		}
		size, sum, err := astraAgentSnapshotHashFile(filepath.Join(dir, name))
		if err != nil {
			return nil, 0, err
		}
		total += size
		if len(files)+1 > astraAgentSnapshotMaxFiles || total > astraAgentSnapshotMaxTotalBytes {
			return nil, 0, fmt.Errorf("快照超过文件数量或体积上限")
		}
		files = append(files, astraAgentRuntimeSnapshotFile{Path: name, Size: size, SHA256: sum})
	}
	if len(files) == 0 {
		return nil, 0, fmt.Errorf("快照未生成任何文件")
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, total, nil
}

func astraAgentSnapshotVerifyFiles(dir string, files []astraAgentRuntimeSnapshotFile) error {
	if err := astraAgentSnapshotValidateEntries(files); err != nil {
		return err
	}
	for _, f := range files {
		size, sum, err := astraAgentSnapshotHashFile(filepath.Join(dir, f.Path))
		if err != nil {
			return fmt.Errorf("校验快照文件 %s 失败：%w", f.Path, err)
		}
		if size != f.Size || sum != f.SHA256 {
			return fmt.Errorf("快照文件 %s 大小或 SHA256 不匹配", f.Path)
		}
	}
	return nil
}

func astraAgentSnapshotBackend(raw string) (string, error) {
	backend := strings.ToLower(strings.TrimSpace(raw))
	if backend == "" {
		backend = strings.ToLower(strings.TrimSpace(common.AgentEnv(astraAgentSnapshotBackendEnv)))
	}
	if backend == "" {
		backend = "criu"
	}
	switch backend {
	case "criu", "firecracker":
		return backend, nil
	}
	return "", fmt.Errorf("%w: 不支持的快照后端 %q", errAstraRuntimeSnapshotInvalid, backend)
}

func astraAgentSnapshotWorkspaceDigest(ws string) (string, int) {
	if strings.TrimSpace(ws) == "" {
		return "", 0
	}
	li, err := os.Lstat(ws)
	if err != nil || !li.IsDir() || li.Mode()&os.ModeSymlink != 0 {
		return "", 0
	}
	h := sha256.New()
	count := 0
	_ = filepath.WalkDir(ws, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != ws && (name == ".git" || name == "node_modules" || name == ".checkpoints" || name == ".history" || name == "dist") {
				return filepath.SkipDir
			}
			return nil
		}
		if count >= astraAgentSnapshotWorkspaceMaxFiles || d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() {
			return nil
		}
		if fi, err := d.Info(); err != nil || fi.Size() > 10*1024*1024 {
			return nil
		}
		size, sum, err := astraAgentSnapshotHashFile(path)
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(ws, path)
		if err != nil {
			return nil
		}
		fmt.Fprintf(h, "%s\t%d\t%s\n", filepath.ToSlash(rel), size, sum)
		count++
		return nil
	})
	if count == 0 {
		return "", 0
	}
	return hex.EncodeToString(h.Sum(nil)), count
}

func astraAgentCRIUBinary() (string, error) {
	bin := strings.TrimSpace(common.AgentEnv(astraAgentSnapshotCRIUBinEnv))
	if bin == "" {
		bin = "criu"
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return "", fmt.Errorf("%w: 未找到 criu 可执行文件（请安装 criu 或设置 %s）", errAstraRuntimeSnapshotUnavailable, astraAgentSnapshotCRIUBinEnv)
	}
	return path, nil
}

func astraAgentSnapshotRunCRIU(ctx context.Context, bin string, args []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	out, err := cmd.CombinedOutput()
	if len(out) > 4096 {
		out = out[len(out)-4096:]
	}
	if ctx.Err() == context.DeadlineExceeded {
		return out, fmt.Errorf("%w: criu 执行超时", errAstraRuntimeSnapshotUnavailable)
	}
	if err != nil {
		return out, fmt.Errorf("criu 执行失败：%v（%s）", err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

func astraAgentCRIUDump(ctx context.Context, pid int, dir string) ([]string, error) {
	bin, err := astraAgentCRIUBinary()
	if err != nil {
		return nil, err
	}
	args := []string{"dump", "-t", strconv.Itoa(pid), "-D", dir, "--shell-job", "--leave-running"}
	if _, err := astraAgentSnapshotRunCRIU(ctx, bin, args); err != nil {
		return nil, err
	}
	return []string{bin, "restore", "-D", dir, "--shell-job", "-d"}, nil
}

func astraAgentCRIURestore(ctx context.Context, dir string) error {
	bin, err := astraAgentCRIUBinary()
	if err != nil {
		return err
	}
	_, err = astraAgentSnapshotRunCRIU(ctx, bin, []string{"restore", "-D", dir, "--shell-job", "-d"})
	return err
}

func astraAgentFirecrackerSocket() (string, error) {
	sock := strings.TrimSpace(common.AgentEnv(astraAgentSnapshotFirecrackerEnv))
	if sock == "" {
		return "", fmt.Errorf("%w: 未配置 %s", errAstraRuntimeSnapshotUnavailable, astraAgentSnapshotFirecrackerEnv)
	}
	if strings.ContainsRune(sock, 0) || len(sock) > 200 {
		return "", fmt.Errorf("%w: Firecracker socket 路径非法", errAstraRuntimeSnapshotInvalid)
	}
	return sock, nil
}

func astraAgentFirecrackerPut(ctx context.Context, sock, apiPath string, body any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", sock)
		},
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 30 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, "http://firecracker"+apiPath, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: 连接 Firecracker API 失败：%v", errAstraRuntimeSnapshotUnavailable, err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Firecracker API %s 返回 %d：%s", apiPath, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

func astraAgentFirecrackerCreate(ctx context.Context, dir string) ([]string, error) {
	sock, err := astraAgentFirecrackerSocket()
	if err != nil {
		return nil, err
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	body := map[string]any{
		"snapshot_type": "Full",
		"snapshot_path": filepath.Join(absDir, "vmstate"),
		"mem_file_path": filepath.Join(absDir, "mem"),
	}
	if err := astraAgentFirecrackerPut(ctx, sock, "/snapshot/create", body); err != nil {
		return nil, err
	}
	return []string{"PUT", "/snapshot/load", sock}, nil
}

func astraAgentFirecrackerLoad(ctx context.Context, dir string, files []astraAgentRuntimeSnapshotFile) error {
	sock, err := astraAgentFirecrackerSocket()
	if err != nil {
		return err
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	hasState, hasMem := false, false
	for _, f := range files {
		if f.Path == "vmstate" {
			hasState = true
		}
		if f.Path == "mem" {
			hasMem = true
		}
	}
	if !hasState || !hasMem {
		return fmt.Errorf("%w: Firecracker 快照缺少 vmstate 或 mem", errAstraRuntimeSnapshotInvalid)
	}
	body := map[string]any{
		"snapshot_path": filepath.Join(absDir, "vmstate"),
		"mem_backend": map[string]any{
			"backend_path": filepath.Join(absDir, "mem"),
			"backend_type": "File",
		},
		"resume_vm": true,
	}
	return astraAgentFirecrackerPut(ctx, sock, "/snapshot/load", body)
}

func astraAgentCreateRuntimeSnapshot(taskId int, req astraAgentRuntimeSnapshotRequest) (*astraAgentRuntimeSnapshot, error) {
	if taskId <= 0 {
		return nil, fmt.Errorf("%w: 任务 ID 无效", errAstraRuntimeSnapshotInvalid)
	}
	backend, err := astraAgentSnapshotBackend(req.Backend)
	if err != nil {
		return nil, err
	}
	sid := strings.TrimSpace(req.CheckpointID)
	if sid != "" {
		if !astraAgentCheckpointValidID(sid) {
			return nil, fmt.Errorf("%w: 检查点 ID 无效", errAstraRuntimeSnapshotInvalid)
		}
		if _, err := astraAgentCheckpointReadManifest(taskId, sid); err != nil {
			return nil, fmt.Errorf("%w: 检查点不存在", errAstraRuntimeSnapshotInvalid)
		}
	} else {
		sid = astraAgentSnapshotNextID(taskId)
	}
	dir, err := astraAgentRuntimeSnapshotDir(taskId, sid)
	if err != nil {
		return nil, err
	}
	if _, err := os.Lstat(filepath.Join(dir, astraAgentRuntimeSnapshotFileName)); err == nil {
		return nil, fmt.Errorf("%w: 该检查点已有运行时快照", errAstraRuntimeSnapshotConflict)
	}
	if fi, err := os.Lstat(dir); err == nil {
		if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%w: 运行时快照目录不安全", errAstraRuntimeSnapshotInvalid)
		}
		if entries, _ := os.ReadDir(dir); len(entries) > 0 {
			return nil, fmt.Errorf("%w: 运行时快照目录已有残留文件", errAstraRuntimeSnapshotConflict)
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	cleanup := func() {
		_ = os.RemoveAll(dir)
		if strings.TrimSpace(req.CheckpointID) == "" {
			_ = os.Remove(filepath.Dir(dir))
		}
	}
	if backend == "criu" && (req.PID <= 1 || req.PID == os.Getpid()) {
		cleanup()
		return nil, fmt.Errorf("%w: CRIU 快照需要有效的目标 pid", errAstraRuntimeSnapshotInvalid)
	}
	ctx, cancel := context.WithTimeout(context.Background(), astraAgentSnapshotDumpTimeout)
	defer cancel()
	var restoreCmd []string
	switch backend {
	case "criu":
		restoreCmd, err = astraAgentCRIUDump(ctx, req.PID, dir)
	case "firecracker":
		restoreCmd, err = astraAgentFirecrackerCreate(ctx, dir)
	}
	if err != nil {
		cleanup()
		return nil, err
	}
	files, _, err := astraAgentSnapshotCollectFiles(dir)
	if err != nil {
		cleanup()
		return nil, err
	}
	if err := astraAgentSnapshotValidateEntries(files); err != nil {
		cleanup()
		return nil, err
	}
	ws, _ := astraAgentTaskWorkspaceByID(taskId)
	digest, count := astraAgentSnapshotWorkspaceDigest(ws)
	m := &astraAgentRuntimeSnapshot{
		ID: sid, TaskID: taskId, CheckpointID: strings.TrimSpace(req.CheckpointID), Backend: backend,
		Name: strings.TrimSpace(req.Name), CreatedAt: time.Now().UnixMilli(),
		WorkspaceDigest: digest, WorkspaceFiles: count, Files: files,
		RestoreCommand: restoreCmd, RestoreStatus: "created",
	}
	if len(m.Name) > 120 {
		m.Name = m.Name[:120]
	}
	if err := astraAgentSnapshotWriteManifest(taskId, m); err != nil {
		cleanup()
		return nil, err
	}
	return m, nil
}

func astraAgentTaskWorkspaceByID(taskId int) (string, bool) {
	if model.DB == nil || taskId <= 0 {
		return "", false
	}
	task, err := model.GetAstraAgentTaskById(taskId)
	if err != nil || task == nil {
		return "", false
	}
	return astraAgentTaskWorkspace(task)
}

func astraAgentRestoreRuntimeSnapshot(taskId int, sid string) (*astraAgentRuntimeSnapshot, error) {
	m, err := astraAgentSnapshotReadManifest(taskId, sid)
	if err != nil {
		return nil, err
	}
	dir, err := astraAgentRuntimeSnapshotDir(taskId, sid)
	if err != nil {
		return nil, err
	}
	if err := astraAgentSnapshotVerifyFiles(dir, m.Files); err != nil {
		m.RestoreStatus = "failed"
		m.LastError = err.Error()
		_ = astraAgentSnapshotWriteManifest(taskId, m)
		return nil, fmt.Errorf("%w: %v", errAstraRuntimeSnapshotInvalid, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), astraAgentSnapshotRestoreTimeout)
	defer cancel()
	switch m.Backend {
	case "criu":
		err = astraAgentCRIURestore(ctx, dir)
	case "firecracker":
		err = astraAgentFirecrackerLoad(ctx, dir, m.Files)
	default:
		err = fmt.Errorf("%w: 未知快照后端", errAstraRuntimeSnapshotInvalid)
	}
	if err != nil {
		m.RestoreStatus = "failed"
		m.LastError = err.Error()
		if len(m.LastError) > 1000 {
			m.LastError = m.LastError[:1000]
		}
		_ = astraAgentSnapshotWriteManifest(taskId, m)
		return nil, err
	}
	m.RestoreStatus = "restored"
	m.RestoredAt = time.Now().UnixMilli()
	m.LastError = ""
	if err := astraAgentSnapshotWriteManifest(taskId, m); err != nil {
		return nil, err
	}
	return m, nil
}

func astraAgentSnapshotEnvEnabled(key string) bool {
	v := strings.ToLower(strings.TrimSpace(common.AgentEnv(key)))
	return v == "1" || v == "true" || v == "yes" || v == "on"
}

// astraAgentMaybeRuntimeSnapshotAfterCheckpoint 在文件检查点创建后按配置联动
// 生成运行时快照；异步执行且失败只记日志，不阻塞普通文件 checkpoint。
func astraAgentMaybeRuntimeSnapshotAfterCheckpoint(taskId int, checkpointID string) {
	if !astraAgentSnapshotEnvEnabled(astraAgentSnapshotCheckpointHookEnv) {
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(common.AgentEnv(astraAgentSnapshotPIDEnv)))
	if err != nil || pid <= 1 || pid == os.Getpid() {
		return
	}
	go func() {
		if _, err := astraAgentCreateRuntimeSnapshot(taskId, astraAgentRuntimeSnapshotRequest{CheckpointID: checkpointID, PID: pid}); err != nil {
			common.SysError("astra agent runtime snapshot after checkpoint failed: " + err.Error())
		}
	}()
}

func astraAgentSnapshotHTTPError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, errAstraRuntimeSnapshotNotFound):
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": err.Error()})
	case errors.Is(err, errAstraRuntimeSnapshotInvalid):
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
	case errors.Is(err, errAstraRuntimeSnapshotConflict):
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": err.Error()})
	case errors.Is(err, errAstraRuntimeSnapshotUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
	}
}

func astraAgentSnapshotTaskFromContext(c *gin.Context) (*model.AstraAgentTask, bool) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return nil, false
	}
	task, err := model.GetAstraAgentTask(id, userId)
	if (err != nil || task == nil) && c.GetInt("role") >= common.RoleRootUser {
		task, err = model.GetAstraAgentTaskById(id)
	}
	if err != nil || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return nil, false
	}
	return task, true
}

func astraAgentSnapshotCanWrite(c *gin.Context, task *model.AstraAgentTask) bool {
	if c.GetInt("role") >= common.RoleRootUser {
		return true
	}
	return astraAgentCanWriteTask(task, c.GetInt("id"))
}

// AstraAgentRuntimeSnapshots 列出任务的运行时快照。
func AstraAgentRuntimeSnapshots(c *gin.Context) {
	task, ok := astraAgentSnapshotTaskFromContext(c)
	if !ok {
		return
	}
	list, err := astraAgentSnapshotList(task.Id)
	if err != nil {
		astraAgentSnapshotHTTPError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"task_id": task.Id, "snapshots": list}})
}

// AstraAgentCreateRuntimeSnapshot 创建 CRIU 或 Firecracker 运行时快照。
func AstraAgentCreateRuntimeSnapshot(c *gin.Context) {
	task, ok := astraAgentSnapshotTaskFromContext(c)
	if !ok {
		return
	}
	if !astraAgentSnapshotCanWrite(c, task) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "没有权限创建该任务的运行时快照"})
		return
	}
	data, err := io.ReadAll(io.LimitReader(c.Request.Body, 64*1024+1))
	if err != nil || len(data) > 64*1024 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求体过大或读取失败"})
		return
	}
	var req astraAgentRuntimeSnapshotRequest
	if len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, &req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求 JSON 无效"})
			return
		}
	}
	snap, err := astraAgentCreateRuntimeSnapshot(task.Id, req)
	if err != nil {
		astraAgentSnapshotHTTPError(c, err)
		return
	}
	astraAgentAuditTaskAction(c, task, "task.runtime_snapshot_create", "创建运行时快照 "+snap.ID+"（"+snap.Backend+"）")
	astraTraceEvent(task.Id, "runtime_snapshot_created", map[string]any{"snapshot_id": snap.ID, "backend": snap.Backend, "files": len(snap.Files)}, 0)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": snap})
}

// AstraAgentRestoreRuntimeSnapshot 恢复运行时快照（校验文件大小与 SHA256）。
func AstraAgentRestoreRuntimeSnapshot(c *gin.Context) {
	task, ok := astraAgentSnapshotTaskFromContext(c)
	if !ok {
		return
	}
	if !astraAgentSnapshotCanWrite(c, task) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "没有权限恢复该任务的运行时快照"})
		return
	}
	if task.Status == "running" || task.Status == "waiting_approval" || task.Status == "queued" {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务正在排队或运行中，请等待结束后再恢复运行时快照"})
		return
	}
	sid := c.Param("sid")
	snap, err := astraAgentRestoreRuntimeSnapshot(task.Id, sid)
	if err != nil {
		astraAgentSnapshotHTTPError(c, err)
		return
	}
	astraAgentAuditTaskAction(c, task, "task.runtime_snapshot_restore", "恢复运行时快照 "+snap.ID+"（"+snap.Backend+"）")
	astraTraceEvent(task.Id, "runtime_snapshot_restored", map[string]any{"snapshot_id": snap.ID, "backend": snap.Backend}, 0)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": snap})
}
