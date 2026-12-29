package controller

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Codex 风格的 apply_patch 工具：支持 Add / Update / Delete / Move，并在工作区内做路径与符号链接防护。
// 补丁全部成功才保留修改，任意一步失败会按快照回滚，避免留下半截代码。

type astraAgentPatchHunk struct {
	Lines    []string // 原始前缀行，用于计算增删行数
	OldBlock []string
	NewBlock []string
}

type astraAgentPatchOp struct {
	Kind     string // add / update / delete
	Path     string
	MoveTo   string
	AddLines []string
	Hunks    []astraAgentPatchHunk
}

type astraAgentPatchFileResult struct {
	Path    string
	OldPath string
	Kind    string // A / M / D / R
	Added   int
	Deleted int
	Content []byte
}

type astraAgentPatchSummary struct {
	Files   []astraAgentPatchFileResult
	Added   int
	Deleted int
}

func astraAgentPatchCleanPath(raw string) (string, error) {
	p := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if p == "" {
		return "", fmt.Errorf("文件路径不能为空")
	}
	if strings.HasPrefix(p, "/") || filepath.IsAbs(p) || (len(p) >= 2 && p[1] == ':') {
		return "", fmt.Errorf("不允许使用绝对路径：%s", raw)
	}
	if strings.ContainsRune(p, 0) {
		return "", fmt.Errorf("路径包含非法字符")
	}
	clean := filepath.ToSlash(filepath.Clean(p))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || clean == "" {
		return "", fmt.Errorf("不允许越出任务工作区：%s", raw)
	}
	if len(clean) > 240 {
		return "", fmt.Errorf("路径过长：%s", raw)
	}
	return clean, nil
}

func astraAgentPatchArtifactName(rel string) string {
	rel = filepath.ToSlash(rel)
	return astraSanitizeFileName(strings.ReplaceAll(rel, "/", "__"))
}

// astraAgentWorkspaceSafePath 校验工作区内的相对路径：逐段检查已有组件，拒绝任意符号链接。
func astraAgentWorkspaceSafePath(workDir, rel string) (string, error) {
	clean, err := astraAgentPatchCleanPath(rel)
	if err != nil {
		return "", err
	}
	base := filepath.Clean(workDir)
	full := filepath.Join(base, filepath.FromSlash(clean))
	if full == base || !strings.HasPrefix(full, base+string(os.PathSeparator)) {
		return "", fmt.Errorf("路径越出任务工作区：%s", rel)
	}
	parts := strings.Split(clean, "/")
	cur := base
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("路径无效：%s", rel)
		}
		cur = filepath.Join(cur, part)
		fi, e := os.Lstat(cur)
		if e == nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				return "", fmt.Errorf("路径包含符号链接，已拒绝：%s", rel)
			}
			if i < len(parts)-1 && !fi.IsDir() {
				return "", fmt.Errorf("父路径不是目录：%s", rel)
			}
			if i == len(parts)-1 && fi.IsDir() {
				return "", fmt.Errorf("目标是目录而不是文件：%s", rel)
			}
		} else if !os.IsNotExist(e) {
			return "", e
		}
	}
	return full, nil
}

// astraAgentEnsureWorkspaceParentDirs 创建工作区内的父目录，并保持 astraagent 沙箱用户可读写。
func astraAgentEnsureWorkspaceParentDirs(workDir, rel string) (string, error) {
	clean, err := astraAgentPatchCleanPath(rel)
	if err != nil {
		return "", err
	}
	full, err := astraAgentWorkspaceSafePath(workDir, clean)
	if err != nil {
		return "", err
	}
	uid, gid, err := astraAgentSandboxIDs()
	if err != nil {
		return "", err
	}
	base := filepath.Clean(workDir)
	parts := strings.Split(clean, "/")
	cur := base
	for i := 0; i < len(parts)-1; i++ {
		cur = filepath.Join(cur, parts[i])
		fi, e := os.Lstat(cur)
		if os.IsNotExist(e) {
			if err := os.Mkdir(cur, 0o700); err != nil && !os.IsExist(err) {
				return "", err
			}
			_ = astraAgentChown(cur, uid, gid)
			_ = os.Chmod(cur, 0o700)
			continue
		}
		if e != nil {
			return "", e
		}
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return "", fmt.Errorf("父路径不安全：%s", rel)
		}
	}
	return full, nil
}

func astraAgentReadWorkspaceRegular(workDir, rel string) ([]byte, bool, error) {
	full, err := astraAgentWorkspaceSafePath(workDir, rel)
	if err != nil {
		return nil, false, err
	}
	fi, err := os.Lstat(full)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return nil, false, fmt.Errorf("不是普通文件：%s", rel)
	}
	f, err := os.OpenFile(full, os.O_RDONLY|openNoFollow, 0)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, false, fmt.Errorf("不是普通文件：%s", rel)
	}
	if st.Size() > astraAgentMaxArtifactBytes {
		return nil, false, fmt.Errorf("文件超过 30MB 限制：%s", rel)
	}
	data, err := io.ReadAll(io.LimitReader(f, astraAgentMaxArtifactBytes+1))
	if err != nil {
		return nil, false, err
	}
	if len(data) > astraAgentMaxArtifactBytes {
		return nil, false, fmt.Errorf("文件超过 30MB 限制：%s", rel)
	}
	return data, true, nil
}

func astraAgentWriteWorkspaceRegular(workDir, rel string, content []byte) error {
	if len(content) > astraAgentMaxArtifactBytes {
		return fmt.Errorf("文件超过 30MB 限制：%s", rel)
	}
	full, err := astraAgentEnsureWorkspaceParentDirs(workDir, rel)
	if err != nil {
		return err
	}
	if fi, e := os.Lstat(full); e == nil && (fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular()) {
		return fmt.Errorf("目标不是普通文件：%s", rel)
	}
	uid, gid, err := astraAgentSandboxIDs()
	if err != nil {
		return err
	}
	f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|openNoFollow, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(content); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	_ = astraAgentChown(full, uid, gid)
	return os.Chmod(full, 0o600)
}

func astraAgentPatchCountLines(s string) int {
	if s == "" {
		return 0
	}
	n := strings.Count(s, "\n")
	if !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}

func astraAgentParsePatch(patch string) ([]astraAgentPatchOp, error) {
	patch = strings.TrimPrefix(patch, "\ufeff")
	if len(patch) > 300*1024 {
		return nil, fmt.Errorf("补丁过大（最多 300KB）")
	}
	rawLines := strings.Split(patch, "\n")
	lines := make([]string, len(rawLines))
	for i, l := range rawLines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	start := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == "*** Begin Patch" {
			start = i
			break
		}
	}
	if start < 0 {
		return nil, fmt.Errorf("补丁必须以 *** Begin Patch 开头")
	}
	var ops []astraAgentPatchOp
	i := start + 1
	foundEnd := false
	for i < len(lines) {
		line := lines[i]
		trim := strings.TrimSpace(line)
		if trim == "" {
			i++
			continue
		}
		if trim == "*** End Patch" {
			foundEnd = true
			break
		}
		switch {
		case strings.HasPrefix(trim, "*** Add File:"):
			raw := strings.TrimSpace(strings.TrimPrefix(trim, "*** Add File:"))
			clean, err := astraAgentPatchCleanPath(raw)
			if err != nil {
				return nil, err
			}
			op := astraAgentPatchOp{Kind: "add", Path: clean}
			i++
			for i < len(lines) {
				l := lines[i]
				t := strings.TrimSpace(l)
				if strings.HasPrefix(t, "*** ") {
					break
				}
				if l == "" {
					// 纯空行按空内容行处理
					op.AddLines = append(op.AddLines, "")
					i++
					continue
				}
				if !strings.HasPrefix(l, "+") {
					return nil, fmt.Errorf("Add File %s 内容行必须以 + 开头", clean)
				}
				op.AddLines = append(op.AddLines, l[1:])
				i++
			}
			ops = append(ops, op)
		case strings.HasPrefix(trim, "*** Update File:"):
			raw := strings.TrimSpace(strings.TrimPrefix(trim, "*** Update File:"))
			clean, err := astraAgentPatchCleanPath(raw)
			if err != nil {
				return nil, err
			}
			op := astraAgentPatchOp{Kind: "update", Path: clean}
			i++
			if i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "*** Move to:") {
				mv := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i]), "*** Move to:"))
				mc, err := astraAgentPatchCleanPath(mv)
				if err != nil {
					return nil, err
				}
				if mc == clean {
					return nil, fmt.Errorf("Move to 路径不能与原路径相同")
				}
				op.MoveTo = mc
				i++
			}
			var cur *astraAgentPatchHunk
			flush := func() {
				if cur != nil {
					op.Hunks = append(op.Hunks, *cur)
					cur = nil
				}
			}
			for i < len(lines) {
				l := lines[i]
				t := strings.TrimSpace(l)
				if t == "*** End of File" {
					i++
					continue
				}
				if strings.HasPrefix(t, "*** ") {
					break
				}
				if strings.HasPrefix(t, "@@") {
					flush()
					cur = &astraAgentPatchHunk{}
					i++
					continue
				}
				if cur == nil {
					if t == "" {
						i++
						continue
					}
					return nil, fmt.Errorf("Update File %s 的修改必须从 @@ 开始", clean)
				}
				if t == "*** End of File" {
					i++
					continue
				}
				if l == "" {
					cur.Lines = append(cur.Lines, " "+"")
					cur.OldBlock = append(cur.OldBlock, "")
					cur.NewBlock = append(cur.NewBlock, "")
					i++
					continue
				}
				switch l[0] {
				case ' ':
					cur.Lines = append(cur.Lines, l)
					cur.OldBlock = append(cur.OldBlock, l[1:])
					cur.NewBlock = append(cur.NewBlock, l[1:])
				case '-':
					cur.Lines = append(cur.Lines, l)
					cur.OldBlock = append(cur.OldBlock, l[1:])
				case '+':
					cur.Lines = append(cur.Lines, l)
					cur.NewBlock = append(cur.NewBlock, l[1:])
				default:
					return nil, fmt.Errorf("Update File %s 包含无效的补丁行（需以空格、+ 或 - 开头）", clean)
				}
				i++
			}
			flush()
			if len(op.Hunks) == 0 {
				return nil, fmt.Errorf("Update File %s 至少需要一个 @@ 修改块", clean)
			}
			for _, h := range op.Hunks {
				if len(h.OldBlock) == 0 {
					return nil, fmt.Errorf("Update File %s 的修改块缺少上下文或删除行", clean)
				}
			}
			ops = append(ops, op)
		case strings.HasPrefix(trim, "*** Delete File:"):
			raw := strings.TrimSpace(strings.TrimPrefix(trim, "*** Delete File:"))
			clean, err := astraAgentPatchCleanPath(raw)
			if err != nil {
				return nil, err
			}
			ops = append(ops, astraAgentPatchOp{Kind: "delete", Path: clean})
			i++
		default:
			return nil, fmt.Errorf("无法识别的补丁指令：%s", astraTruncate(trim, 80))
		}
	}
	if !foundEnd {
		return nil, fmt.Errorf("补丁缺少 *** End Patch")
	}
	if len(ops) == 0 {
		return nil, fmt.Errorf("补丁为空")
	}
	if len(ops) > 40 {
		return nil, fmt.Errorf("单个补丁最多修改 40 个文件")
	}
	return ops, nil
}

func astraAgentPatchFindBlock(lines, block []string, start int) int {
	if len(block) == 0 {
		return -1
	}
	if start < 0 {
		start = 0
	}
	limit := len(lines) - len(block)
	for pos := start; pos <= limit; pos++ {
		ok := true
		for k := range block {
			if lines[pos+k] != block[k] {
				ok = false
				break
			}
		}
		if ok {
			return pos
		}
	}
	// 第二遍容错：忽略行尾空白差异，但不忽略缩进。
	for pos := start; pos <= limit; pos++ {
		ok := true
		for k := range block {
			if strings.TrimRight(lines[pos+k], " \t") != strings.TrimRight(block[k], " \t") {
				ok = false
				break
			}
		}
		if ok {
			return pos
		}
	}
	return -1
}

func astraAgentPatchApplyHunks(content string, hunks []astraAgentPatchHunk) (string, int, int, error) {
	crlf := strings.Contains(content, "\r\n")
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	cursor := 0
	added, deleted := 0, 0
	for hi, h := range hunks {
		pos := astraAgentPatchFindBlock(lines, h.OldBlock, cursor)
		if pos < 0 {
			return "", 0, 0, fmt.Errorf("第 %d 个修改块上下文不匹配", hi+1)
		}
		next := make([]string, 0, len(lines)-len(h.OldBlock)+len(h.NewBlock))
		next = append(next, lines[:pos]...)
		next = append(next, h.NewBlock...)
		next = append(next, lines[pos+len(h.OldBlock):]...)
		lines = next
		cursor = pos + len(h.NewBlock)
		for _, l := range h.Lines {
			if strings.HasPrefix(l, "+") {
				added++
			} else if strings.HasPrefix(l, "-") {
				deleted++
			}
		}
	}
	out := strings.Join(lines, "\n")
	if crlf {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	return out, added, deleted, nil
}

type astraAgentPatchSnapshot struct {
	Path    string
	Exists  bool
	Content []byte
}

// astraAgentApplyPatch 在工作区内事务式应用补丁；任意步骤失败会回滚所有已改文件。
func astraAgentApplyPatch(workDir, patch string) (*astraAgentPatchSummary, error) {
	if strings.TrimSpace(workDir) == "" {
		return nil, fmt.Errorf("缺少任务工作区")
	}
	if fi, err := os.Lstat(workDir); err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("任务工作区不可用")
	}
	ops, err := astraAgentParsePatch(patch)
	if err != nil {
		return nil, err
	}
	snapshots := map[string]*astraAgentPatchSnapshot{}
	capture := func(rel string) error {
		clean, e := astraAgentPatchCleanPath(rel)
		if e != nil {
			return e
		}
		if _, ok := snapshots[clean]; ok {
			return nil
		}
		data, exists, e := astraAgentReadWorkspaceRegular(workDir, clean)
		if e != nil {
			return e
		}
		snapshots[clean] = &astraAgentPatchSnapshot{Path: clean, Exists: exists, Content: data}
		return nil
	}
	for _, op := range ops {
		if err := capture(op.Path); err != nil {
			return nil, err
		}
		if op.MoveTo != "" {
			if err := capture(op.MoveTo); err != nil {
				return nil, err
			}
		}
	}
	rollback := func() {
		for _, snap := range snapshots {
			if snap.Exists {
				_ = astraAgentWriteWorkspaceRegular(workDir, snap.Path, snap.Content)
			} else {
				if full, e := astraAgentWorkspaceSafePath(workDir, snap.Path); e == nil {
					_ = os.Remove(full)
				}
			}
		}
	}
	summary := &astraAgentPatchSummary{}
	for _, op := range ops {
		switch op.Kind {
		case "add":
			content := strings.Join(op.AddLines, "\n")
			if len(op.AddLines) > 0 {
				content += "\n"
			}
			if err := astraAgentWriteWorkspaceRegular(workDir, op.Path, []byte(content)); err != nil {
				rollback()
				return nil, err
			}
			lines := astraAgentPatchCountLines(content)
			summary.Files = append(summary.Files, astraAgentPatchFileResult{Path: op.Path, Kind: "A", Added: lines, Content: []byte(content)})
			summary.Added += lines
		case "update":
			data, exists, err := astraAgentReadWorkspaceRegular(workDir, op.Path)
			if err != nil {
				rollback()
				return nil, err
			}
			if !exists {
				rollback()
				return nil, fmt.Errorf("要更新的文件不存在：%s", op.Path)
			}
			updated, added, deleted, err := astraAgentPatchApplyHunks(string(data), op.Hunks)
			if err != nil {
				rollback()
				return nil, fmt.Errorf("%s：%v", op.Path, err)
			}
			if err := astraAgentWriteWorkspaceRegular(workDir, op.Path, []byte(updated)); err != nil {
				rollback()
				return nil, err
			}
			if op.MoveTo != "" {
				if err := astraAgentWriteWorkspaceRegular(workDir, op.MoveTo, []byte(updated)); err != nil {
					rollback()
					return nil, err
				}
				if oldFull, e := astraAgentWorkspaceSafePath(workDir, op.Path); e == nil {
					_ = os.Remove(oldFull)
				}
				summary.Files = append(summary.Files, astraAgentPatchFileResult{Path: op.MoveTo, OldPath: op.Path, Kind: "R", Added: added, Deleted: deleted, Content: []byte(updated)})
			} else {
				summary.Files = append(summary.Files, astraAgentPatchFileResult{Path: op.Path, Kind: "M", Added: added, Deleted: deleted, Content: []byte(updated)})
			}
			summary.Added += added
			summary.Deleted += deleted
		case "delete":
			data, exists, err := astraAgentReadWorkspaceRegular(workDir, op.Path)
			if err != nil {
				rollback()
				return nil, err
			}
			if !exists {
				rollback()
				return nil, fmt.Errorf("要删除的文件不存在：%s", op.Path)
			}
			full, err := astraAgentWorkspaceSafePath(workDir, op.Path)
			if err != nil {
				rollback()
				return nil, err
			}
			if err := os.Remove(full); err != nil {
				rollback()
				return nil, err
			}
			lines := astraAgentPatchCountLines(string(data))
			summary.Files = append(summary.Files, astraAgentPatchFileResult{Path: op.Path, Kind: "D", Deleted: lines})
			summary.Deleted += lines
		}
	}
	return summary, nil
}

func astraAgentApplyPatchTool(env astraAgentToolEnv, inputStr string) (string, []astraAgentArtifact, error) {
	patch := inputStr
	if strings.HasPrefix(strings.TrimSpace(inputStr), "{") {
		var a struct {
			Patch string `json:"patch"`
		}
		if json.Unmarshal([]byte(inputStr), &a) == nil && strings.TrimSpace(a.Patch) != "" {
			patch = a.Patch
		}
	}
	sum, err := astraAgentApplyPatch(env.WorkspaceDir, patch)
	if err != nil {
		return "", nil, err
	}
	arts := []astraAgentArtifact{}
	var b strings.Builder
	fmt.Fprintf(&b, "已应用补丁：%d 个文件（+%d / -%d）", len(sum.Files), sum.Added, sum.Deleted)
	for _, f := range sum.Files {
		switch f.Kind {
		case "A":
			fmt.Fprintf(&b, "\n- A %s (+%d)", f.Path, f.Added)
		case "M":
			fmt.Fprintf(&b, "\n- M %s (+%d / -%d)", f.Path, f.Added, f.Deleted)
		case "D":
			fmt.Fprintf(&b, "\n- D %s (-%d)", f.Path, f.Deleted)
		case "R":
			fmt.Fprintf(&b, "\n- R %s -> %s (+%d / -%d)", f.OldPath, f.Path, f.Added, f.Deleted)
		}
		if f.Kind == "D" || env.TaskID <= 0 {
			continue
		}
		if a, e := astraAgentSaveArtifact(env.TaskID, astraAgentPatchArtifactName(f.Path), f.Content); e == nil {
			a.Step = env.Step
			arts = append(arts, a)
		}
	}
	if len(arts) > 0 {
		names := make([]string, 0, len(arts))
		for _, a := range arts {
			names = append(names, a.Name)
		}
		b.WriteString("\n[已更新产物：" + strings.Join(names, "、") + "]")
	}
	return b.String(), arts, nil
}
