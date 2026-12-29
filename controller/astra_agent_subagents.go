package controller

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/badhope/astra/model"
)

const (
	astraAgentSubagentMaxTotal       = 8
	astraAgentSubagentMaxConcurrent  = 4
	astraAgentSubagentMaxSteps       = 12
	astraAgentSubagentMaxFiles       = 400
	astraAgentSubagentMaxFileBytes   = 10 << 20
	astraAgentSubagentMaxTotalBytes  = 60 << 20
	astraAgentSubagentMaxTreeDepth   = 8
	astraAgentSubagentMaxContextRune = 4000
)

// ---------- 角色配置：对标 Codex 子 Agent 的职责分工 ----------

type astraAgentSubagentRoleSpec struct {
	Name        string
	Label       string
	DefaultMode string // read / write / ""（由 mode 参数决定）
	Prompt      string
}

var astraAgentSubagentRoles = []astraAgentSubagentRoleSpec{
	{
		Name: "general", Label: "通用",
		Prompt: "你是主 Agent 派出的通用子 Agent。请聚焦分配给你的子任务，独立完成检索、阅读或实现，并给出可核验的结论。",
	},
	{
		Name: "researcher", Label: "研究", DefaultMode: "read",
		Prompt: "你是主 Agent 派出的研究子 Agent。你只做只读研究：优先拆解关键问题，使用搜索与网页抓取交叉核验事实，必要时查看工作区已有文件。结论中标注来源链接或文件路径，明确区分已知事实与推测，信息不足时直接说明。不要写文件、不要运行代码或命令。",
	},
	{
		Name: "reviewer", Label: "审查", DefaultMode: "read",
		Prompt: "你是主 Agent 派出的审查子 Agent。你只做只读审查：先列出工作区文件与关键实现，再按严重程度（高/中/低）给出问题清单。每条问题写清 文件:行、影响、触发条件与修改建议；没有发现问题的部分也要简要说明检查范围。不要修改任何文件。",
	},
	{
		Name: "coder", Label: "实现", DefaultMode: "write",
		Prompt: "你是主 Agent 派出的实现子 Agent。你负责在给定的隔离工作区里完成代码或文件修改：先了解现有结构与项目指令，只改完成子任务必需的文件，保持风格一致。完成后说明修改了哪些文件、关键实现思路以及仍需主 Agent 注意的事项。",
	},
	{
		Name: "tester", Label: "测试", DefaultMode: "write",
		Prompt: "你是主 Agent 派出的测试子 Agent。你负责在给定的隔离工作区里编写并运行测试，覆盖正常路径、边界条件与错误输入。完成后报告：执行了什么测试、通过/失败结果、失败时的复现步骤与修复建议，以及新增或修改的测试文件。",
	},
}

func astraAgentSubagentLookupRole(raw string) (astraAgentSubagentRoleSpec, bool) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" || raw == "default" {
		return astraAgentSubagentRoles[0], true
	}
	for _, r := range astraAgentSubagentRoles {
		if r.Name == raw {
			return r, true
		}
	}
	return astraAgentSubagentRoleSpec{}, false
}

func astraAgentSubagentRoleLabel(raw string) string {
	if spec, ok := astraAgentSubagentLookupRole(raw); ok {
		return spec.Label
	}
	return "通用"
}

// astraAgentSubagentSystemPrompt 生成子 Agent 的角色与权限说明。
func astraAgentSubagentSystemPrompt(spec astraAgentSubagentRoleSpec, subMode string, isolated bool) string {
	var b strings.Builder
	b.WriteString(spec.Prompt)
	b.WriteString("\n\n通用约束：\n")
	b.WriteString("- 你不能派出新的子 Agent，也不能调用 update_plan；不要请求用户审批或与用户直接对话。\n")
	b.WriteString("- 只能使用当前模式允许的工具；工具参数不确定时先查看文件或说明信息不足，不要编造。\n")
	b.WriteString("- 完成后调用 finish，给主 Agent 一份简洁、可核验的结论：写清结论、依据（来源链接或文件路径），如果修改了文件，列出修改过的文件名。\n")
	b.WriteString("- 多用任务级共享黑板：开始前用 blackboard_read（不传 key 列出全部）查看主 Agent 或其他子 Agent 的约定与结论；完成后用 blackboard_write 以简洁 key（如 role 或任务名）写入你的结论和改动文件清单，author 写你的角色名。\n")
	switch subMode {
	case astraAgentModePlan:
		b.WriteString("\n当前为只读模式：可用 web_search、fetch_url、load_skill、read_skill_file、list_files、read_file、search_files、finish；不能写文件、不能运行代码或命令、不能修改任何数据。\n")
	case astraAgentModeEdit:
		b.WriteString("\n当前为文件编辑模式：可用 web_search、fetch_url、load_skill、read_skill_file、list_files、read_file、search_files、write_file、apply_patch、finish；不能运行代码或命令。\n")
	default:
		b.WriteString("\n当前为可写/可执行模式：可用 web_search、fetch_url、load_skill、read_skill_file、list_files、read_file、search_files、run_python、run_command、write_file、apply_patch、finish。\n")
	}
	if isolated {
		b.WriteString("你的工作区是主任务工作区启动时的隔离副本，完成后主任务会自动合并你的改动并检测冲突；请直接修改当前工作区内的文件，不要访问工作区外的路径。\n")
	} else {
		b.WriteString("你的工作区与主任务共享（只读查看）；不要尝试写入或绕过权限。\n")
	}
	return b.String()
}

// ---------- 并发与数量控制 ----------

var (
	astraAgentSubagentGateMu  sync.Mutex
	astraAgentSubagentGates   = map[int]chan struct{}{}
	astraAgentSubagentCountMu sync.Mutex
)

func astraAgentSubagentGate(taskId int) chan struct{} {
	astraAgentSubagentGateMu.Lock()
	defer astraAgentSubagentGateMu.Unlock()
	gate := astraAgentSubagentGates[taskId]
	if gate == nil {
		gate = make(chan struct{}, astraAgentSubagentMaxConcurrent)
		astraAgentSubagentGates[taskId] = gate
	}
	return gate
}

// astraAgentSubagentAcquire 限制同一主任务最多 4 个子 Agent 并发执行。
func astraAgentSubagentAcquire(ctx context.Context, taskId int) (func(), error) {
	gate := astraAgentSubagentGate(taskId)
	select {
	case gate <- struct{}{}:
		return func() { <-gate }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// astraAgentSubagentReserveRow 在创建子任务记录前检查每任务最多 8 个子任务，避免并行派发超限。
func astraAgentSubagentReserveRow(sub *model.AstraAgentSubtask) error {
	astraAgentSubagentCountMu.Lock()
	defer astraAgentSubagentCountMu.Unlock()
	if model.DB == nil {
		return nil
	}
	existing := len(model.ListAstraAgentSubtasks(sub.ParentTaskId))
	if existing >= astraAgentSubagentMaxTotal {
		return fmt.Errorf("每个任务最多派 %d 个子 Agent，当前已达上限", astraAgentSubagentMaxTotal)
	}
	return model.CreateAstraAgentSubtask(sub)
}

// ---------- 隔离工作区与安全合并 ----------

var (
	astraAgentSubagentLockMu sync.Mutex
	astraAgentSubagentLocks  = map[int]*sync.Mutex{}
)

func astraAgentSubagentWorkspaceLock(taskId int) *sync.Mutex {
	astraAgentSubagentLockMu.Lock()
	defer astraAgentSubagentLockMu.Unlock()
	mu := astraAgentSubagentLocks[taskId]
	if mu == nil {
		mu = &sync.Mutex{}
		astraAgentSubagentLocks[taskId] = mu
	}
	return mu
}

func astraAgentSubagentHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func astraAgentSubagentReadNoFollow(full string) ([]byte, error) {
	f, err := os.OpenFile(full, os.O_RDONLY|openNoFollow, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("不是普通文件")
	}
	data, err := io.ReadAll(io.LimitReader(f, astraAgentSubagentMaxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > astraAgentSubagentMaxFileBytes {
		return nil, fmt.Errorf("文件超过 %d 字节", astraAgentSubagentMaxFileBytes)
	}
	return data, nil
}

// astraAgentSubagentReadTree 读取工作区普通文件（跳过隐藏项、顶层 main.py、符号链接），带数量与体量上限。
func astraAgentSubagentReadTree(root string) (map[string][]byte, int) {
	files := map[string][]byte{}
	skipped := 0
	total := int64(0)
	root = filepath.Clean(root)
	fi, err := os.Lstat(root)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return files, 1
	}
	var walk func(abs, rel string, depth int)
	walk = func(abs, rel string, depth int) {
		if depth > astraAgentSubagentMaxTreeDepth {
			skipped++
			return
		}
		entries, err := os.ReadDir(abs)
		if err != nil {
			skipped++
			return
		}
		for _, ent := range entries {
			name := ent.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			if rel == "" && name == "main.py" {
				continue
			}
			info, err := ent.Info()
			if err != nil || info.Mode()&os.ModeSymlink != 0 {
				skipped++
				continue
			}
			childRel := name
			if rel != "" {
				childRel = rel + "/" + name
			}
			childAbs := filepath.Join(abs, name)
			if info.IsDir() {
				walk(childAbs, childRel, depth+1)
				continue
			}
			if !info.Mode().IsRegular() {
				skipped++
				continue
			}
			if len(files) >= astraAgentSubagentMaxFiles || info.Size() > astraAgentSubagentMaxFileBytes || total+info.Size() > astraAgentSubagentMaxTotalBytes {
				skipped++
				continue
			}
			data, err := astraAgentSubagentReadNoFollow(childAbs)
			if err != nil {
				skipped++
				continue
			}
			if len(files) >= astraAgentSubagentMaxFiles || total+int64(len(data)) > astraAgentSubagentMaxTotalBytes {
				skipped++
				continue
			}
			files[childRel] = data
			total += int64(len(data))
		}
	}
	walk(root, "", 1)
	return files, skipped
}

func astraAgentSubagentSortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// astraAgentSubagentCopyWorkspace 把主工作区复制到隔离目录，并返回“路径 → 基线哈希”清单。
func astraAgentSubagentCopyWorkspace(parent, shadow string) (map[string]string, int, error) {
	pfi, err := os.Lstat(parent)
	if err != nil || !pfi.IsDir() || pfi.Mode()&os.ModeSymlink != 0 {
		return nil, 0, fmt.Errorf("主任务工作区不存在或不安全")
	}
	if err := os.MkdirAll(shadow, 0o700); err != nil {
		return nil, 0, err
	}
	if fi, e := os.Lstat(shadow); e != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return nil, 0, fmt.Errorf("子 Agent 工作区不存在或不安全")
	}
	if uid, gid, e := astraAgentSandboxIDs(); e == nil {
		_ = astraAgentChown(shadow, uid, gid)
	}
	_ = os.Chmod(shadow, 0o700)
	files, skipped := astraAgentSubagentReadTree(parent)
	baseline := make(map[string]string, len(files))
	keys := make([]string, 0, len(files))
	for rel := range files {
		keys = append(keys, rel)
	}
	sort.Strings(keys)
	for _, rel := range keys {
		data := files[rel]
		if err := astraAgentCheckpointWriteWorkspaceFile(shadow, rel, data); err != nil {
			return nil, skipped, err
		}
		baseline[rel] = astraAgentSubagentHash(data)
	}
	return baseline, skipped, nil
}

// astraAgentSubagentPrepareShadow 在沙箱根目录下创建随机命名的隔离子工作区并复制当前主工作区。
func astraAgentSubagentPrepareShadow(parent string, taskId, subId int) (string, map[string]string, int, error) {
	if err := os.MkdirAll(astraAgentSandboxRoot, 0o711); err != nil {
		return "", nil, 0, err
	}
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, 0, err
	}
	name := fmt.Sprintf("astra-sub-%d-%d-%s", taskId, subId, hex.EncodeToString(raw))
	shadow := filepath.Join(astraAgentSandboxRoot, name)
	fi, err := os.Lstat(shadow)
	if err == nil {
		if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			return "", nil, 0, fmt.Errorf("子 Agent 工作区路径已存在且不安全")
		}
	} else if err := os.Mkdir(shadow, 0o700); err != nil {
		return "", nil, 0, err
	}
	baseline, skipped, err := astraAgentSubagentCopyWorkspace(parent, shadow)
	if err != nil {
		_ = os.RemoveAll(shadow)
		return "", nil, 0, err
	}
	return shadow, baseline, skipped, nil
}

type astraAgentSubagentMergeResult struct {
	Written       []string             `json:"written"`
	Deleted       []string             `json:"deleted"`
	Conflicts     []string             `json:"conflicts"`
	ConflictFiles []string             `json:"conflict_files"`
	Skipped       int                  `json:"skipped"`
	Artifacts     []astraAgentArtifact `json:"-"`
}

func (r *astraAgentSubagentMergeResult) ChangedFiles() []string {
	out := make([]string, 0, len(r.Written)+len(r.Deleted))
	out = append(out, r.Written...)
	out = append(out, r.Deleted...)
	sort.Strings(out)
	return out
}

func (r *astraAgentSubagentMergeResult) Summary(copySkipped int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "隔离工作区已合并：写入 %d 个文件、删除 %d 个文件、冲突 %d 个", len(r.Written), len(r.Deleted), len(r.Conflicts))
	if len(r.Conflicts) > 0 {
		b.WriteString("（冲突路径未覆盖主工作区")
		if len(r.ConflictFiles) > 0 {
			b.WriteString("，子 Agent 版本已另存副本：")
			b.WriteString(strings.Join(r.ConflictFiles, "、"))
		}
		b.WriteString("）")
	}
	if copySkipped+r.Skipped > 0 {
		fmt.Fprintf(&b, "；另有 %d 个文件因隐藏/符号链接/体量上限未参与合并", copySkipped+r.Skipped)
	}
	b.WriteString("。")
	return b.String()
}

func astraAgentSubagentConflictRel(parent, rel string, subId int) (string, error) {
	for i := 0; i < 30; i++ {
		name := fmt.Sprintf("%s.sub%d.conflict", rel, subId)
		if i > 0 {
			name = fmt.Sprintf("%s.sub%d-%d.conflict", rel, subId, i)
		}
		clean, err := astraAgentPatchCleanPath(name)
		if err != nil {
			return "", err
		}
		full, err := astraAgentWorkspaceSafePath(parent, clean)
		if err != nil {
			return "", err
		}
		if _, err := os.Lstat(full); os.IsNotExist(err) {
			return clean, nil
		}
	}
	return "", fmt.Errorf("冲突副本文件名已用尽：%s", rel)
}

func astraAgentSubagentRemoveWorkspaceFile(parent, rel string) error {
	clean, err := astraAgentPatchCleanPath(rel)
	if err != nil {
		return err
	}
	full, err := astraAgentWorkspaceSafePath(parent, clean)
	if err != nil {
		return err
	}
	fi, err := os.Lstat(full)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !fi.Mode().IsRegular() || fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("拒绝删除非普通文件：%s", rel)
	}
	return os.Remove(full)
}

// astraAgentSubagentMerge 将隔离子工作区的改动三方合并回主工作区：
// - 子 Agent 未改动的文件一律不碰；
// - 主工作区在子 Agent 运行期间也没改动的文件，安全写入/删除；
// - 主工作区已被其他子 Agent 或主循环改动的文件，不覆盖，另存 .sub<id>.conflict 副本并报告冲突。
func astraAgentSubagentMerge(taskId int, parent, shadow string, subId int, baseline map[string]string) (*astraAgentSubagentMergeResult, error) {
	res := &astraAgentSubagentMergeResult{Written: []string{}, Deleted: []string{}, Conflicts: []string{}, ConflictFiles: []string{}}
	parentFiles, pSkipped := astraAgentSubagentReadTree(parent)
	shadowFiles, sSkipped := astraAgentSubagentReadTree(shadow)
	res.Skipped = pSkipped + sSkipped
	parentHash := make(map[string]string, len(parentFiles))
	for rel, data := range parentFiles {
		parentHash[rel] = astraAgentSubagentHash(data)
	}
	// 1) 删除：子工作区里消失、主工作区仍与基线一致的普通文件。
	baseKeys := make([]string, 0, len(baseline))
	for rel := range baseline {
		baseKeys = append(baseKeys, rel)
	}
	sort.Strings(baseKeys)
	for _, rel := range baseKeys {
		if _, ok := shadowFiles[rel]; ok {
			continue
		}
		curHash, exists := parentHash[rel]
		if !exists {
			continue
		}
		if curHash != baseline[rel] {
			res.Conflicts = append(res.Conflicts, rel)
			continue
		}
		if err := astraAgentSubagentRemoveWorkspaceFile(parent, rel); err != nil {
			return res, err
		}
		res.Deleted = append(res.Deleted, rel)
	}
	// 2) 新增/修改：只合并子工作区相对基线确实改过的文件。
	shadowKeys := make([]string, 0, len(shadowFiles))
	for rel := range shadowFiles {
		shadowKeys = append(shadowKeys, rel)
	}
	sort.Strings(shadowKeys)
	for _, rel := range shadowKeys {
		data := shadowFiles[rel]
		shHash := astraAgentSubagentHash(data)
		baseHash, hadBase := baseline[rel]
		if hadBase && shHash == baseHash {
			continue
		}
		curHash, parentExists := parentHash[rel]
		if parentExists && curHash == shHash {
			continue
		}
		safe := !parentExists || (hadBase && curHash == baseHash)
		if !safe {
			// 冲突：主工作区版本已被别人改动，保留主工作区文件，另存子 Agent 版本。
			conflictRel, err := astraAgentSubagentConflictRel(parent, rel, subId)
			if err != nil {
				return res, err
			}
			if err := astraAgentCheckpointWriteWorkspaceFile(parent, conflictRel, data); err != nil {
				return res, err
			}
			res.Conflicts = append(res.Conflicts, rel)
			res.ConflictFiles = append(res.ConflictFiles, conflictRel)
			if taskId > 0 {
				if a, e := astraAgentSaveArtifact(taskId, astraAgentPatchArtifactName(conflictRel), data); e == nil {
					res.Artifacts = append(res.Artifacts, a)
				}
			}
			continue
		}
		if err := astraAgentCheckpointWriteWorkspaceFile(parent, rel, data); err != nil {
			return res, err
		}
		res.Written = append(res.Written, rel)
		if taskId > 0 {
			if a, e := astraAgentSaveArtifact(taskId, astraAgentPatchArtifactName(rel), data); e == nil {
				res.Artifacts = append(res.Artifacts, a)
			}
		}
	}
	sort.Strings(res.Written)
	sort.Strings(res.Deleted)
	sort.Strings(res.Conflicts)
	sort.Strings(res.ConflictFiles)
	return res, nil
}

func astraAgentSubagentFinishFields(sub *model.AstraAgentSubtask, status, result, errMsg string, steps []astraAgentStep, mergeRes *astraAgentSubagentMergeResult, durationMs int64) map[string]any {
	sb, _ := json.Marshal(steps)
	files := []string{}
	conflicts := []string{}
	changed := 0
	if mergeRes != nil {
		files = mergeRes.ChangedFiles()
		conflicts = mergeRes.Conflicts
		changed = len(files)
	}
	fb, _ := json.Marshal(files)
	cb, _ := json.Marshal(conflicts)
	fields := map[string]any{
		"status":         status,
		"result":         astraTruncate(result, 8000),
		"error":          astraTruncate(errMsg, 1000),
		"steps_json":     string(sb),
		"step_count":     len(steps),
		"finished_at":    time.Now().Unix(),
		"changed_files":  changed,
		"files_json":     string(fb),
		"conflicts_json": string(cb),
		"duration_ms":    durationMs,
		"isolated":       mergeRes != nil || (sub != nil && sub.Isolated),
	}
	if sub != nil && sub.Role != "" {
		fields["role"] = sub.Role
	}
	return fields
}
