package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type cliCheckpoint struct {
	ID         string `json:"id"`
	Step       int    `json:"step"`
	Action     string `json:"action"`
	Label      string `json:"label"`
	CreatedAt  int64  `json:"created_at"`
	FileCount  int    `json:"file_count"`
	TotalBytes int64  `json:"total_bytes"`
	Complete   bool   `json:"complete"`
}

type cliCheckpointList struct {
	TaskID      int             `json:"task_id"`
	Checkpoints []cliCheckpoint `json:"checkpoints"`
}

type cliDiffFile struct {
	Path    string `json:"path"`
	Status  string `json:"status"`
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
	OldSize int64  `json:"old_size"`
	NewSize int64  `json:"new_size"`
	Binary  bool   `json:"binary"`
	Diff    string `json:"diff"`
}

type cliDiffResult struct {
	From         string        `json:"from"`
	To           string        `json:"to"`
	ChangedFiles int           `json:"changed_files"`
	Added        int           `json:"added"`
	Deleted      int           `json:"deleted"`
	Files        []cliDiffFile `json:"files"`
	Truncated    bool          `json:"truncated"`
}

var cliHunkHeaderRe = regexp.MustCompile(`^@@ -1,(\d+) \+1,(\d+) @@$`)

func cmdCheckpoints(args []string) error {
	jsonOut := false
	var pos []string
	for _, a := range args {
		switch a {
		case "--json", "-json":
			jsonOut = true
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) < 1 {
		return errors.New("用法：astra-agent checkpoints <任务ID> [--json]")
	}
	id, err := strconv.Atoi(pos[0])
	if err != nil || id <= 0 {
		return errors.New("任务 ID 无效")
	}
	cfg := loadConfig()
	if cfg.Token == "" {
		return errors.New("尚未登录，请先运行 astra-agent login")
	}
	var list cliCheckpointList
	if err := apiRequest(cfg, http.MethodGet, fmt.Sprintf("%s/%d/checkpoints", tasksBasePath(cfg), id), nil, &list); err != nil {
		return err
	}
	if jsonOut {
		raw, _ := json.MarshalIndent(list, "", "  ")
		fmt.Println(string(raw))
		return nil
	}
	if len(list.Checkpoints) == 0 {
		fmt.Printf("任务 #%d 还没有检查点。检查点会在任务开始与每次改动后自动生成。\n", id)
		return nil
	}
	fmt.Printf("任务 #%d 的检查点（旧 → 新）：\n", id)
	for _, cp := range list.Checkpoints {
		complete := ""
		if !cp.Complete {
			complete = "（不完整）"
		}
		fmt.Printf("  %-22s 步骤 %-3d %-12s 文件 %-3d %s%s\n", cp.ID, cp.Step, cp.Action, cp.FileCount, maxRunes(oneLine(cp.Label), 40), complete)
	}
	return nil
}

type cliDiffOptions struct {
	TaskID     int
	Checkpoint string
	Against    string
	Apply      bool
	Dir        string
	Stat       bool
	JSON       bool
}

// parseDiffArgs 同时兼容「astra-agent diff 12 --apply」与「astra-agent diff --apply 12」两种写法。
func parseDiffArgs(args []string) (cliDiffOptions, error) {
	opts := cliDiffOptions{Dir: "."}
	var pos []string
	takeValue := func(i *int, a, name string) (string, error) {
		if strings.HasPrefix(a, name+"=") {
			return strings.TrimSpace(strings.TrimPrefix(a, name+"=")), nil
		}
		if *i+1 >= len(args) {
			return "", fmt.Errorf("%s 需要一个值", name)
		}
		*i++
		return strings.TrimSpace(args[*i]), nil
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--apply" || a == "-apply":
			opts.Apply = true
		case a == "--stat" || a == "-stat":
			opts.Stat = true
		case a == "--json" || a == "-json":
			opts.JSON = true
		case a == "--checkpoint" || a == "-checkpoint" || strings.HasPrefix(a, "--checkpoint=") || strings.HasPrefix(a, "-checkpoint="):
			prefix := "--checkpoint"
			if strings.HasPrefix(a, "-checkpoint") {
				prefix = "-checkpoint"
			}
			v, err := takeValue(&i, a, prefix)
			if err != nil {
				return opts, err
			}
			opts.Checkpoint = v
		case a == "--against" || a == "-against" || strings.HasPrefix(a, "--against=") || strings.HasPrefix(a, "-against="):
			prefix := "--against"
			if strings.HasPrefix(a, "-against") {
				prefix = "-against"
			}
			v, err := takeValue(&i, a, prefix)
			if err != nil {
				return opts, err
			}
			opts.Against = v
		case a == "--dir" || a == "-dir" || strings.HasPrefix(a, "--dir=") || strings.HasPrefix(a, "-dir="):
			prefix := "--dir"
			if strings.HasPrefix(a, "-dir") {
				prefix = "-dir"
			}
			v, err := takeValue(&i, a, prefix)
			if err != nil {
				return opts, err
			}
			opts.Dir = v
		case strings.HasPrefix(a, "-"):
			return opts, fmt.Errorf("未知参数：%s", a)
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) != 1 {
		return opts, errors.New("用法：astra-agent diff <任务ID> [--checkpoint ID] [--against current|ID] [--stat] [--apply] [--dir 目录] [--json]")
	}
	id, err := strconv.Atoi(pos[0])
	if err != nil || id <= 0 {
		return opts, errors.New("任务 ID 无效")
	}
	opts.TaskID = id
	if opts.Checkpoint == "" && opts.Against != "" && opts.Against != "current" {
		opts.Checkpoint = opts.Against
		opts.Against = "current"
	}
	if opts.JSON && opts.Apply {
		return opts, errors.New("--json 与 --apply 不能同时使用")
	}
	if opts.Stat && opts.Apply {
		return opts, errors.New("--stat 与 --apply 不能同时使用")
	}
	return opts, nil
}

func cmdDiff(args []string) error {
	opts, err := parseDiffArgs(args)
	if err != nil {
		return err
	}
	cfg := loadConfig()
	if cfg.Token == "" {
		return errors.New("尚未登录，请先运行 astra-agent login")
	}
	var list cliCheckpointList
	if err := apiRequest(cfg, http.MethodGet, fmt.Sprintf("%s/%d/checkpoints", tasksBasePath(cfg), opts.TaskID), nil, &list); err != nil {
		return err
	}
	checkpoint := opts.Checkpoint
	if checkpoint == "" {
		if len(list.Checkpoints) == 0 {
			return fmt.Errorf("任务 #%d 还没有检查点，无法生成 diff", opts.TaskID)
		}
		// 默认以任务开始时的检查点为基准，得到 Agent 对该任务的完整改动。
		checkpoint = list.Checkpoints[0].ID
		for _, cp := range list.Checkpoints {
			if cp.Action == "start" {
				checkpoint = cp.ID
				break
			}
		}
	}
	against := opts.Against
	if against == "" {
		against = "current"
	}
	var res cliDiffResult
	path := fmt.Sprintf("%s/%d/checkpoints/%s/diff?against=%s", tasksBasePath(cfg), opts.TaskID, url.PathEscape(checkpoint), url.QueryEscape(against))
	if err := apiRequest(cfg, http.MethodGet, path, nil, &res); err != nil {
		return err
	}
	if opts.JSON {
		raw, _ := json.MarshalIndent(map[string]any{"checkpoint": checkpoint, "against": against, "diff": res}, "", "  ")
		fmt.Println(string(raw))
		return nil
	}
	toLabel := res.To
	if toLabel == "current" {
		toLabel = "当前工作区"
	}
	fmt.Printf("任务 #%d · 检查点 %s → %s\n", opts.TaskID, checkpoint, toLabel)
	if res.ChangedFiles == 0 {
		fmt.Println("没有文件改动。")
		return nil
	}
	fmt.Printf("改动 %d 个文件 · +%d / -%d\n", res.ChangedFiles, res.Added, res.Deleted)
	for _, f := range res.Files {
		mark := "M"
		switch f.Status {
		case "added":
			mark = "A"
		case "deleted":
			mark = "D"
		}
		flag := ""
		if f.Binary {
			flag = " [二进制]"
		}
		fmt.Printf("  %s %s  +%d -%d%s\n", mark, f.Path, f.Added, f.Deleted, flag)
	}
	if opts.Stat {
		return nil
	}
	if opts.Apply {
		return applyDiffToDir(opts, checkpoint, res)
	}
	for _, f := range res.Files {
		if strings.TrimSpace(f.Diff) == "" {
			if f.Binary {
				fmt.Printf("\n--- %s（二进制文件，无文本 diff）---\n", f.Path)
			}
			continue
		}
		fmt.Printf("\n--- %s ---\n%s", f.Path, f.Diff)
		if !strings.HasSuffix(f.Diff, "\n") {
			fmt.Println()
		}
	}
	return nil
}

// buildUnifiedPatch 将服务端的全文件单 hunk diff 组装成标准 git patch。
// 新增/删除文件使用 /dev/null 头，并把 hunk 起始行号修正为 0，保证 git apply / patch 可应用。
func buildUnifiedPatch(files []cliDiffFile) (string, error) {
	var b strings.Builder
	count := 0
	for _, f := range files {
		if f.Binary {
			return "", fmt.Errorf("文件 %s 是二进制，无法通过文本补丁应用；请改用任务分支或下载产物", f.Path)
		}
		if strings.TrimSpace(f.Diff) == "" {
			return "", fmt.Errorf("文件 %s 没有可应用的文本 diff（可能是空文件或改动被截断）", f.Path)
		}
		if strings.Contains(f.Diff, "已截断") || strings.Contains(f.Diff, "内容过大") || strings.Contains(f.Diff, "其余行省略") {
			return "", fmt.Errorf("文件 %s 的 diff 已截断或过大，不能安全应用；请缩小改动范围或使用任务分支", f.Path)
		}
		path := strings.TrimSpace(f.Path)
		if path == "" || strings.HasPrefix(path, "/") || strings.ContainsAny(path, " \t\r\n\"\\") || strings.Contains(path, "..") {
			return "", fmt.Errorf("文件路径 %q 包含不安全或不受支持的字符，已拒绝应用", f.Path)
		}
		parts := strings.SplitN(f.Diff, "\n", 3)
		if len(parts) < 3 || !strings.HasPrefix(parts[0], "--- a/") || !strings.HasPrefix(parts[1], "+++ b/") {
			return "", fmt.Errorf("文件 %s 的 diff 格式不受支持", path)
		}
		body := parts[2]
		hunkLine, rest, _ := strings.Cut(body, "\n")
		m := cliHunkHeaderRe.FindStringSubmatch(hunkLine)
		if m == nil {
			return "", fmt.Errorf("文件 %s 的 diff 缺少可识别的 hunk 头", path)
		}
		oldCount, _ := strconv.Atoi(m[1])
		newCount, _ := strconv.Atoi(m[2])
		oldHeader := "--- a/" + path
		newHeader := "+++ b/" + path
		switch f.Status {
		case "added":
			if oldCount != 0 {
				return "", fmt.Errorf("文件 %s 标记为新增，但 diff 含有旧内容", path)
			}
			oldHeader = "--- /dev/null"
			hunkLine = fmt.Sprintf("@@ -0,0 +1,%d @@", newCount)
		case "deleted":
			if newCount != 0 {
				return "", fmt.Errorf("文件 %s 标记为删除，但 diff 仍包含新内容", path)
			}
			newHeader = "+++ /dev/null"
			hunkLine = fmt.Sprintf("@@ -1,%d +0,0 @@", oldCount)
		case "modified":
			// 全文件替换 hunk，头部格式已符合标准。
		default:
			return "", fmt.Errorf("文件 %s 的状态 %q 不受支持", path, f.Status)
		}
		b.WriteString(oldHeader)
		b.WriteString("\n")
		b.WriteString(newHeader)
		b.WriteString("\n")
		b.WriteString(hunkLine)
		b.WriteString("\n")
		b.WriteString(rest)
		if !strings.HasSuffix(rest, "\n") {
			b.WriteString("\n")
		}
		count++
	}
	if count == 0 {
		return "", errors.New("没有可应用的文件改动")
	}
	return b.String(), nil
}

func applyDiffToDir(opts cliDiffOptions, checkpoint string, res cliDiffResult) error {
	if res.Truncated {
		return errors.New("服务端返回的 diff 已截断，不能安全应用到本地；请缩小改动范围或使用任务分支")
	}
	patch, err := buildUnifiedPatch(res.Files)
	if err != nil {
		return err
	}
	dir := opts.Dir
	if strings.TrimSpace(dir) == "" {
		dir = "."
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("解析目标目录失败：%w", err)
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("目标目录不存在或不是目录：%s", abs)
	}
	if err := applyPatchInDir(abs, patch); err != nil {
		return err
	}
	fmt.Printf("已应用检查点 %s 的 %d 个文件改动到 %s（未自动提交，请检查后再 commit）。\n", checkpoint, len(res.Files), abs)
	return nil
}

func applyPatchInDir(dir, patch string) error {
	if gitPath, err := exec.LookPath("git"); err == nil {
		check := exec.Command(gitPath, "-C", dir, "rev-parse", "--is-inside-work-tree")
		if out, err := check.Output(); err == nil && strings.TrimSpace(string(out)) == "true" {
			apply := exec.Command(gitPath, "-C", dir, "apply", "--whitespace=nowarn", "-")
			apply.Stdin = strings.NewReader(patch)
			var stderr bytes.Buffer
			apply.Stderr = &stderr
			if err := apply.Run(); err != nil {
				return fmt.Errorf("git apply 应用失败（本地文件可能与检查点基准不一致）：%s", strings.TrimSpace(stderr.String()))
			}
			return nil
		}
	}
	patchPath, err := exec.LookPath("patch")
	if err != nil {
		return errors.New("未找到 git 或 patch 命令，无法应用补丁；请安装其一，或使用任务分支合并")
	}
	dry := exec.Command(patchPath, "-p1", "--batch", "--forward", "--dry-run")
	dry.Dir = dir
	dry.Stdin = strings.NewReader(patch)
	var dryErr bytes.Buffer
	dry.Stdout = &dryErr
	dry.Stderr = &dryErr
	if err := dry.Run(); err != nil {
		return fmt.Errorf("patch 预检查失败（本地文件可能与检查点基准不一致）：%s", strings.TrimSpace(dryErr.String()))
	}
	run := exec.Command(patchPath, "-p1", "--batch", "--forward")
	run.Dir = dir
	run.Stdin = strings.NewReader(patch)
	var out bytes.Buffer
	run.Stdout = &out
	run.Stderr = &out
	if err := run.Run(); err != nil {
		return fmt.Errorf("patch 应用失败：%s", strings.TrimSpace(out.String()))
	}
	return nil
}
