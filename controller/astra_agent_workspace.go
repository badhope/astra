package controller

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/badhope/astra/model"
	"github.com/bmatcuk/doublestar/v4"
)

// 模块 12：对标 Codex 的工作区工具链。
// list_files / read_file / search_files 走工作区只读通道，逐段拒绝符号链接；
// run_command 在独立 systemd 瞬态服务中执行，低权限用户、禁网、只读系统、仅任务工作区可写。

const (
	astraAgentMaxReadFileBytes   = 2 * 1024 * 1024
	astraAgentMaxSearchFileBytes = 512 * 1024
	astraAgentMaxReadLines       = 300
	astraAgentMaxListDepth       = 4
	astraAgentMaxListEntries     = 300
	astraAgentMaxSearchMatches   = 80
	astraAgentMaxSearchFiles     = 2000
	astraAgentMaxCommandChars    = 8000
)

// astraAgentWorkspaceArgs 解析工具参数：原生调用传入 JSON 对象；兼容旧协议直接传字符串。
func astraAgentWorkspaceArgs(raw string) (map[string]any, string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return map[string]any{}, ""
	}
	if strings.HasPrefix(trimmed, "{") {
		args := map[string]any{}
		if err := json.Unmarshal([]byte(trimmed), &args); err == nil {
			return args, ""
		}
	}
	return map[string]any{}, trimmed
}

func astraAgentArgString(args map[string]any, raw string, keys ...string) string {
	for _, k := range keys {
		if v, ok := args[k]; ok && v != nil {
			if s, ok := v.(string); ok {
				return strings.TrimSpace(s)
			}
			return strings.TrimSpace(astraAgentInputString(v))
		}
	}
	return strings.TrimSpace(raw)
}

func astraAgentArgInt(args map[string]any, def, minValue, maxValue int, keys ...string) int {
	for _, k := range keys {
		v, ok := args[k]
		if !ok || v == nil {
			continue
		}
		n := 0
		switch t := v.(type) {
		case float64:
			n = int(t)
		case int:
			n = t
		case int64:
			n = int(t)
		case json.Number:
			if n64, err := t.Int64(); err == nil {
				n = int(n64)
			}
		case string:
			n, _ = strconv.Atoi(strings.TrimSpace(t))
		}
		if n < minValue {
			n = minValue
		}
		if n > maxValue {
			n = maxValue
		}
		return n
	}
	return def
}

func astraAgentArgBool(args map[string]any, def bool, keys ...string) bool {
	for _, k := range keys {
		v, ok := args[k]
		if !ok || v == nil {
			continue
		}
		switch t := v.(type) {
		case bool:
			return t
		case string:
			s := strings.ToLower(strings.TrimSpace(t))
			if s == "true" || s == "1" || s == "yes" {
				return true
			}
			if s == "false" || s == "0" || s == "no" {
				return false
			}
		}
	}
	return def
}

// astraAgentWorkspaceDirPath 解析并校验工作区内的目录路径；根目录用 "" 或 "." 表示。
func astraAgentWorkspaceDirPath(workDir, rel string) (full string, cleanRel string, err error) {
	base := filepath.Clean(workDir)
	li, e := os.Lstat(base)
	if e != nil || !li.IsDir() || li.Mode()&os.ModeSymlink != 0 {
		return "", "", fmt.Errorf("任务工作区不存在或不安全")
	}
	rel = strings.TrimSpace(strings.ReplaceAll(rel, "\\", "/"))
	if rel == "" || rel == "." || rel == "./" {
		return base, "", nil
	}
	cleanRel, err = astraAgentPatchCleanPath(rel)
	if err != nil {
		return "", "", err
	}
	cur := base
	parts := strings.Split(cleanRel, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", "", fmt.Errorf("路径无效：%s", rel)
		}
		cur = filepath.Join(cur, part)
		fi, e := os.Lstat(cur)
		if e != nil {
			if os.IsNotExist(e) {
				return "", "", fmt.Errorf("目录不存在：%s", cleanRel)
			}
			return "", "", e
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", "", fmt.Errorf("路径包含符号链接，已拒绝：%s", rel)
		}
		if !fi.IsDir() {
			return "", "", fmt.Errorf("不是目录：%s", cleanRel)
		}
	}
	return cur, cleanRel, nil
}

func astraAgentFriendlySize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
}

func astraAgentWorkspaceSkippedName(name string) bool {
	return strings.HasPrefix(name, ".") || name == "main.py"
}

// astraAgentListFilesTool 列出工作区目录树，最多 300 项、深度 4，拒绝符号链接。
func astraAgentListFilesTool(workDir, raw string) (string, error) {
	args, rawPath := astraAgentWorkspaceArgs(raw)
	rel := astraAgentArgString(args, rawPath, "path", "dir", "directory")
	full, cleanRel, err := astraAgentWorkspaceDirPath(workDir, rel)
	if err != nil {
		return "", err
	}
	depth := astraAgentArgInt(args, 2, 1, astraAgentMaxListDepth, "depth", "max_depth")
	limit := astraAgentArgInt(args, 120, 1, astraAgentMaxListEntries, "limit", "max_entries")
	lines := make([]string, 0, 32)
	truncated := false
	var walk func(abs, relDir string, level int)
	walk = func(abs, relDir string, level int) {
		if truncated {
			return
		}
		entries, e := os.ReadDir(abs)
		if e != nil {
			lines = append(lines, fmt.Sprintf("%s[无法读取目录]", strings.Repeat("  ", level-1)))
			return
		}
		for _, ent := range entries {
			if truncated {
				return
			}
			name := ent.Name()
			if astraAgentWorkspaceSkippedName(name) {
				continue
			}
			info, e := ent.Info()
			if e != nil || info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			childRel := name
			if relDir != "" {
				childRel = relDir + "/" + name
			}
			indent := strings.Repeat("  ", level-1)
			if info.IsDir() {
				if len(lines) >= limit {
					truncated = true
					return
				}
				lines = append(lines, indent+childRel+"/")
				if level < depth {
					walk(filepath.Join(abs, name), childRel, level+1)
				}
				continue
			}
			if !info.Mode().IsRegular() {
				continue
			}
			if len(lines) >= limit {
				truncated = true
				return
			}
			lines = append(lines, fmt.Sprintf("%s%s (%s)", indent, childRel, astraAgentFriendlySize(info.Size())))
		}
	}
	walk(full, cleanRel, 1)
	head := "工作区目录"
	if cleanRel == "" {
		head = "工作区根目录"
	} else {
		head += "：" + cleanRel
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("%s（深度 %d，最多 %d 项）：\n", head, depth, limit))
	if len(lines) == 0 {
		b.WriteString("（空）")
	} else {
		b.WriteString(strings.Join(lines, "\n"))
	}
	if truncated {
		b.WriteString("\n[已截断：条目数达到上限，请缩小 path 或 depth]")
	}
	return b.String(), nil
}

// astraAgentReadFileTool 读取工作区文本文件，带行号与行范围，拒绝二进制、符号链接和超大文件。
func astraAgentReadFileTool(workDir, raw string) (string, error) {
	args, rawPath := astraAgentWorkspaceArgs(raw)
	rel := astraAgentArgString(args, rawPath, "path", "file", "filename")
	if rel == "" {
		return "", fmt.Errorf("read_file 需要 path 参数")
	}
	data, ok, err := astraAgentReadWorkspaceRegular(workDir, rel)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("文件不存在：%s", rel)
	}
	if len(data) > astraAgentMaxReadFileBytes {
		return "", fmt.Errorf("文件超过 2MB，请先用 search_files 定位或使用 run_command 分段查看")
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return "", fmt.Errorf("二进制文件不支持 read_file：%s", rel)
	}
	startLine := astraAgentArgInt(args, 1, 1, 1_000_000, "start_line", "offset")
	maxLines := astraAgentArgInt(args, 120, 1, astraAgentMaxReadLines, "max_lines", "limit")
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	all := strings.Split(text, "\n")
	if len(all) > 0 && all[len(all)-1] == "" {
		all = all[:len(all)-1]
	}
	total := len(all)
	if total == 0 {
		return fmt.Sprintf("文件：%s（0 行，空文件）", rel), nil
	}
	if startLine > total {
		return fmt.Sprintf("文件：%s 共 %d 行，start_line=%d 超出范围", rel, total, startLine), nil
	}
	endLine := startLine + maxLines - 1
	if endLine > total {
		endLine = total
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("文件：%s（共 %d 行，显示第 %d-%d 行）\n", rel, total, startLine, endLine))
	for i := startLine - 1; i < endLine; i++ {
		line := strings.ToValidUTF8(all[i], "")
		if len(line) > 4000 {
			line = line[:4000] + " …[行已截断]"
		}
		b.WriteString(fmt.Sprintf("%5d| %s\n", i+1, line))
	}
	if endLine < total {
		b.WriteString(fmt.Sprintf("[还有 %d 行未显示，可用 start_line=%d 继续读取]", total-endLine, endLine+1))
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// astraAgentSearchFilesTool 在工作区文本文件中按正则搜索，返回 path:line: 内容。
func astraAgentSearchFilesTool(workDir, raw string) (string, error) {
	args, rawQuery := astraAgentWorkspaceArgs(raw)
	query := astraAgentArgString(args, "", "query", "pattern", "q")
	if query == "" && rawQuery != "" && !strings.HasPrefix(strings.TrimSpace(raw), "{") {
		query = rawQuery
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return "", fmt.Errorf("search_files 需要 query 参数")
	}
	if len(query) > 240 {
		return "", fmt.Errorf("搜索表达式过长（最多 240 字符）")
	}
	rel := astraAgentArgString(args, "", "path", "dir")
	glob := astraAgentArgString(args, "", "glob", "include")
	caseSensitive := astraAgentArgBool(args, true, "case_sensitive")
	maxMatches := astraAgentArgInt(args, 40, 1, astraAgentMaxSearchMatches, "max_matches", "limit")
	expr := query
	if !caseSensitive {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return "", fmt.Errorf("搜索表达式无效：%v", err)
	}
	if glob != "" {
		if _, err := doublestar.Match(glob, "probe"); err != nil {
			return "", fmt.Errorf("glob 模式无效：%v", err)
		}
	}
	full, cleanRel, err := astraAgentWorkspaceDirPath(workDir, rel)
	if err != nil {
		return "", err
	}
	matches := make([]string, 0, maxMatches)
	filesScanned := 0
	truncated := false
	processFile := func(abs, relPath string) {
		if truncated || filesScanned >= astraAgentMaxSearchFiles {
			return
		}
		fi, e := os.Lstat(abs)
		if e != nil || !fi.Mode().IsRegular() || fi.Size() > astraAgentMaxSearchFileBytes {
			return
		}
		f, e := os.OpenFile(abs, os.O_RDONLY|openNoFollow, 0)
		if e != nil {
			return
		}
		defer f.Close()
		filesScanned++
		data := make([]byte, 0, minInt(int(fi.Size()), 4096))
		buf := make([]byte, 32*1024)
		for {
			n, rerr := f.Read(buf)
			if n > 0 {
				data = append(data, buf[:n]...)
				if len(data) > astraAgentMaxSearchFileBytes {
					return
				}
			}
			if rerr != nil {
				break
			}
		}
		if bytes.IndexByte(data, 0) >= 0 {
			return
		}
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		lineNo := 0
		for sc.Scan() {
			lineNo++
			if !truncated && re.MatchString(sc.Text()) {
				line := strings.ToValidUTF8(sc.Text(), "")
				if len(line) > 240 {
					line = line[:240] + " …"
				}
				matches = append(matches, fmt.Sprintf("%s:%d: %s", relPath, lineNo, line))
				if len(matches) >= maxMatches {
					truncated = true
					return
				}
			}
			if truncated {
				return
			}
		}
	}
	walkErr := filepath.WalkDir(full, func(abs string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if truncated || filesScanned >= astraAgentMaxSearchFiles {
			return fs.SkipAll
		}
		relToWork, relErr := filepath.Rel(workDir, abs)
		if relErr != nil {
			return nil
		}
		relPath := filepath.ToSlash(relToWork)
		if relPath == "." {
			return nil
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		depth := strings.Count(relPath, "/") + 1
		if depth == 1 && cleanRel == "" && name == "main.py" && !entry.IsDir() {
			return nil
		}
		if entry.IsDir() {
			if depth >= 6 {
				return fs.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if glob != "" {
			pattern := relPath
			if !strings.Contains(glob, "/") {
				pattern = name
			}
			if matched, _ := doublestar.Match(glob, pattern); !matched {
				return nil
			}
		}
		processFile(abs, relPath)
		return nil
	})
	if walkErr != nil {
		return "", fmt.Errorf("搜索失败：%v", walkErr)
	}
	var b strings.Builder
	target := "工作区"
	if cleanRel != "" {
		target = cleanRel
	}
	if len(matches) == 0 {
		fmt.Fprintf(&b, "在 %s 中未找到匹配「%s」（已扫描 %d 个文件）", target, query, filesScanned)
		if filesScanned >= astraAgentMaxSearchFiles {
			b.WriteString("，已达扫描上限")
		}
		return b.String(), nil
	}
	b.WriteString(fmt.Sprintf("在 %s 中找到 %d 条匹配（已扫描 %d 个文件）：\n", target, len(matches), filesScanned))
	b.WriteString(strings.Join(matches, "\n"))
	if truncated {
		b.WriteString("\n[已截断：匹配数达到上限，请缩小 path 或使用更精确的表达式]")
	}
	return b.String(), nil
}

// astraAgentLoadWorkspaceInstructions 加载 Codex 风格的分层 AGENTS 指令：
// 每个目录优先 AGENTS.override.md，其次 AGENTS.md；根目录在前，子目录按路径排序在后。
// 只读普通文件，拒绝符号链接；总预算 8000 字符，单文件最多 4000 字符。
func astraAgentLoadWorkspaceInstructions(workDir string) string {
	const maxTotal = 8000
	const maxPerFile = 4000
	type doc struct {
		rel  string
		text string
	}
	docs := make([]doc, 0, 4)
	seenDirs := map[string]bool{}
	var visitDir func(abs, rel string, depth int)
	visitDir = func(abs, rel string, depth int) {
		if depth > 3 || len(docs) >= 12 {
			return
		}
		// 同一目录下 AGENTS.override.md 优先于 AGENTS.md。
		for _, name := range []string{"AGENTS.override.md", "AGENTS.md"} {
			childRel := name
			if rel != "" {
				childRel = rel + "/" + name
			}
			data, ok, err := astraAgentReadWorkspaceRegular(workDir, childRel)
			if err != nil || !ok || len(bytes.TrimSpace(data)) == 0 {
				if name == "AGENTS.override.md" {
					continue
				}
				break
			}
			text := strings.TrimSpace(strings.ToValidUTF8(string(data), ""))
			if text != "" {
				docs = append(docs, doc{rel: childRel, text: astraTruncate(text, maxPerFile)})
			}
			break // 同目录只取优先文件
		}
		if depth >= 3 {
			return
		}
		entries, err := os.ReadDir(abs)
		if err != nil {
			return
		}
		dirs := make([]string, 0, 4)
		for _, ent := range entries {
			name := ent.Name()
			if strings.HasPrefix(name, ".") || astraAgentWorkspaceSkippedName(name) {
				continue
			}
			info, err := ent.Info()
			if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			dirs = append(dirs, name)
		}
		sort.Strings(dirs)
		for _, name := range dirs {
			childAbs := filepath.Join(abs, name)
			childRel := name
			if rel != "" {
				childRel = rel + "/" + name
			}
			if seenDirs[childRel] {
				continue
			}
			seenDirs[childRel] = true
			visitDir(childAbs, childRel, depth+1)
		}
	}
	visitDir(filepath.Clean(workDir), "", 1)
	if len(docs) == 0 {
		return ""
	}
	var b strings.Builder
	remaining := maxTotal
	for i, d := range docs {
		section := fmt.Sprintf("【%s】\n%s", d.rel, d.text)
		if i > 0 {
			section = "\n\n" + section
		}
		if remaining <= 0 {
			b.WriteString("\n\n[更多 AGENTS 指令因总长度上限未加载]")
			break
		}
		runes := []rune(section)
		if len(runes) > remaining {
			b.WriteString(string(runes[:remaining]))
			b.WriteString("\n[AGENTS 指令已截断]")
			break
		}
		b.WriteString(section)
		remaining -= len(runes)
	}
	return b.String()
}

// astraAgentPrepareSandboxWork 确保工作区目录属于沙箱用户且可读写，供 Python/Shell 瞬态服务使用。
func astraAgentPrepareSandboxWork(work string) error {
	if !strings.HasPrefix(filepath.Clean(work), astraAgentSandboxRoot+string(os.PathSeparator)) {
		return fmt.Errorf("任务工作区路径非法")
	}
	li, err := os.Lstat(work)
	if err != nil || !li.IsDir() || li.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("任务工作区不存在")
	}
	uid, gid, err := astraAgentSandboxIDs()
	if err != nil {
		return err
	}
	if err := astraAgentChown(work, uid, gid); err != nil {
		return err
	}
	_ = os.Chmod(work, 0o700)
	return nil
}

const astraAgentEgressProxyURL = "http://127.0.0.99:3128"

// astraAgentSandboxNetworkProps 让任务沙箱只能访问本机出站白名单代理：
// 原生网络被 IPAddressDeny=any 拦截，只放行 127.0.0.99:3128；代理仅允许白名单域名、80/443 与公网 IP。
func astraAgentSandboxNetworkProps(taskId int) ([]string, error) {
	proxyURL := astraAgentEgressProxyURL
	var extraProps []string
	if taskId > 0 && model.DB != nil {
		if task, err := model.GetAstraAgentTaskById(taskId); err == nil && task != nil {
			if domains := astraAgentTaskAllowlist(task); len(domains) > 0 {
				u, uerr := astraAgentTaskEgressProxyURL(task.Id, domains)
				if uerr != nil {
					return nil, uerr
				}
				proxyURL = u
			}
			// 依赖缓存按用户隔离并挂载为可写；环境/权限不满足时降级为无缓存，不阻断任务。
			if cacheDir, cerr := astraAgentEnsureDependencyCacheDir(task.UserId); cerr == nil && cacheDir != "" {
				extraProps = append(extraProps, "--property=ReadWritePaths="+cacheDir)
				extraProps = append(extraProps, astraAgentDependencyCacheEnv(cacheDir)...)
			}
		}
	}
	props := []string{
		"--property=PrivateNetwork=no",
		"--property=RestrictAddressFamilies=AF_INET AF_INET6",
		"--property=IPAddressDeny=any",
		"--property=IPAddressAllow=127.0.0.99/32",
		"--setenv=HTTP_PROXY=" + proxyURL,
		"--setenv=HTTPS_PROXY=" + proxyURL,
		"--setenv=ALL_PROXY=" + proxyURL,
		"--setenv=http_proxy=" + proxyURL,
		"--setenv=https_proxy=" + proxyURL,
		"--setenv=all_proxy=" + proxyURL,
		"--setenv=NO_PROXY=",
		"--setenv=no_proxy=",
	}
	return append(props, extraProps...), nil
}

// astraAgentRunCommand 在系统级沙箱里执行 Shell 命令（对标 Codex shell 工具）：
// 低权限用户、禁网、只读系统、仅任务工作区可写。默认 45 秒超时，可通过 JSON 参数 timeout_sec 延长到 180 秒，
// 或传 background=true 交给瞬态 systemd 服务后台运行，再用 task_output/task_stop 管理。
func astraAgentRunCommand(ctx context.Context, taskId int, work string, step int, command string) (string, []astraAgentArtifact, error) {
	args, raw := astraAgentWorkspaceArgs(command)
	cmdText := astraAgentArgString(args, raw, "command")
	background := astraAgentArgBool(args, false, "background")
	timeoutSec := astraAgentArgInt(args, astraAgentStepTimeoutSeconds, 1, 180, "timeout_sec", "timeout")
	bgTimeoutSec := astraAgentArgInt(args, 600, 30, 900, "timeout_sec", "timeout")
	if timeoutSec <= 0 {
		timeoutSec = astraAgentStepTimeoutSeconds
	}
	command = strings.TrimSpace(cmdText)
	if command == "" {
		return "", nil, fmt.Errorf("命令为空")
	}
	if len(command) > astraAgentMaxCommandChars {
		return "", nil, fmt.Errorf("命令过长（最多 %d 字符）", astraAgentMaxCommandChars)
	}
	if strings.ContainsRune(command, 0) {
		return "", nil, fmt.Errorf("命令包含非法字符")
	}
	if err := astraAgentPrepareSandboxWork(work); err != nil {
		return "", nil, err
	}
	if background {
		if backend, berr := astraAgentSandboxBackendName(); berr == nil && backend == "docker" {
			return "", nil, fmt.Errorf("远程 Docker 沙箱不支持后台任务（请使用前台 timeout_sec 或切换 bwrap/systemd 后端）")
		}
		out, err := astraAgentStartBackgroundCommand(ctx, taskId, work, command, bgTimeoutSec)
		return out, nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec+5)*time.Second)
	defer cancel()
	props := []string{
		"--wait", "--collect", "--pipe", "--quiet",
		"--property=User=" + astraAgentSandboxUserName(),
		"--property=Group=" + astraAgentSandboxUserName(),
		"--property=PrivateDevices=yes",
		"--property=PrivateTmp=yes",
		"--property=NoNewPrivileges=yes",
		"--property=ProtectSystem=strict",
		"--property=ProtectHome=yes",
		"--property=ProtectKernelTunables=yes",
		"--property=ProtectKernelModules=yes",
		"--property=ProtectControlGroups=yes",
		"--property=ProtectClock=yes",
		"--property=RestrictSUIDSGID=yes",
		"--property=RestrictRealtime=yes",
		"--property=LockPersonality=yes",
		"--property=RestrictNamespaces=yes",
		"--property=CapabilityBoundingSet=",
		"--property=ReadWritePaths=" + work,
		"--property=WorkingDirectory=" + work,
		"--property=MemoryMax=512M",
		"--property=MemorySwapMax=0",
		"--property=CPUQuota=100%",
		"--property=TasksMax=64",
		fmt.Sprintf("--property=RuntimeMaxSec=%ds", timeoutSec),
		"--setenv=PATH=/usr/local/bin:/usr/bin:/bin",
		"--setenv=LC_ALL=C.UTF-8",
		"--setenv=LANG=C.UTF-8",
		"--setenv=HOME=" + work,
		"--setenv=TMPDIR=" + work,
		"--setenv=BASH_ENV=/dev/null",
	}
	backend, berr := astraAgentSandboxBackendName()
	if berr != nil {
		return "", nil, berr
	}
	cleanupID := ""
	if backend == "docker" {
		if err := astraAgentDockerTaskNetworkAllowed(taskId); err != nil {
			return "", nil, err
		}
	} else {
		netProps, nerr := astraAgentSandboxNetworkProps(taskId)
		if nerr != nil {
			return "", nil, nerr
		}
		props = append(props, netProps...)
	}
	exe, cmdArgs, cleanupID, werr := astraAgentSandboxExecCommand(work, timeoutSec, cleanupID, props, []string{"/bin/bash", "-c", command})
	if werr != nil {
		return "", nil, werr
	}
	if cleanupID != "" {
		defer astraAgentDockerStopContainer(cleanupID)
	}
	cmd := exec.CommandContext(cctx, exe, cmdArgs...)
	cmd.Dir = work
	buf := &astraLimitedBuffer{limit: astraAgentMaxOutputBytes}
	cmd.Stdout = buf
	cmd.Stderr = buf
	runErr := cmd.Run()
	out := strings.TrimSpace(buf.String())
	if cctx.Err() == context.DeadlineExceeded {
		out += fmt.Sprintf("\n[执行超时：%d 秒，进程已终止]", timeoutSec)
	} else if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			out += fmt.Sprintf("\n[退出码：%d]", ee.ExitCode())
		} else if out == "" {
			out += "\n[执行失败：" + runErr.Error() + "]"
		}
	} else if out == "" {
		out = "[命令执行成功，无输出]"
	}
	out = astraTruncate(out, 8000)
	files, skipped := astraAgentReadWorkspaceFiles(work)
	arts := make([]astraAgentArtifact, 0, len(files))
	for _, f := range files {
		a, err := astraAgentSaveArtifact(taskId, f.Name, f.Data)
		if err != nil {
			skipped = true
			continue
		}
		a.Step = step
		arts = append(arts, a)
	}
	if skipped {
		out += "\n[部分产物因类型、数量或总大小超出限制未保存]"
	}
	if !utf8.ValidString(out) {
		out = strings.ToValidUTF8(out, "")
	}
	return out, arts, nil
}

// ---------- 后台命令生命周期（对标 Codex 后台 Shell：run_command background + task_output/task_stop） ----------

type astraAgentBgProc struct {
	ID        string `json:"id"`
	TaskID    int    `json:"task_id"`
	Unit      string `json:"unit"`
	LogRel    string `json:"log_rel"`
	StartedAt int64  `json:"started_at"`
}

var (
	astraAgentBgMu    sync.Mutex
	astraAgentBgProcs = map[string]*astraAgentBgProc{}
)

func astraAgentShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

func astraAgentBgMapKey(taskId int, id string) string {
	return strconv.Itoa(taskId) + "|" + strings.TrimSpace(id)
}

func astraAgentBgValidID(id string) bool {
	if id == "" || len(id) > 40 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

func astraAgentBgUnit(taskId int, id string) string {
	return fmt.Sprintf("astra-agent-bg-t%d-%s", taskId, id)
}

func astraAgentBgDirSafe(work string) (string, error) {
	bgDir := filepath.Join(work, ".astra_bg")
	li, err := os.Lstat(bgDir)
	if err != nil {
		return "", err
	}
	if !li.IsDir() || li.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("后台任务目录异常")
	}
	return bgDir, nil
}

func astraAgentEnsureBgDir(work string, uid, gid int) (string, error) {
	bgDir := filepath.Join(work, ".astra_bg")
	if bi, e := os.Lstat(bgDir); e == nil {
		if !bi.IsDir() || bi.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("后台任务目录异常")
		}
	} else if os.IsNotExist(e) {
		if e := os.Mkdir(bgDir, 0o700); e != nil && !os.IsExist(e) {
			return "", fmt.Errorf("创建后台任务目录失败：%w", e)
		}
	} else {
		return "", fmt.Errorf("检查后台任务目录失败：%w", e)
	}
	if bi, e := os.Lstat(bgDir); e != nil || !bi.IsDir() || bi.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("后台任务目录异常")
	}
	_ = astraAgentChown(bgDir, uid, gid)
	_ = os.Chmod(bgDir, 0o700)
	return bgDir, nil
}

// astraAgentBgMetaPath 返回后台任务元数据路径；调用方须先确保 .astra_bg 是真实目录而非符号链接。
func astraAgentBgMetaPath(work, id string) string {
	return filepath.Join(work, ".astra_bg", id+".json")
}

func astraAgentBgMetaWrite(work string, p *astraAgentBgProc) error {
	if p == nil || !astraAgentBgValidID(p.ID) {
		return fmt.Errorf("后台任务 ID 非法")
	}
	if _, err := astraAgentBgDirSafe(work); err != nil {
		return err
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	metaPath := astraAgentBgMetaPath(work, p.ID)
	tmp := fmt.Sprintf("%s.tmp-%d-%d", metaPath, os.Getpid(), time.Now().UnixNano())
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY|openNoFollow, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmp)
		if werr != nil {
			return werr
		}
		return cerr
	}
	if err := os.Rename(tmp, metaPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func astraAgentBgMetaRead(work string, taskId int, id string) (*astraAgentBgProc, error) {
	if !astraAgentBgValidID(id) {
		return nil, fmt.Errorf("后台任务 ID 非法")
	}
	if _, err := astraAgentBgDirSafe(work); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(astraAgentBgMetaPath(work, id), os.O_RDONLY|openNoFollow, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > 8192 {
		return nil, fmt.Errorf("后台任务元数据异常")
	}
	data, err := io.ReadAll(io.LimitReader(f, 8193))
	if err != nil || len(data) > 8192 {
		return nil, fmt.Errorf("读取后台任务元数据失败")
	}
	var p astraAgentBgProc
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("后台任务元数据无效")
	}
	if p.ID != id || p.TaskID != taskId || p.Unit != astraAgentBgUnit(taskId, id) ||
		p.LogRel != ".astra_bg/"+id+".log" || p.StartedAt <= 0 {
		return nil, fmt.Errorf("后台任务元数据无效")
	}
	return &p, nil
}

func astraAgentBgMetaDelete(work, id string) {
	if !astraAgentBgValidID(id) {
		return
	}
	if _, err := astraAgentBgDirSafe(work); err != nil {
		return
	}
	_ = os.Remove(astraAgentBgMetaPath(work, id))
}

func astraAgentBgNextIDLocked(taskId int, bgDir string) string {
	prefix := strconv.Itoa(taskId) + "-"
	maxSeq := 0
	parse := func(name string) {
		if !strings.HasPrefix(name, prefix) {
			return
		}
		rest := strings.TrimPrefix(name, prefix)
		if rest == "" || len(rest) > 9 {
			return
		}
		n, err := strconv.Atoi(rest)
		if err == nil && n > maxSeq {
			maxSeq = n
		}
	}
	if entries, err := os.ReadDir(bgDir); err == nil {
		for _, ent := range entries {
			name := ent.Name()
			for _, ext := range []string{".json", ".log", ".sh"} {
				if strings.HasSuffix(name, ext) {
					parse(strings.TrimSuffix(name, ext))
					break
				}
			}
		}
	}
	for _, p := range astraAgentBgProcs {
		if p != nil && p.TaskID == taskId {
			parse(p.ID)
		}
	}
	return prefix + strconv.Itoa(maxSeq+1)
}

func astraAgentBgTail(path string, maxChars int) string {
	if maxChars <= 0 {
		maxChars = 6000
	}
	if di, err := os.Lstat(filepath.Dir(path)); err != nil || !di.IsDir() || di.Mode()&os.ModeSymlink != 0 {
		return ""
	}
	f, err := os.OpenFile(path, os.O_RDONLY|openNoFollow, 0)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return ""
	}
	const maxBytes = 64 * 1024
	size := st.Size()
	start := int64(0)
	if size > maxBytes {
		start = size - maxBytes
	}
	if _, err := f.Seek(start, io.SeekStart); err == nil {
		// 读取逻辑在下方统一处理
	}
	buf := make([]byte, maxBytes)
	n, _ := f.Read(buf)
	text := strings.ToValidUTF8(string(buf[:n]), "")
	runes := []rune(text)
	if len(runes) > maxChars {
		runes = runes[len(runes)-maxChars:]
		text = "…" + string(runes)
	}
	return strings.TrimSpace(text)
}

func astraAgentStartBackgroundCommand(ctx context.Context, taskId int, work, command string, timeoutSec int) (string, error) {
	if backend, err := astraAgentSandboxBackendName(); err == nil && backend == "docker" {
		return "", fmt.Errorf("远程 Docker 沙箱不支持后台任务（请使用前台 timeout_sec 或切换 bwrap/systemd 后端）")
	}
	// 后台任务最长运行 15 分钟，避免孤儿进程长期占用资源。
	if timeoutSec < 30 {
		timeoutSec = 30
	}
	if timeoutSec > 900 {
		timeoutSec = 900
	}
	uid, gid, err := astraAgentSandboxIDs()
	if err != nil {
		return "", err
	}
	bgDir, err := astraAgentEnsureBgDir(work, uid, gid)
	if err != nil {
		return "", err
	}
	astraAgentBgMu.Lock()
	id := astraAgentBgNextIDLocked(taskId, bgDir)
	astraAgentBgMu.Unlock()
	unit := astraAgentBgUnit(taskId, id)
	scriptPath := filepath.Join(bgDir, id+".sh")
	script := "#!/bin/bash\nset -o pipefail\n" + command + "\n"
	sf, err := os.OpenFile(scriptPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY|openNoFollow, 0o700)
	if err != nil {
		return "", fmt.Errorf("写入后台脚本失败：%w", err)
	}
	_, werr := sf.WriteString(script)
	cerr := sf.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(scriptPath)
		if werr != nil {
			return "", fmt.Errorf("写入后台脚本失败：%w", werr)
		}
		return "", fmt.Errorf("写入后台脚本失败：%w", cerr)
	}
	_ = astraAgentChown(scriptPath, uid, gid)
	if err := os.Chmod(scriptPath, 0o700); err != nil {
		_ = os.Remove(scriptPath)
		return "", fmt.Errorf("设置后台脚本权限失败：%w", err)
	}
	props := []string{
		"--collect", "--quiet", "--unit=" + unit,
		"--property=User=" + astraAgentSandboxUserName(),
		"--property=Group=" + astraAgentSandboxUserName(),
		"--property=PrivateDevices=yes",
		"--property=PrivateTmp=yes",
		"--property=NoNewPrivileges=yes",
		"--property=ProtectSystem=strict",
		"--property=ProtectHome=yes",
		"--property=ProtectKernelTunables=yes",
		"--property=ProtectKernelModules=yes",
		"--property=ProtectControlGroups=yes",
		"--property=ProtectClock=yes",
		"--property=RestrictSUIDSGID=yes",
		"--property=RestrictRealtime=yes",
		"--property=LockPersonality=yes",
		"--property=RestrictNamespaces=yes",
		"--property=CapabilityBoundingSet=",
		"--property=ReadWritePaths=" + work,
		"--property=WorkingDirectory=" + work,
		"--property=MemoryMax=512M",
		"--property=MemorySwapMax=0",
		"--property=CPUQuota=100%",
		"--property=TasksMax=64",
		fmt.Sprintf("--property=RuntimeMaxSec=%ds", timeoutSec),
		"--setenv=PATH=/usr/local/bin:/usr/bin:/bin",
		"--setenv=LC_ALL=C.UTF-8",
		"--setenv=LANG=C.UTF-8",
		"--setenv=HOME=" + work,
		"--setenv=TMPDIR=" + work,
		"--setenv=BASH_ENV=/dev/null",
	}
	netProps, nerr := astraAgentSandboxNetworkProps(taskId)
	if nerr != nil {
		_ = os.Remove(scriptPath)
		return "", nerr
	}
	props = append(props, netProps...)
	bgShell := "exec /bin/bash " + astraAgentShellQuote(".astra_bg/"+id+".sh") + " > " + astraAgentShellQuote(".astra_bg/"+id+".log") + " 2>&1"
	props, finalArgs, werr := astraAgentContainerWrap(work, props, []string{"/bin/bash", "-c", bgShell})
	if werr != nil {
		_ = os.Remove(scriptPath)
		return "", werr
	}
	startCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(startCtx, "systemd-run", append(props, finalArgs...)...)
	cmd.Dir = work
	outBytes, runErr := cmd.CombinedOutput()
	if runErr != nil {
		_ = os.Remove(scriptPath)
		return "", fmt.Errorf("启动后台任务失败：%v %s", runErr, astraTruncate(strings.TrimSpace(string(outBytes)), 300))
	}
	proc := &astraAgentBgProc{
		ID: id, TaskID: taskId, Unit: unit, LogRel: ".astra_bg/" + id + ".log", StartedAt: time.Now().Unix(),
	}
	if err := astraAgentBgMetaWrite(work, proc); err != nil {
		cctx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = exec.CommandContext(cctx, "systemctl", "stop", "--", unit).Run()
		stopCancel()
		_ = os.Remove(scriptPath)
		return "", fmt.Errorf("保存后台任务状态失败：%w", err)
	}
	astraAgentBgMu.Lock()
	astraAgentBgProcs[astraAgentBgMapKey(taskId, id)] = proc
	astraAgentBgMu.Unlock()
	return fmt.Sprintf("[后台任务已启动] bg_id=%s 状态=running，最长运行 %d 秒。输出会写入工作区 .astra_bg/%s.log。请不要立刻重复启动同一命令；稍候调用 task_output {\"bg_id\":\"%s\"} 查看输出与状态，必要时用 task_stop {\"bg_id\":\"%s\"} 终止。", id, timeoutSec, id, id, id), nil
}

func astraAgentBgLookup(taskId int, work, rawID string) (*astraAgentBgProc, error) {
	id := strings.TrimSpace(rawID)
	if !astraAgentBgValidID(id) {
		return nil, fmt.Errorf("需要有效的 bg_id（例如 3 或 12-1）")
	}
	astraAgentBgMu.Lock()
	p := astraAgentBgProcs[astraAgentBgMapKey(taskId, id)]
	astraAgentBgMu.Unlock()
	if p != nil {
		return p, nil
	}
	if work != "" {
		if loaded, err := astraAgentBgMetaRead(work, taskId, id); err == nil && loaded != nil {
			astraAgentBgMu.Lock()
			astraAgentBgProcs[astraAgentBgMapKey(taskId, id)] = loaded
			astraAgentBgMu.Unlock()
			return loaded, nil
		}
	}
	return nil, fmt.Errorf("未找到后台任务 bg_id=%s（可能属于其他任务或已清理）", id)
}

func astraAgentBgAllForTask(taskId int, work string) []*astraAgentBgProc {
	seen := map[string]*astraAgentBgProc{}
	astraAgentBgMu.Lock()
	for _, p := range astraAgentBgProcs {
		if p != nil && p.TaskID == taskId {
			seen[p.ID] = p
		}
	}
	astraAgentBgMu.Unlock()
	if work != "" {
		if bgDir, err := astraAgentBgDirSafe(work); err == nil {
			if entries, err := os.ReadDir(bgDir); err == nil {
				for _, ent := range entries {
					if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
						continue
					}
					id := strings.TrimSuffix(ent.Name(), ".json")
					if !astraAgentBgValidID(id) {
						continue
					}
					if _, ok := seen[id]; ok {
						continue
					}
					if p, err := astraAgentBgMetaRead(work, taskId, id); err == nil && p != nil {
						seen[id] = p
					}
				}
			}
		}
	}
	out := make([]*astraAgentBgProc, 0, len(seen))
	for _, p := range seen {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].StartedAt != out[j].StartedAt {
			return out[i].StartedAt < out[j].StartedAt
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func astraAgentBgState(ctx context.Context, unit string) (string, string) {
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "systemctl", "show", "-p", "ActiveState", "-p", "ExecMainStatus", "--", unit).CombinedOutput()
	if err != nil {
		return "unknown", strings.TrimSpace(string(out))
	}
	state := ""
	exit := ""
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "ActiveState=") {
			state = strings.TrimPrefix(line, "ActiveState=")
		} else if strings.HasPrefix(line, "ExecMainStatus=") {
			exit = strings.TrimPrefix(line, "ExecMainStatus=")
		}
	}
	if state == "" {
		state = "inactive"
	}
	return state, exit
}

func astraAgentTaskOutput(ctx context.Context, taskId int, work string, step int, inputStr string) (string, []astraAgentArtifact, error) {
	args, raw := astraAgentWorkspaceArgs(inputStr)
	id := astraAgentArgString(args, raw, "bg_id", "task_id", "id")
	proc, err := astraAgentBgLookup(taskId, work, id)
	if err != nil {
		return "", nil, err
	}
	maxChars := astraAgentArgInt(args, 6000, 500, 16000, "max_chars")
	state, exit := astraAgentBgState(ctx, proc.Unit)
	logTail := astraAgentBgTail(filepath.Join(work, proc.LogRel), maxChars)
	active := state == "active" || state == "activating" || state == "deactivating"
	var b strings.Builder
	fmt.Fprintf(&b, "[后台任务 bg_id=%s] 状态=%s", proc.ID, state)
	if strings.TrimSpace(exit) != "" && exit != "0" && !active {
		fmt.Fprintf(&b, "（退出码 %s）", exit)
	}
	fmt.Fprintf(&b, "，日志文件 %s\n", proc.LogRel)
	if logTail != "" {
		b.WriteString(logTail)
	} else if active {
		b.WriteString("（暂无输出，任务仍在运行；请稍后再次调用 task_output）")
	} else {
		b.WriteString("（无输出）")
	}
	var arts []astraAgentArtifact
	if !active {
		files, skipped := astraAgentReadWorkspaceFiles(work)
		names := make([]string, 0, len(files))
		for _, f := range files {
			a, aerr := astraAgentSaveArtifact(taskId, f.Name, f.Data)
			if aerr != nil {
				skipped = true
				continue
			}
			a.Step = step
			arts = append(arts, a)
			names = append(names, a.Name)
		}
		if len(names) > 0 {
			b.WriteString("\n[已保存产物：" + strings.Join(names, "、") + "]")
		}
		if skipped {
			b.WriteString("\n[部分产物因类型、数量或总大小超出限制未保存]")
		}
	}
	return strings.TrimSpace(b.String()), arts, nil
}

func astraAgentTaskStop(taskId int, work, inputStr string) (string, error) {
	args, raw := astraAgentWorkspaceArgs(inputStr)
	id := astraAgentArgString(args, raw, "bg_id", "task_id", "id")
	proc, err := astraAgentBgLookup(taskId, work, id)
	if err != nil {
		return "", err
	}
	cctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if state, _ := astraAgentBgState(cctx, proc.Unit); state == "active" || state == "activating" || state == "deactivating" {
		if out, serr := exec.CommandContext(cctx, "systemctl", "stop", "--", proc.Unit).CombinedOutput(); serr != nil {
			return "", fmt.Errorf("停止后台任务失败：%v %s", serr, astraTruncate(strings.TrimSpace(string(out)), 200))
		}
	}
	astraAgentBgMu.Lock()
	delete(astraAgentBgProcs, astraAgentBgMapKey(taskId, proc.ID))
	astraAgentBgMu.Unlock()
	astraAgentBgMetaDelete(work, proc.ID)
	return fmt.Sprintf("[后台任务已停止] bg_id=%s（%s）", proc.ID, proc.Unit), nil
}

// astraAgentStopAllBgForTask 在任务结束、失败、取消或 Worker 重启后，根据内存与工作区元数据清理该任务遗留的后台 unit。
func astraAgentStopAllBgForTask(taskId int, work string) {
	procs := astraAgentBgAllForTask(taskId, work)
	for _, p := range procs {
		cctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		_ = exec.CommandContext(cctx, "systemctl", "stop", "--", p.Unit).Run()
		cancel()
		astraAgentBgMu.Lock()
		delete(astraAgentBgProcs, astraAgentBgMapKey(taskId, p.ID))
		astraAgentBgMu.Unlock()
		if work != "" {
			astraAgentBgMetaDelete(work, p.ID)
		}
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
