package controller

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
)

var (
	xjRepoMapGoFunc  = regexp.MustCompile(`^func\s+(?:\([^)]*\)\s*)?([A-Za-z_]\w*)\s*\(`)
	xjRepoMapGoType  = regexp.MustCompile(`^type\s+([A-Za-z_]\w*)\s+`)
	xjRepoMapPyDef   = regexp.MustCompile(`^\s*(?:async\s+)?def\s+([A-Za-z_]\w*)\s*\(`)
	xjRepoMapPyClass = regexp.MustCompile(`^\s*class\s+([A-Za-z_]\w*)`)
	xjRepoMapJSFunc  = regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s+([A-Za-z_$][\w$]*)\s*\(`)
	xjRepoMapJSClass = regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][\w$]*)`)
	xjRepoMapJSArrow = regexp.MustCompile(`^\s*(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*(?:async\s*)?\(`)
	xjRepoMapRsFn    = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?fn\s+([A-Za-z_]\w*)`)
	xjRepoMapRsType  = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(struct|enum|trait)\s+([A-Za-z_]\w*)`)
	xjRepoMapRbDef   = regexp.MustCompile(`^\s*def\s+([A-Za-z_]\w*[!?=]?)`)
)

type xjRepoMapSymbol struct {
	Line int
	Text string
}

type xjRepoMapFile struct {
	Path    string
	Lines   int
	Symbols []xjRepoMapSymbol
}

func xjAgentRepoMapTool(workDir, raw string) (string, error) {
	args, rawPath := xjAgentWorkspaceArgs(raw)
	rel := xjAgentArgString(args, rawPath, "path", "dir", "directory")
	full, cleanRel, err := xjAgentWorkspaceDirPath(workDir, rel)
	if err != nil {
		return "", err
	}
	maxFiles := xjAgentArgInt(args, 300, 1, 1000, "max_files", "files", "limit")
	maxSymbols := xjAgentArgInt(args, 120, 1, 500, "max_symbols", "symbols")
	files := make([]xjRepoMapFile, 0, 32)
	truncated := false
	totalSymbols := 0
	var walk func(abs, relDir string)
	walk = func(abs, relDir string) {
		if truncated || len(files) >= maxFiles {
			truncated = true
			return
		}
		entries, e := os.ReadDir(abs)
		if e != nil {
			return
		}
		// 稳定输出：目录与文件按名称排序。
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, ent := range entries {
			if truncated {
				return
			}
			name := ent.Name()
			if xjAgentWorkspaceSkippedName(name) {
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
			if info.IsDir() {
				if !xjRepoMapSkipDir(name) {
					walk(filepath.Join(abs, name), childRel)
				}
				continue
			}
			if !info.Mode().IsRegular() || !xjRepoMapSupported(name) || info.Size() > xjAgentMaxReadFileBytes {
				continue
			}
			if len(files) >= maxFiles {
				truncated = true
				return
			}
			data, e := os.ReadFile(filepath.Join(abs, name))
			if e != nil || !isTextLikeRepoFile(data) {
				continue
			}
			lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
			var syms []xjRepoMapSymbol
			for i, line := range lines {
				if s, ok := xjRepoMapExtractSymbol(name, line); ok {
					if totalSymbols >= maxSymbols {
						truncated = true
						break
					}
					totalSymbols++
					syms = append(syms, xjRepoMapSymbol{Line: i + 1, Text: s})
				}
			}
			if len(syms) > 0 || xjRepoMapAlwaysList(name) {
				files = append(files, xjRepoMapFile{Path: childRel, Lines: len(lines), Symbols: syms})
			}
		}
	}
	walk(full, cleanRel)
	var b strings.Builder
	head := "工作区仓库地图"
	if cleanRel != "" {
		head += "：" + cleanRel
	}
	b.WriteString(fmt.Sprintf("%s（%d 个源码/配置文件，%d 个符号，最多 %d 文件 / %d 符号）：\n", head, len(files), totalSymbols, maxFiles, maxSymbols))
	if len(files) == 0 {
		b.WriteString("（未发现可识别的源码文件，可用 list_files 查看目录）")
		return b.String(), nil
	}
	for _, f := range files {
		b.WriteString(fmt.Sprintf("\n%s (%d 行)", f.Path, f.Lines))
		if len(f.Symbols) == 0 {
			b.WriteString("\n")
			continue
		}
		b.WriteString("\n")
		for _, s := range f.Symbols {
			b.WriteString(fmt.Sprintf("  %d: %s\n", s.Line, s.Text))
		}
	}
	if truncated {
		b.WriteString("\n[已截断：可缩小 path 或降低 max_files / max_symbols 查看更细结果]")
	}
	return strings.TrimSpace(b.String()), nil
}

func xjRepoMapSkipDir(name string) bool {
	switch strings.ToLower(name) {
	case "node_modules", "vendor", "dist", "build", "target", "coverage", "__pycache__", ".git", ".next", ".cache":
		return true
	}
	return strings.HasPrefix(name, ".")
}

func xjRepoMapSupported(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".go", ".py", ".js", ".jsx", ".ts", ".tsx", ".rs", ".rb", ".java", ".kt", ".kts", ".swift", ".c", ".cc", ".cpp", ".h", ".hpp", ".cs", ".php", ".vue", ".svelte", ".sh", ".json", ".yaml", ".yml", ".toml", ".md":
		return true
	}
	return false
}

func xjRepoMapAlwaysList(name string) bool {
	switch strings.ToLower(filepath.Base(name)) {
	case "go.mod", "package.json", "pyproject.toml", "requirements.txt", "dockerfile", "makefile", "readme.md":
		return true
	}
	return strings.HasSuffix(strings.ToLower(name), ".json") || strings.HasSuffix(strings.ToLower(name), ".yaml") || strings.HasSuffix(strings.ToLower(name), ".yml")
}

func isTextLikeRepoFile(data []byte) bool {
	limit := len(data)
	if limit > 4096 {
		limit = 4096
	}
	for _, c := range data[:limit] {
		if c == 0 {
			return false
		}
	}
	return true
}

func xjRepoMapExtractSymbol(filename, line string) (string, bool) {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".go":
		if m := xjRepoMapGoFunc.FindStringSubmatch(line); m != nil {
			return "func " + m[1], true
		}
		if m := xjRepoMapGoType.FindStringSubmatch(line); m != nil {
			return "type " + m[1], true
		}
	case ".py":
		if m := xjRepoMapPyClass.FindStringSubmatch(line); m != nil {
			return "class " + m[1], true
		}
		if m := xjRepoMapPyDef.FindStringSubmatch(line); m != nil {
			return "def " + m[1], true
		}
	case ".js", ".jsx", ".ts", ".tsx", ".vue", ".svelte":
		if m := xjRepoMapJSClass.FindStringSubmatch(line); m != nil {
			return "class " + m[1], true
		}
		if m := xjRepoMapJSFunc.FindStringSubmatch(line); m != nil {
			return "function " + m[1], true
		}
		if m := xjRepoMapJSArrow.FindStringSubmatch(line); m != nil {
			return "const " + m[1] + "()", true
		}
	case ".rs":
		if m := xjRepoMapRsType.FindStringSubmatch(line); m != nil {
			return m[1] + " " + m[2], true
		}
		if m := xjRepoMapRsFn.FindStringSubmatch(line); m != nil {
			return "fn " + m[1], true
		}
	case ".rb":
		if m := xjRepoMapRbDef.FindStringSubmatch(line); m != nil {
			return "def " + m[1], true
		}
	}
	return "", false
}

// xjRepoMapSymbolParts 把 repo_map 提取出的展示文本拆分为 kind 与 name。
func xjRepoMapSymbolParts(display string) (string, string) {
	fields := strings.Fields(strings.TrimSpace(display))
	if len(fields) < 2 {
		return "", ""
	}
	kind := strings.ToLower(fields[0])
	name := fields[len(fields)-1]
	name = strings.TrimSuffix(name, "()")
	return kind, name
}

func xjAgentFindSymbolTool(workDir, raw string) (string, error) {
	args, rawQuery := xjAgentWorkspaceArgs(raw)
	query := xjAgentArgString(args, "", "query", "symbol", "name", "q")
	if query == "" && rawQuery != "" && !strings.HasPrefix(strings.TrimSpace(raw), "{") {
		query = rawQuery
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return "", fmt.Errorf("find_symbol 需要 query 参数")
	}
	if len(query) > 200 {
		return "", fmt.Errorf("符号名过长（最多 200 字符）")
	}
	rel := xjAgentArgString(args, "", "path", "dir", "directory")
	kindFilter := strings.ToLower(strings.TrimSpace(xjAgentArgString(args, "", "kind", "type")))
	exact := xjAgentArgBool(args, false, "exact")
	caseSensitive := xjAgentArgBool(args, false, "case_sensitive")
	maxResults := xjAgentArgInt(args, 80, 1, 200, "max_results", "limit")
	full, cleanRel, err := xjAgentWorkspaceDirPath(workDir, rel)
	if err != nil {
		return "", err
	}
	needle := strings.ToLower(query)
	matches := make([]string, 0, maxResults)
	filesScanned := 0
	truncated := false
	var walk func(abs, relDir string)
	walk = func(abs, relDir string) {
		if truncated || filesScanned >= xjAgentMaxSearchFiles {
			return
		}
		entries, e := os.ReadDir(abs)
		if e != nil {
			return
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, ent := range entries {
			if truncated || filesScanned >= xjAgentMaxSearchFiles {
				return
			}
			name := ent.Name()
			if xjAgentWorkspaceSkippedName(name) {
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
			if info.IsDir() {
				if !xjRepoMapSkipDir(name) {
					walk(filepath.Join(abs, name), childRel)
				}
				continue
			}
			if !info.Mode().IsRegular() || !xjRepoMapSupported(name) || info.Size() > xjAgentMaxReadFileBytes {
				continue
			}
			data, e := os.ReadFile(filepath.Join(abs, name))
			if e != nil || !isTextLikeRepoFile(data) {
				continue
			}
			filesScanned++
			lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
			for i, line := range lines {
				display, ok := xjRepoMapExtractSymbol(name, line)
				if !ok {
					continue
				}
				kind, symName := xjRepoMapSymbolParts(display)
				if symName == "" {
					continue
				}
				if kindFilter != "" && !strings.Contains(kind, kindFilter) {
					continue
				}
				cmpName, cmpQuery := symName, query
				if !caseSensitive {
					cmpName, cmpQuery = strings.ToLower(symName), needle
				}
				if exact {
					if cmpName != cmpQuery {
						continue
					}
				} else if !strings.Contains(cmpName, cmpQuery) {
					continue
				}
				if len(matches) >= maxResults {
					truncated = true
					return
				}
				matches = append(matches, fmt.Sprintf("%s:%d: %s", childRel, i+1, display))
			}
		}
	}
	walk(full, cleanRel)
	head := fmt.Sprintf("符号搜索结果：%q", query)
	if cleanRel != "" {
		head += "（目录 " + cleanRel + "）"
	}
	if kindFilter != "" {
		head += "（kind~" + kindFilter + "）"
	}
	if len(matches) == 0 {
		return head + "\n（未找到匹配的定义，可尝试更短的关键词或去掉 kind 限制）", nil
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("%s（%d 个结果，扫描 %d 个文件，最多 %d 个）：\n", head, len(matches), filesScanned, maxResults))
	b.WriteString(strings.Join(matches, "\n"))
	if truncated {
		b.WriteString("\n[已截断：可缩小 path 或提高 max_results]")
	}
	return strings.TrimSpace(b.String()), nil
}

func xjAgentFindReferencesTool(workDir, raw string) (string, error) {
	args, rawQuery := xjAgentWorkspaceArgs(raw)
	query := xjAgentArgString(args, "", "query", "symbol", "name", "q")
	if query == "" && rawQuery != "" && !strings.HasPrefix(strings.TrimSpace(raw), "{") {
		query = rawQuery
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return "", fmt.Errorf("find_references 需要 query 参数")
	}
	re, err := regexp.Compile(`(^|[^A-Za-z0-9_$])` + regexp.QuoteMeta(query) + `($|[^A-Za-z0-9_$])`)
	if err != nil {
		return "", fmt.Errorf("引用查询无效：%v", err)
	}
	rel := xjAgentArgString(args, "", "path", "dir", "directory")
	glob := xjAgentArgString(args, "", "glob", "include")
	caseSensitive := xjAgentArgBool(args, true, "case_sensitive")
	maxResults := xjAgentArgInt(args, 100, 1, 300, "max_results", "limit")
	if glob != "" {
		if _, err := filepath.Match(glob, "probe"); err != nil {
			return "", fmt.Errorf("glob 模式无效：%v", err)
		}
	}
	full, cleanRel, err := xjAgentWorkspaceDirPath(workDir, rel)
	if err != nil {
		return "", err
	}
	expr := re
	if !caseSensitive {
		expr = regexp.MustCompile(`(?i)` + re.String())
	}
	matches := make([]string, 0, maxResults)
	filesScanned := 0
	totalMatches := 0
	truncated := false
	var walk func(abs, relDir string)
	walk = func(abs, relDir string) {
		if truncated || filesScanned >= xjAgentMaxSearchFiles {
			return
		}
		entries, e := os.ReadDir(abs)
		if e != nil {
			return
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, ent := range entries {
			if truncated || filesScanned >= xjAgentMaxSearchFiles {
				return
			}
			name := ent.Name()
			if xjAgentWorkspaceSkippedName(name) {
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
			if info.IsDir() {
				if !xjRepoMapSkipDir(name) {
					walk(filepath.Join(abs, name), childRel)
				}
				continue
			}
			if !info.Mode().IsRegular() || info.Size() > xjAgentMaxSearchFileBytes {
				continue
			}
			if glob != "" {
				matched := false
				if strings.Contains(glob, "/") {
					matched, _ = filepath.Match(glob, childRel)
				} else {
					matched, _ = filepath.Match(glob, filepath.Base(childRel))
				}
				if !matched {
					continue
				}
			}
			f, e := os.OpenFile(filepath.Join(abs, name), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
			if e != nil {
				continue
			}
			data, rerr := io.ReadAll(io.LimitReader(f, xjAgentMaxSearchFileBytes+1))
			_ = f.Close()
			if rerr != nil || len(data) > xjAgentMaxSearchFileBytes || bytes.IndexByte(data[:minInt(len(data), 4096)], 0) >= 0 {
				continue
			}
			filesScanned++
			lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
			for i, line := range lines {
				if !expr.MatchString(line) {
					continue
				}
				totalMatches++
				if len(matches) >= maxResults {
					truncated = true
					return
				}
				snippet := strings.TrimSpace(line)
				if len(snippet) > 240 {
					snippet = snippet[:240] + "…"
				}
				matches = append(matches, fmt.Sprintf("%s:%d: %s", childRel, i+1, snippet))
			}
		}
	}
	walk(full, cleanRel)
	head := fmt.Sprintf("引用搜索结果：%s", query)
	if cleanRel != "" {
		head += "（目录 " + cleanRel + "）"
	}
	if len(matches) == 0 {
		return head + fmt.Sprintf("\n（未找到引用，扫描 %d 个文件）", filesScanned), nil
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("%s（显示 %d 处，共匹配 %d 处，扫描 %d 个文件，最多 %d 条）：\n", head, len(matches), totalMatches, filesScanned, maxResults))
	b.WriteString(strings.Join(matches, "\n"))
	if truncated {
		b.WriteString("\n[已截断：可缩小 path、增加 glob 或提高 max_results]")
	}
	return strings.TrimSpace(b.String()), nil
}
