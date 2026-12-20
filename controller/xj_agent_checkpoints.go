package controller

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// 模块 13：对标 Codex 工作区检查点（checkpoint）、工作区 Diff 与一键回退。
// 检查点存放在任务产物目录的 .checkpoints/ 下：blobs/<sha256> 存去重文件内容，
// <id>/manifest.json 记录该检查点的路径→哈希清单；不依赖 git，也不跟随工作区符号链接。

const (
	xjAgentMaxCheckpoints       = 30
	xjAgentCheckpointMaxFiles   = 400
	xjAgentCheckpointMaxFile    = 10 * 1024 * 1024
	xjAgentCheckpointMaxTotal   = 100 * 1024 * 1024
	xjAgentCheckpointMaxDiff    = 160000
	xjAgentCheckpointMaxDiffOne = 60000
)

var xjAgentCheckpointIDRe = regexp.MustCompile(`^[0-9]{3,20}(-[0-9]{1,8}){0,2}$`)

type xjAgentCheckpointFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type xjAgentCheckpoint struct {
	Id         string                  `json:"id"`
	TaskID     int                     `json:"task_id"`
	Step       int                     `json:"step"`
	Action     string                  `json:"action"`
	Label      string                  `json:"label"`
	CreatedAt  int64                   `json:"created_at"`
	TotalBytes int64                   `json:"total_bytes"`
	Digest     string                  `json:"digest"`
	Complete   bool                    `json:"complete"`
	Files      []xjAgentCheckpointFile `json:"files"`
}

type xjAgentCheckpointSummary struct {
	Id         string `json:"id"`
	Step       int    `json:"step"`
	Action     string `json:"action"`
	Label      string `json:"label"`
	CreatedAt  int64  `json:"created_at"`
	FileCount  int    `json:"file_count"`
	TotalBytes int64  `json:"total_bytes"`
	Complete   bool   `json:"complete"`
	Digest     string `json:"digest,omitempty"`
}

func xjAgentCheckpointBaseDir(taskId int) string {
	return filepath.Join(xjAgentArtifactTaskDir(taskId), ".checkpoints")
}

func xjAgentCheckpointBlobDir(taskId int) string {
	return filepath.Join(xjAgentCheckpointBaseDir(taskId), "blobs")
}

func xjAgentCheckpointDir(taskId int, id string) string {
	return filepath.Join(xjAgentCheckpointBaseDir(taskId), id)
}

func xjAgentCheckpointValidID(id string) bool {
	return xjAgentCheckpointIDRe.MatchString(id)
}

func xjAgentCheckpointListIDs(taskId int) []string {
	entries, err := os.ReadDir(xjAgentCheckpointBaseDir(taskId))
	if err != nil {
		return nil
	}
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "blobs" || !xjAgentCheckpointValidID(e.Name()) {
			continue
		}
		ids = append(ids, e.Name())
	}
	sort.Strings(ids)
	return ids
}

func xjAgentCheckpointReadManifest(taskId int, id string) (*xjAgentCheckpoint, error) {
	if !xjAgentCheckpointValidID(id) {
		return nil, fmt.Errorf("检查点 ID 无效")
	}
	data, err := xjAgentReadArtifactFile(xjAgentCheckpointDir(taskId, id), "manifest.json")
	if err != nil {
		return nil, err
	}
	var cp xjAgentCheckpoint
	if err := json.Unmarshal(data, &cp); err != nil {
		return nil, fmt.Errorf("检查点清单损坏")
	}
	if cp.Id != id || cp.TaskID != taskId {
		return nil, fmt.Errorf("检查点清单不匹配")
	}
	return &cp, nil
}

func xjAgentCheckpointWriteManifest(taskId int, cp *xjAgentCheckpoint) error {
	dir := xjAgentCheckpointDir(taskId, cp.Id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(cp)
	if err != nil {
		return err
	}
	full := filepath.Join(dir, "manifest.json")
	tmp := full + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, full)
}

func xjAgentCheckpointStoreBlob(taskId int, sha string, data []byte) error {
	dir := xjAgentCheckpointBlobDir(taskId)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	full := filepath.Join(dir, sha)
	if st, err := os.Lstat(full); err == nil && st.Mode().IsRegular() && st.Mode()&os.ModeSymlink == 0 && st.Size() == int64(len(data)) {
		return nil
	}
	f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func xjAgentCheckpointReadBlob(taskId int, sha string) ([]byte, error) {
	if len(sha) != 64 {
		return nil, fmt.Errorf("文件哈希无效")
	}
	if _, err := hex.DecodeString(sha); err != nil {
		return nil, fmt.Errorf("文件哈希无效")
	}
	return xjAgentReadArtifactFile(xjAgentCheckpointBlobDir(taskId), sha)
}

// xjAgentCheckpointCapture 读取工作区当前普通文件清单（跳过符号链接、.mpl、.git 和 main.py）。
func xjAgentCheckpointCapture(workDir string) ([]xjAgentCheckpointFile, int64, bool, map[string][]byte, error) {
	root := filepath.Clean(workDir)
	fi, err := os.Lstat(root)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return nil, 0, false, nil, fmt.Errorf("任务工作区不存在或不安全")
	}
	files := make([]xjAgentCheckpointFile, 0, 32)
	blobs := map[string][]byte{}
	total := int64(0)
	complete := true
	var walk func(abs, rel string, depth int)
	walk = func(abs, rel string, depth int) {
		if depth > 8 {
			complete = false
			return
		}
		entries, err := os.ReadDir(abs)
		if err != nil {
			complete = false
			return
		}
		for _, ent := range entries {
			name := ent.Name()
			if rel == "" && (name == "main.py" || name == ".git") {
				continue
			}
			if name == ".mpl" || name == ".git" {
				continue
			}
			info, err := ent.Info()
			if err != nil {
				complete = false
				continue
			}
			if info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			childAbs := filepath.Join(abs, name)
			childRel := name
			if rel != "" {
				childRel = rel + "/" + name
			}
			if info.IsDir() {
				walk(childAbs, childRel, depth+1)
				continue
			}
			if !info.Mode().IsRegular() {
				continue
			}
			if len(files) >= xjAgentCheckpointMaxFiles || info.Size() > xjAgentCheckpointMaxFile || total+info.Size() > xjAgentCheckpointMaxTotal {
				complete = false
				continue
			}
			data, err := xjAgentReadArtifactFile(abs, name)
			if err != nil {
				complete = false
				continue
			}
			if int64(len(data)) > xjAgentCheckpointMaxFile || total+int64(len(data)) > xjAgentCheckpointMaxTotal {
				complete = false
				continue
			}
			sum := sha256.Sum256(data)
			files = append(files, xjAgentCheckpointFile{Path: childRel, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data))})
			blobs[childRel] = data
			total += int64(len(data))
		}
	}
	walk(root, "", 1)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, total, complete, blobs, nil
}

func xjAgentCheckpointDigest(files []xjAgentCheckpointFile) string {
	h := sha256.New()
	for _, f := range files {
		h.Write([]byte(f.Path))
		h.Write([]byte{0})
		h.Write([]byte(f.SHA256))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func xjAgentCheckpointPrune(taskId int) {
	ids := xjAgentCheckpointListIDs(taskId)
	if len(ids) <= xjAgentMaxCheckpoints {
		return
	}
	// 按创建时间从旧到新排序后删除超出部分。
	type item struct {
		id string
		at int64
	}
	items := make([]item, 0, len(ids))
	for _, id := range ids {
		cp, err := xjAgentCheckpointReadManifest(taskId, id)
		if err != nil {
			continue
		}
		items = append(items, item{id: id, at: cp.CreatedAt})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].at == items[j].at {
			return items[i].id < items[j].id
		}
		return items[i].at < items[j].at
	})
	for len(items) > xjAgentMaxCheckpoints {
		_ = os.RemoveAll(xjAgentCheckpointDir(taskId, items[0].id))
		items = items[1:]
	}
}

// xjAgentCreateCheckpoint 为当前工作区创建一个内容寻址检查点。
// dedupe=true 且与最近检查点摘要一致时返回 nil，避免只读步骤产生空检查点。
func xjAgentCreateCheckpoint(taskId int, workDir string, step int, action, label string, dedupe bool) (*xjAgentCheckpoint, error) {
	if taskId <= 0 {
		return nil, fmt.Errorf("任务 ID 无效")
	}
	files, total, complete, blobs, err := xjAgentCheckpointCapture(workDir)
	if err != nil {
		return nil, err
	}
	digest := xjAgentCheckpointDigest(files)
	if dedupe {
		if ids := xjAgentCheckpointListIDs(taskId); len(ids) > 0 {
			if last, e := xjAgentCheckpointReadManifest(taskId, ids[len(ids)-1]); e == nil && last.Digest == digest && last.Complete == complete {
				return nil, nil
			}
		}
	}
	now := time.Now().UnixMilli()
	id := fmt.Sprintf("%d-%d", now, step)
	if _, e := os.Lstat(xjAgentCheckpointDir(taskId, id)); e == nil {
		for i := 1; i < 100; i++ {
			cand := fmt.Sprintf("%d-%d-%d", now, step, i)
			if _, e := os.Lstat(xjAgentCheckpointDir(taskId, cand)); os.IsNotExist(e) {
				id = cand
				break
			}
		}
	}
	for rel, data := range blobs {
		sum := sha256.Sum256(data)
		sha := hex.EncodeToString(sum[:])
		if err := xjAgentCheckpointStoreBlob(taskId, sha, data); err != nil {
			_ = rel
			return nil, err
		}
	}
	cp := &xjAgentCheckpoint{
		Id: id, TaskID: taskId, Step: step, Action: action, Label: label,
		CreatedAt: now, TotalBytes: total, Digest: digest, Complete: complete, Files: files,
	}
	if err := xjAgentCheckpointWriteManifest(taskId, cp); err != nil {
		return nil, err
	}
	xjAgentCheckpointPrune(taskId)
	return cp, nil
}

func xjAgentCheckpointAfterStep(taskId int, workDir string, step int, action string) {
	cp, err := xjAgentCreateCheckpoint(taskId, workDir, step, action, action, true)
	if err != nil {
		common.SysError("xj agent checkpoint failed: " + err.Error())
		return
	}
	if cp == nil {
		return
	}
	xjTraceEvent(taskId, "checkpoint_created", map[string]any{
		"checkpoint_id": cp.Id, "step": step, "action": action, "files": len(cp.Files),
	}, 0)
}

func xjAgentCheckpointSummaries(taskId int) []xjAgentCheckpointSummary {
	ids := xjAgentCheckpointListIDs(taskId)
	out := make([]xjAgentCheckpointSummary, 0, len(ids))
	for _, id := range ids {
		cp, err := xjAgentCheckpointReadManifest(taskId, id)
		if err != nil {
			continue
		}
		out = append(out, xjAgentCheckpointSummary{
			Id: cp.Id, Step: cp.Step, Action: cp.Action, Label: cp.Label, CreatedAt: cp.CreatedAt,
			FileCount: len(cp.Files), TotalBytes: cp.TotalBytes, Complete: cp.Complete, Digest: cp.Digest,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt == out[j].CreatedAt {
			return out[i].Id > out[j].Id
		}
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out
}

func xjAgentCheckpointCurrentBlob(workDir, rel string) ([]byte, error) {
	data, ok, err := xjAgentReadWorkspaceRegular(workDir, rel)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, os.ErrNotExist
	}
	return data, nil
}

func xjAgentCheckpointFileMap(files []xjAgentCheckpointFile) map[string]xjAgentCheckpointFile {
	m := make(map[string]xjAgentCheckpointFile, len(files))
	for _, f := range files {
		m[f.Path] = f
	}
	return m
}

func xjAgentCheckpointText(data []byte) (string, bool) {
	if bytes.IndexByte(data, 0) >= 0 {
		return "", false
	}
	return string(data), true
}

type xjAgentCheckpointDiffFile struct {
	Path    string `json:"path"`
	Status  string `json:"status"` // added / modified / deleted
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
	OldSize int64  `json:"old_size"`
	NewSize int64  `json:"new_size"`
	Binary  bool   `json:"binary"`
	Diff    string `json:"diff"`
}

type xjAgentCheckpointDiffResult struct {
	From         string                      `json:"from"`
	To           string                      `json:"to"`
	ChangedFiles int                         `json:"changed_files"`
	Added        int                         `json:"added"`
	Deleted      int                         `json:"deleted"`
	Files        []xjAgentCheckpointDiffFile `json:"files"`
	Truncated    bool                        `json:"truncated"`
}

// xjAgentCheckpointDiff 比较旧检查点与新检查点（或当前工作区清单），返回逐文件 unified diff。
func xjAgentCheckpointDiff(taskId int, old *xjAgentCheckpoint, newFiles []xjAgentCheckpointFile, newBlob func(path string) ([]byte, error), toLabel string) (*xjAgentCheckpointDiffResult, error) {
	oldMap := xjAgentCheckpointFileMap(old.Files)
	newMap := xjAgentCheckpointFileMap(newFiles)
	paths := make([]string, 0, len(oldMap)+len(newMap))
	seen := map[string]bool{}
	for p := range oldMap {
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	for p := range newMap {
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	res := &xjAgentCheckpointDiffResult{From: old.Id, To: toLabel, Files: []xjAgentCheckpointDiffFile{}}
	totalDiffChars := 0
	for _, p := range paths {
		of, hasOld := oldMap[p]
		nf, hasNew := newMap[p]
		if hasOld && hasNew && of.SHA256 == nf.SHA256 {
			continue
		}
		status := "modified"
		if !hasOld {
			status = "added"
		} else if !hasNew {
			status = "deleted"
		}
		var oldData, newData []byte
		var err error
		if hasOld {
			oldData, err = xjAgentCheckpointReadBlob(taskId, of.SHA256)
			if err != nil {
				return nil, fmt.Errorf("检查点文件内容缺失：%s", p)
			}
		}
		if hasNew {
			newData, err = newBlob(p)
			if err != nil {
				return nil, fmt.Errorf("读取目标文件失败：%s", p)
			}
		}
		item := xjAgentCheckpointDiffFile{Path: p, Status: status}
		if hasOld {
			item.OldSize = int64(len(oldData))
		}
		if hasNew {
			item.NewSize = int64(len(newData))
		}
		oldText, oldTextOK := xjAgentCheckpointText(oldData)
		newText, newTextOK := xjAgentCheckpointText(newData)
		if !oldTextOK || !newTextOK {
			item.Binary = true
		} else {
			diff, added, deleted := xjAgentUnifiedDiff(p, oldText, newText)
			if len(diff) > xjAgentCheckpointMaxDiffOne {
				diff = diff[:xjAgentCheckpointMaxDiffOne] + "\n…（单文件 diff 过长，已截断）\n"
			}
			item.Diff = diff
			item.Added = added
			item.Deleted = deleted
			res.Added += added
			res.Deleted += deleted
			if totalDiffChars+len(diff) > xjAgentCheckpointMaxDiff {
				res.Truncated = true
			} else {
				totalDiffChars += len(diff)
			}
		}
		res.ChangedFiles++
		res.Files = append(res.Files, item)
	}
	return res, nil
}

// XjAgentCheckpoints 返回任务的检查点列表（新→旧）。
func XjAgentCheckpoints(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	task, err := model.GetXjAgentTask(id, userId)
	if err != nil || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	list := xjAgentCheckpointSummaries(task.Id)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"task_id": task.Id, "checkpoints": list}})
}

// XjAgentCheckpointDiff 返回检查点到当前工作区（或指定检查点）的工作区级 diff。
func XjAgentCheckpointDiff(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	task, err := model.GetXjAgentTask(id, userId)
	if err != nil || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	cid := c.Param("cid")
	old, err := xjAgentCheckpointReadManifest(task.Id, cid)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "检查点不存在"})
		return
	}
	against := strings.TrimSpace(c.Query("against"))
	if against == "" || against == "current" {
		ws, ok := xjAgentTaskWorkspace(task)
		if !ok {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务工作区已失效"})
			return
		}
		files, _, _, _, err := xjAgentCheckpointCapture(ws)
		if err != nil {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": err.Error()})
			return
		}
		res, err := xjAgentCheckpointDiff(task.Id, old, files, func(rel string) ([]byte, error) {
			return xjAgentCheckpointCurrentBlob(ws, rel)
		}, "current")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
		return
	}
	if !xjAgentCheckpointValidID(against) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "对比目标无效"})
		return
	}
	next, err := xjAgentCheckpointReadManifest(task.Id, against)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "对比检查点不存在"})
		return
	}
	res, err := xjAgentCheckpointDiff(task.Id, old, next.Files, func(rel string) ([]byte, error) {
		for _, f := range next.Files {
			if f.Path == rel {
				return xjAgentCheckpointReadBlob(task.Id, f.SHA256)
			}
		}
		return nil, os.ErrNotExist
	}, against)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

func xjAgentCheckpointWriteWorkspaceFile(workDir, rel string, data []byte) error {
	clean, err := xjAgentPatchCleanPath(rel)
	if err != nil {
		return err
	}
	if clean == "main.py" || strings.HasPrefix(clean, ".git/") || clean == ".git" || strings.HasPrefix(clean, ".mpl/") || clean == ".mpl" {
		return fmt.Errorf("保留路径不能从检查点恢复：%s", rel)
	}
	full, err := xjAgentEnsureWorkspaceParentDirs(workDir, clean)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if uid, gid, e := xjAgentSandboxIDs(); e == nil {
		_ = os.Chown(full, uid, gid)
	}
	return os.Chmod(full, 0o600)
}

func xjAgentCheckpointClearWorkspace(workDir string) error {
	root := filepath.Clean(workDir)
	fi, err := os.Lstat(root)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("任务工作区不存在或不安全")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, ent := range entries {
		// RemoveAll 删除符号链接本身而不会跟随链接；仍逐项确认。
		if err := os.RemoveAll(filepath.Join(root, ent.Name())); err != nil {
			return err
		}
	}
	return nil
}

// XjAgentCheckpointRestore 将任务工作区回退到指定检查点；回退前会自动创建当前快照，可再次恢复。
func XjAgentCheckpointRestore(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	task, err := model.GetXjAgentTask(id, userId)
	if err != nil || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	if !xjAgentCanWriteTask(task, userId) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能回退工作区"})
		return
	}
	if task.Status == "running" || task.Status == "waiting_approval" || task.Status == "queued" {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务正在排队或运行中，请等待结束后再回退工作区"})
		return
	}
	ws, ok := xjAgentTaskWorkspace(task)
	if !ok {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务工作区已失效"})
		return
	}
	if fi, e := os.Lstat(ws); e != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务工作区已过期或已被清理，无法回退"})
		return
	}
	cid := c.Param("cid")
	cp, err := xjAgentCheckpointReadManifest(task.Id, cid)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "检查点不存在"})
		return
	}
	// 回退前自动保存当前状态，保证可以撤销本次回退。
	_, _ = xjAgentCreateCheckpoint(task.Id, ws, task.StepCount, "restore_backup", "恢复前自动快照", true)
	if err := xjAgentCheckpointClearWorkspace(ws); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "清理工作区失败：" + err.Error()})
		return
	}
	restored := 0
	for _, f := range cp.Files {
		data, e := xjAgentCheckpointReadBlob(task.Id, f.SHA256)
		if e != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "检查点文件内容缺失：" + f.Path})
			return
		}
		if e := xjAgentCheckpointWriteWorkspaceFile(ws, f.Path, data); e != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "恢复文件失败：" + f.Path + "：" + e.Error()})
			return
		}
		restored++
	}
	// 同步产物列表：恢复后的工作区文件重新写入产物（覆盖前保留历史版本），并更新任务产物清单。
	restoredArts := []xjAgentArtifact{}
	if files, _ := xjAgentReadWorkspaceFiles(ws); len(files) > 0 {
		for _, f := range files {
			if a, e := xjAgentSaveArtifact(task.Id, f.Name, f.Data); e == nil {
				a.Step = task.StepCount
				restoredArts = append(restoredArts, a)
			}
		}
	}
	now := common.GetTimestamp()
	if ab, e := json.Marshal(restoredArts); e == nil && model.DB != nil {
		_ = model.DB.Model(&model.XjAgentTask{}).Where("id = ?", task.Id).Updates(map[string]any{
			"artifacts_json": string(ab), "updated_at": now,
		}).Error
	}
	xjAgentAuditTaskAction(c, task, "task.checkpoint_restore", "回退到检查点 "+cp.Id)
	xjTraceEvent(task.Id, "checkpoint_restored", map[string]any{
		"checkpoint_id": cp.Id, "files": restored, "step": cp.Step, "action": cp.Action,
	}, 0)
	xjAgentEventPublish(task.Id)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"checkpoint": cp, "restored_files": restored, "restored_at": now,
		"message": fmt.Sprintf("已回退到检查点 %s（恢复 %d 个文件）", cp.Id, restored),
	}})
}
