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
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

// 模块 13：对标 Codex 工作区检查点（checkpoint）、工作区 Diff 与一键回退。
// 检查点存放在任务产物目录的 .checkpoints/ 下：blobs/<sha256> 存去重文件内容，
// <id>/manifest.json 记录该检查点的路径→哈希清单；不依赖 git，也不跟随工作区符号链接。

const (
	astraAgentMaxCheckpoints       = 30
	astraAgentCheckpointMaxFiles   = 400
	astraAgentCheckpointMaxFile    = 10 * 1024 * 1024
	astraAgentCheckpointMaxTotal   = 100 * 1024 * 1024
	astraAgentCheckpointMaxDiff    = 160000
	astraAgentCheckpointMaxDiffOne = 60000
)

var astraAgentCheckpointIDRe = regexp.MustCompile(`^[0-9]{3,20}(-[0-9]{1,8}){0,2}$`)

type astraAgentCheckpointFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type astraAgentCheckpoint struct {
	Id         string                     `json:"id"`
	TaskID     int                        `json:"task_id"`
	Step       int                        `json:"step"`
	Action     string                     `json:"action"`
	Label      string                     `json:"label"`
	CreatedAt  int64                      `json:"created_at"`
	TotalBytes int64                      `json:"total_bytes"`
	Digest     string                     `json:"digest"`
	Complete   bool                       `json:"complete"`
	Files      []astraAgentCheckpointFile `json:"files"`
}

type astraAgentCheckpointSummary struct {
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

func astraAgentCheckpointBaseDir(taskId int) string {
	return filepath.Join(astraAgentSnapshotTaskBase(taskId), ".checkpoints")
}

func astraAgentCheckpointBlobDir(taskId int) string {
	return filepath.Join(astraAgentCheckpointBaseDir(taskId), "blobs")
}

func astraAgentCheckpointDir(taskId int, id string) string {
	return filepath.Join(astraAgentCheckpointBaseDir(taskId), id)
}

func astraAgentCheckpointValidID(id string) bool {
	return astraAgentCheckpointIDRe.MatchString(id)
}

func astraAgentCheckpointListIDs(taskId int) []string {
	entries, err := os.ReadDir(astraAgentCheckpointBaseDir(taskId))
	if err != nil {
		return nil
	}
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "blobs" || !astraAgentCheckpointValidID(e.Name()) {
			continue
		}
		ids = append(ids, e.Name())
	}
	sort.Strings(ids)
	return ids
}

func astraAgentCheckpointReadManifest(taskId int, id string) (*astraAgentCheckpoint, error) {
	if !astraAgentCheckpointValidID(id) {
		return nil, fmt.Errorf("检查点 ID 无效")
	}
	data, err := astraAgentReadArtifactFile(astraAgentCheckpointDir(taskId, id), "manifest.json")
	if err != nil {
		return nil, err
	}
	var cp astraAgentCheckpoint
	if err := json.Unmarshal(data, &cp); err != nil {
		return nil, fmt.Errorf("检查点清单损坏")
	}
	if cp.Id != id || cp.TaskID != taskId {
		return nil, fmt.Errorf("检查点清单不匹配")
	}
	return &cp, nil
}

func astraAgentCheckpointWriteManifest(taskId int, cp *astraAgentCheckpoint) error {
	dir := astraAgentCheckpointDir(taskId, cp.Id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(cp)
	if err != nil {
		return err
	}
	full := filepath.Join(dir, "manifest.json")
	tmp := full + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|openNoFollow, 0o600)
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

func astraAgentCheckpointStoreBlob(taskId int, sha string, data []byte) error {
	dir := astraAgentCheckpointBlobDir(taskId)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	full := filepath.Join(dir, sha)
	if st, err := os.Lstat(full); err == nil && st.Mode().IsRegular() && st.Mode()&os.ModeSymlink == 0 && st.Size() == int64(len(data)) {
		return nil
	}
	f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|openNoFollow, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func astraAgentCheckpointReadBlob(taskId int, sha string) ([]byte, error) {
	if len(sha) != 64 {
		return nil, fmt.Errorf("文件哈希无效")
	}
	if _, err := hex.DecodeString(sha); err != nil {
		return nil, fmt.Errorf("文件哈希无效")
	}
	return astraAgentReadArtifactFile(astraAgentCheckpointBlobDir(taskId), sha)
}

// astraAgentCheckpointCapture 读取工作区当前普通文件清单（跳过符号链接、.mpl、.git 和 main.py）。
func astraAgentCheckpointCapture(workDir string) ([]astraAgentCheckpointFile, int64, bool, map[string][]byte, error) {
	root := filepath.Clean(workDir)
	fi, err := os.Lstat(root)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return nil, 0, false, nil, fmt.Errorf("任务工作区不存在或不安全")
	}
	files := make([]astraAgentCheckpointFile, 0, 32)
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
			if len(files) >= astraAgentCheckpointMaxFiles || info.Size() > astraAgentCheckpointMaxFile || total+info.Size() > astraAgentCheckpointMaxTotal {
				complete = false
				continue
			}
			data, err := astraAgentReadArtifactFile(abs, name)
			if err != nil {
				complete = false
				continue
			}
			if int64(len(data)) > astraAgentCheckpointMaxFile || total+int64(len(data)) > astraAgentCheckpointMaxTotal {
				complete = false
				continue
			}
			sum := sha256.Sum256(data)
			files = append(files, astraAgentCheckpointFile{Path: childRel, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data))})
			blobs[childRel] = data
			total += int64(len(data))
		}
	}
	walk(root, "", 1)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, total, complete, blobs, nil
}

func astraAgentCheckpointDigest(files []astraAgentCheckpointFile) string {
	h := sha256.New()
	for _, f := range files {
		h.Write([]byte(f.Path))
		h.Write([]byte{0})
		h.Write([]byte(f.SHA256))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func astraAgentCheckpointPrune(taskId int) {
	ids := astraAgentCheckpointListIDs(taskId)
	if len(ids) <= astraAgentMaxCheckpoints {
		return
	}
	// 按创建时间从旧到新排序后删除超出部分。
	type item struct {
		id string
		at int64
	}
	items := make([]item, 0, len(ids))
	for _, id := range ids {
		cp, err := astraAgentCheckpointReadManifest(taskId, id)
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
	for len(items) > astraAgentMaxCheckpoints {
		_ = os.RemoveAll(astraAgentCheckpointDir(taskId, items[0].id))
		items = items[1:]
	}
}

// astraAgentCreateCheckpoint 为当前工作区创建一个内容寻址检查点。
// dedupe=true 且与最近检查点摘要一致时返回 nil，避免只读步骤产生空检查点。
func astraAgentCreateCheckpoint(taskId int, workDir string, step int, action, label string, dedupe bool) (*astraAgentCheckpoint, error) {
	if taskId <= 0 {
		return nil, fmt.Errorf("任务 ID 无效")
	}
	files, total, complete, blobs, err := astraAgentCheckpointCapture(workDir)
	if err != nil {
		return nil, err
	}
	digest := astraAgentCheckpointDigest(files)
	if dedupe {
		if ids := astraAgentCheckpointListIDs(taskId); len(ids) > 0 {
			if last, e := astraAgentCheckpointReadManifest(taskId, ids[len(ids)-1]); e == nil && last.Digest == digest && last.Complete == complete {
				return nil, nil
			}
		}
	}
	now := time.Now().UnixMilli()
	id := fmt.Sprintf("%d-%d", now, step)
	if _, e := os.Lstat(astraAgentCheckpointDir(taskId, id)); e == nil {
		for i := 1; i < 100; i++ {
			cand := fmt.Sprintf("%d-%d-%d", now, step, i)
			if _, e := os.Lstat(astraAgentCheckpointDir(taskId, cand)); os.IsNotExist(e) {
				id = cand
				break
			}
		}
	}
	for rel, data := range blobs {
		sum := sha256.Sum256(data)
		sha := hex.EncodeToString(sum[:])
		if err := astraAgentCheckpointStoreBlob(taskId, sha, data); err != nil {
			_ = rel
			return nil, err
		}
	}
	cp := &astraAgentCheckpoint{
		Id: id, TaskID: taskId, Step: step, Action: action, Label: label,
		CreatedAt: now, TotalBytes: total, Digest: digest, Complete: complete, Files: files,
	}
	if err := astraAgentCheckpointWriteManifest(taskId, cp); err != nil {
		return nil, err
	}
	astraAgentMaybeRuntimeSnapshotAfterCheckpoint(taskId, cp.Id)
	astraAgentCheckpointPrune(taskId)
	return cp, nil
}

func astraAgentCheckpointAfterStep(taskId int, workDir string, step int, action string) {
	cp, err := astraAgentCreateCheckpoint(taskId, workDir, step, action, action, true)
	if err != nil {
		common.SysError("astra agent checkpoint failed: " + err.Error())
		return
	}
	if cp == nil {
		return
	}
	astraTraceEvent(taskId, "checkpoint_created", map[string]any{
		"checkpoint_id": cp.Id, "step": step, "action": action, "files": len(cp.Files),
	}, 0)
}

func astraAgentCheckpointSummaries(taskId int) []astraAgentCheckpointSummary {
	ids := astraAgentCheckpointListIDs(taskId)
	out := make([]astraAgentCheckpointSummary, 0, len(ids))
	for _, id := range ids {
		cp, err := astraAgentCheckpointReadManifest(taskId, id)
		if err != nil {
			continue
		}
		out = append(out, astraAgentCheckpointSummary{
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

func astraAgentCheckpointCurrentBlob(workDir, rel string) ([]byte, error) {
	data, ok, err := astraAgentReadWorkspaceRegular(workDir, rel)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, os.ErrNotExist
	}
	return data, nil
}

func astraAgentCheckpointFileMap(files []astraAgentCheckpointFile) map[string]astraAgentCheckpointFile {
	m := make(map[string]astraAgentCheckpointFile, len(files))
	for _, f := range files {
		m[f.Path] = f
	}
	return m
}

func astraAgentCheckpointText(data []byte) (string, bool) {
	if bytes.IndexByte(data, 0) >= 0 {
		return "", false
	}
	return string(data), true
}

type astraAgentCheckpointDiffFile struct {
	Path    string `json:"path"`
	Status  string `json:"status"` // added / modified / deleted
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
	OldSize int64  `json:"old_size"`
	NewSize int64  `json:"new_size"`
	Binary  bool   `json:"binary"`
	Diff    string `json:"diff"`
}

type astraAgentCheckpointDiffResult struct {
	From         string                         `json:"from"`
	To           string                         `json:"to"`
	ChangedFiles int                            `json:"changed_files"`
	Added        int                            `json:"added"`
	Deleted      int                            `json:"deleted"`
	Files        []astraAgentCheckpointDiffFile `json:"files"`
	Truncated    bool                           `json:"truncated"`
}

// astraAgentCheckpointDiff 比较旧检查点与新检查点（或当前工作区清单），返回逐文件 unified diff。
func astraAgentCheckpointDiff(taskId int, old *astraAgentCheckpoint, newFiles []astraAgentCheckpointFile, newBlob func(path string) ([]byte, error), toLabel string) (*astraAgentCheckpointDiffResult, error) {
	oldMap := astraAgentCheckpointFileMap(old.Files)
	newMap := astraAgentCheckpointFileMap(newFiles)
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
	res := &astraAgentCheckpointDiffResult{From: old.Id, To: toLabel, Files: []astraAgentCheckpointDiffFile{}}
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
			oldData, err = astraAgentCheckpointReadBlob(taskId, of.SHA256)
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
		item := astraAgentCheckpointDiffFile{Path: p, Status: status}
		if hasOld {
			item.OldSize = int64(len(oldData))
		}
		if hasNew {
			item.NewSize = int64(len(newData))
		}
		oldText, oldTextOK := astraAgentCheckpointText(oldData)
		newText, newTextOK := astraAgentCheckpointText(newData)
		if !oldTextOK || !newTextOK {
			item.Binary = true
		} else {
			diff, added, deleted := astraAgentUnifiedDiff(p, oldText, newText)
			if len(diff) > astraAgentCheckpointMaxDiffOne {
				diff = diff[:astraAgentCheckpointMaxDiffOne] + "\n…（单文件 diff 过长，已截断）\n"
			}
			item.Diff = diff
			item.Added = added
			item.Deleted = deleted
			res.Added += added
			res.Deleted += deleted
			if totalDiffChars+len(diff) > astraAgentCheckpointMaxDiff {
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

// AstraAgentCheckpoints 返回任务的检查点列表（新→旧）。
func AstraAgentCheckpoints(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	task, err := model.GetAstraAgentTask(id, userId)
	if err != nil || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	list := astraAgentCheckpointSummaries(task.Id)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"task_id": task.Id, "checkpoints": list}})
}

// AstraAgentCheckpointDiff 返回检查点到当前工作区（或指定检查点）的工作区级 diff。
func AstraAgentCheckpointDiff(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	task, err := model.GetAstraAgentTask(id, userId)
	if err != nil || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	cid := c.Param("cid")
	old, err := astraAgentCheckpointReadManifest(task.Id, cid)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "检查点不存在"})
		return
	}
	against := strings.TrimSpace(c.Query("against"))
	if against == "" || against == "current" {
		ws, ok := astraAgentTaskWorkspace(task)
		if !ok {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务工作区已失效"})
			return
		}
		files, _, _, _, err := astraAgentCheckpointCapture(ws)
		if err != nil {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": err.Error()})
			return
		}
		res, err := astraAgentCheckpointDiff(task.Id, old, files, func(rel string) ([]byte, error) {
			return astraAgentCheckpointCurrentBlob(ws, rel)
		}, "current")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
		return
	}
	if !astraAgentCheckpointValidID(against) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "对比目标无效"})
		return
	}
	next, err := astraAgentCheckpointReadManifest(task.Id, against)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "对比检查点不存在"})
		return
	}
	res, err := astraAgentCheckpointDiff(task.Id, old, next.Files, func(rel string) ([]byte, error) {
		for _, f := range next.Files {
			if f.Path == rel {
				return astraAgentCheckpointReadBlob(task.Id, f.SHA256)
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

func astraAgentCheckpointWriteWorkspaceFile(workDir, rel string, data []byte) error {
	clean, err := astraAgentPatchCleanPath(rel)
	if err != nil {
		return err
	}
	if clean == "main.py" || strings.HasPrefix(clean, ".git/") || clean == ".git" || strings.HasPrefix(clean, ".mpl/") || clean == ".mpl" {
		return fmt.Errorf("保留路径不能从检查点恢复：%s", rel)
	}
	full, err := astraAgentEnsureWorkspaceParentDirs(workDir, clean)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|openNoFollow, 0o600)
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
	if uid, gid, e := astraAgentSandboxIDs(); e == nil {
		_ = astraAgentChown(full, uid, gid)
	}
	return os.Chmod(full, 0o600)
}

func astraAgentCheckpointClearWorkspace(workDir string) error {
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

// AstraAgentCheckpointRestore 将任务工作区回退到指定检查点；回退前会自动创建当前快照，可再次恢复。
func AstraAgentCheckpointRestore(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	task, err := model.GetAstraAgentTask(id, userId)
	if err != nil || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	if !astraAgentCanWriteTask(task, userId) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能回退工作区"})
		return
	}
	if task.Status == "running" || task.Status == "waiting_approval" || task.Status == "queued" {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务正在排队或运行中，请等待结束后再回退工作区"})
		return
	}
	ws, ok := astraAgentTaskWorkspace(task)
	if !ok {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务工作区已失效"})
		return
	}
	if fi, e := os.Lstat(ws); e != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务工作区已过期或已被清理，无法回退"})
		return
	}
	cid := c.Param("cid")
	cp, err := astraAgentCheckpointReadManifest(task.Id, cid)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "检查点不存在"})
		return
	}
	// 回退前自动保存当前状态，保证可以撤销本次回退。
	_, _ = astraAgentCreateCheckpoint(task.Id, ws, task.StepCount, "restore_backup", "恢复前自动快照", true)
	if err := astraAgentCheckpointClearWorkspace(ws); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "清理工作区失败：" + err.Error()})
		return
	}
	restored := 0
	for _, f := range cp.Files {
		data, e := astraAgentCheckpointReadBlob(task.Id, f.SHA256)
		if e != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "检查点文件内容缺失：" + f.Path})
			return
		}
		if e := astraAgentCheckpointWriteWorkspaceFile(ws, f.Path, data); e != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "恢复文件失败：" + f.Path + "：" + e.Error()})
			return
		}
		restored++
	}
	// 同步产物列表：恢复后的工作区文件重新写入产物（覆盖前保留历史版本），并更新任务产物清单。
	restoredArts := []astraAgentArtifact{}
	if files, _ := astraAgentReadWorkspaceFiles(ws); len(files) > 0 {
		for _, f := range files {
			if a, e := astraAgentSaveArtifact(task.Id, f.Name, f.Data); e == nil {
				a.Step = task.StepCount
				restoredArts = append(restoredArts, a)
			}
		}
	}
	now := common.GetTimestamp()
	if ab, e := json.Marshal(restoredArts); e == nil && model.DB != nil {
		_ = model.DB.Model(&model.AstraAgentTask{}).Where("id = ?", task.Id).Updates(map[string]any{
			"artifacts_json": string(ab), "updated_at": now,
		}).Error
	}
	astraAgentAuditTaskAction(c, task, "task.checkpoint_restore", "回退到检查点 "+cp.Id)
	astraTraceEvent(task.Id, "checkpoint_restored", map[string]any{
		"checkpoint_id": cp.Id, "files": restored, "step": cp.Step, "action": cp.Action,
	}, 0)
	astraAgentEventPublish(task.Id)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"checkpoint": cp, "restored_files": restored, "restored_at": now,
		"message": fmt.Sprintf("已回退到检查点 %s（恢复 %d 个文件）", cp.Id, restored),
	}})
}
