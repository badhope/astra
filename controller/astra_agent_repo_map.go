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
)

var (
	astraRepoMapGoFunc  = regexp.MustCompile(`^func\s+(?:\([^)]*\)\s*)?([A-Za-z_]\w*)\s*\(`)
	astraRepoMapGoType  = regexp.MustCompile(`^type\s+([A-Za-z_]\w*)\s+`)
	astraRepoMapPyDef   = regexp.MustCompile(`^\s*(?:async\s+)?def\s+([A-Za-z_]\w*)\s*\(`)
	astraRepoMapPyClass = regexp.MustCompile(`^\s*class\s+([A-Za-z_]\w*)`)
	astraRepoMapJSFunc  = regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s+([A-Za-z_$][\w$]*)\s*\(`)
	astraRepoMapJSClass = regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][\w$]*)`)
	astraRepoMapJSArrow = regexp.MustCompile(`^\s*(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*=\s*(?:async\s*)?\(`)
	astraRepoMapRsFn    = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?fn\s+([A-Za-z_]\w*)`)
	astraRepoMapRsType  = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(struct|enum|trait)\s+([A-Za-z_]\w*)`)
	astraRepoMapRbDef   = regexp.MustCompile(`^\s*def\s+([A-Za-z_]\w*[!?=]?)`)
)

type astraRepoMapSymbol struct {
	Line int
	Text string
}

type astraRepoMapFile struct {
	Path    string
	Lines   int
	Symbols []astraRepoMapSymbol
	refs    map[string]bool
	content string
	score   int
}

func astraAgentRepoMapTool(workDir, raw string) (string, error) {
	args, rawPath := astraAgentWorkspaceArgs(raw)
	rel := astraAgentArgString(args, rawPath, "path", "dir", "directory")
	full, cleanRel, err := astraAgentWorkspaceDirPath(workDir, rel)
	if err != nil {
		return "", err
	}
	maxFiles := astraAgentArgInt(args, 300, 1, 1000, "max_files", "files", "limit")
	maxSymbols := astraAgentArgInt(args, 120, 1, 500, "max_symbols", "symbols")
	maxChars := astraAgentArgInt(args, 16000, 500, 200000, "max_chars", "chars")
	files := make([]astraRepoMapFile, 0, 32)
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
			if info.IsDir() {
				if !astraRepoMapSkipDir(name) {
					walk(filepath.Join(abs, name), childRel)
				}
				continue
			}
			if !info.Mode().IsRegular() || !astraRepoMapSupported(name) || info.Size() > astraAgentMaxReadFileBytes {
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
			var syms []astraRepoMapSymbol
			var refs map[string]bool
			if astSyms, astRefs, astOK := astraRepoMapASTExtract(name, string(data)); astOK {
				for _, sym := range astSyms {
					if totalSymbols >= maxSymbols {
						truncated = true
						break
					}
					totalSymbols++
					syms = append(syms, sym)
				}
				if len(astRefs) > 0 {
					refs = make(map[string]bool, len(astRefs))
					for _, r := range astRefs {
						refs[r] = true
					}
				}
			} else {
				for i, line := range lines {
					if s, ok := astraRepoMapExtractSymbol(name, line); ok {
						if totalSymbols >= maxSymbols {
							truncated = true
							break
						}
						totalSymbols++
						syms = append(syms, astraRepoMapSymbol{Line: i + 1, Text: s})
					}
				}
			}
			if len(syms) > 0 || astraRepoMapAlwaysList(name) {
				// 只保留前 64KB 文本用于引用评分，控制内存占用。
				text := string(data)
				if len(text) > 64*1024 {
					text = text[:64*1024]
				}
				files = append(files, astraRepoMapFile{Path: childRel, Lines: len(lines), Symbols: syms, refs: refs, content: text})
			}
		}
	}
	walk(full, cleanRel)
	// 重要度排序（对标 Aider repo map 的引用图排名）：被其他文件引用越多的文件越靠前，
	// 在 max_files / max_chars 受限时优先保留核心文件。符号与引用优先由 tree-sitter AST
	// 提取（CGO 不可用或不支持的语言回退正则 + 词边界匹配）。
	astraRepoMapScoreFiles(files)
	sort.SliceStable(files, func(i, j int) bool {
		if files[i].score != files[j].score {
			return files[i].score > files[j].score
		}
		return files[i].Path < files[j].Path
	})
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
		block := fmt.Sprintf("\n%s (%d 行)", f.Path, f.Lines)
		if len(f.Symbols) > 0 {
			block += "\n"
			for _, s := range f.Symbols {
				block += fmt.Sprintf("  %d: %s\n", s.Line, s.Text)
			}
		} else {
			block += "\n"
		}
		if b.Len() > 0 && b.Len()+len(block) > maxChars {
			truncated = true
			break
		}
		b.WriteString(block)
	}
	if truncated {
		b.WriteString("\n[已截断：可缩小 path 或降低 max_files / max_symbols / max_chars 查看更细结果]")
	}
	return strings.TrimSpace(b.String()), nil
}

func astraRepoMapScoreFiles(files []astraRepoMapFile) {
	n := len(files)
	if n == 0 {
		return
	}
	// 构建文件间引用图：若文件 j 的内容包含文件 i 定义的符号，则给出 j -> i 的权重边。
	type edge struct {
		from int
		w    float64
	}
	incoming := make([][]edge, n)
	outWeight := make([]float64, n)
	for i := range files {
		if len(files[i].Symbols) == 0 {
			continue
		}
		refs := map[string]bool{}
		for _, sym := range files[i].Symbols {
			_, name := astraRepoMapSymbolParts(sym.Text)
			if len(name) >= 3 {
				refs[name] = true
			}
		}
		for j := range files {
			if i == j || files[j].content == "" {
				continue
			}
			count := 0
			for name := range refs {
				if files[j].refs != nil {
					if files[j].refs[name] {
						count++
					}
				} else if astraRepoMapWordBoundaryContains(files[j].content, name) {
					count++
				}
			}
			if count > 0 {
				w := float64(count)
				incoming[i] = append(incoming[i], edge{from: j, w: w})
				outWeight[j] += w
			}
		}
	}
	// 迭代排名（PageRank 近似）：被越多核心文件引用的文件排名越高。
	rank := make([]float64, n)
	for i := range rank {
		rank[i] = 1.0 / float64(n)
	}
	for iter := 0; iter < 12; iter++ {
		next := make([]float64, n)
		base := 0.15 / float64(n)
		for i := range next {
			next[i] = base
		}
		for i := 0; i < n; i++ {
			for _, e := range incoming[i] {
				if outWeight[e.from] > 0 {
					next[i] += 0.85 * rank[e.from] * e.w / outWeight[e.from]
				}
			}
		}
		rank = next
	}
	for i := range files {
		files[i].score = int(rank[i] * 1e9)
	}
}

func astraRepoMapIdentByte(b byte) bool {
	return b == '_' || b == '$' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b >= 0x80
}

func astraRepoMapWordBoundaryContains(content, word string) bool {
	if word == "" {
		return false
	}
	start := 0
	for start <= len(content)-len(word) {
		idx := strings.Index(content[start:], word)
		if idx < 0 {
			return false
		}
		pos := start + idx
		end := pos + len(word)
		leftOK := pos == 0 || !astraRepoMapIdentByte(content[pos-1])
		rightOK := end == len(content) || !astraRepoMapIdentByte(content[end])
		if leftOK && rightOK {
			return true
		}
		start = pos + 1
	}
	return false
}

func astraRepoMapSkipDir(name string) bool {
	switch strings.ToLower(name) {
	case "node_modules", "vendor", "dist", "build", "target", "coverage", "__pycache__", ".git", ".next", ".cache":
		return true
	}
	return strings.HasPrefix(name, ".")
}

func astraRepoMapSupported(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".go", ".py", ".js", ".jsx", ".ts", ".tsx", ".rs", ".rb", ".java", ".kt", ".kts", ".swift", ".c", ".cc", ".cpp", ".h", ".hpp", ".cs", ".php", ".vue", ".svelte", ".sh", ".json", ".yaml", ".yml", ".toml", ".md":
		return true
	}
	return false
}

func astraRepoMapAlwaysList(name string) bool {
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

func astraRepoMapExtractSymbol(filename, line string) (string, bool) {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".go":
		if m := astraRepoMapGoFunc.FindStringSubmatch(line); m != nil {
			return "func " + m[1], true
		}
		if m := astraRepoMapGoType.FindStringSubmatch(line); m != nil {
			return "type " + m[1], true
		}
	case ".py":
		if m := astraRepoMapPyClass.FindStringSubmatch(line); m != nil {
			return "class " + m[1], true
		}
		if m := astraRepoMapPyDef.FindStringSubmatch(line); m != nil {
			return "def " + m[1], true
		}
	case ".js", ".jsx", ".ts", ".tsx", ".vue", ".svelte":
		if m := astraRepoMapJSClass.FindStringSubmatch(line); m != nil {
			return "class " + m[1], true
		}
		if m := astraRepoMapJSFunc.FindStringSubmatch(line); m != nil {
			return "function " + m[1], true
		}
		if m := astraRepoMapJSArrow.FindStringSubmatch(line); m != nil {
			return "const " + m[1] + "()", true
		}
	case ".rs":
		if m := astraRepoMapRsType.FindStringSubmatch(line); m != nil {
			return m[1] + " " + m[2], true
		}
		if m := astraRepoMapRsFn.FindStringSubmatch(line); m != nil {
			return "fn " + m[1], true
		}
	case ".rb":
		if m := astraRepoMapRbDef.FindStringSubmatch(line); m != nil {
			return "def " + m[1], true
		}
	}
	return "", false
}

// astraRepoMapSymbolParts 把 repo_map 提取出的展示文本拆分为 kind 与 name。
func astraRepoMapSymbolParts(display string) (string, string) {
	fields := strings.Fields(strings.TrimSpace(display))
	if len(fields) < 2 {
		return "", ""
	}
	kind := strings.ToLower(fields[0])
	name := fields[len(fields)-1]
	name = strings.TrimSuffix(name, "()")
	return kind, name
}

func astraAgentFindSymbolTool(workDir, raw string) (string, error) {
	args, rawQuery := astraAgentWorkspaceArgs(raw)
	query := astraAgentArgString(args, "", "query", "symbol", "name", "q")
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
	rel := astraAgentArgString(args, "", "path", "dir", "directory")
	kindFilter := strings.ToLower(strings.TrimSpace(astraAgentArgString(args, "", "kind", "type")))
	exact := astraAgentArgBool(args, false, "exact")
	caseSensitive := astraAgentArgBool(args, false, "case_sensitive")
	maxResults := astraAgentArgInt(args, 80, 1, 200, "max_results", "limit")
	full, cleanRel, err := astraAgentWorkspaceDirPath(workDir, rel)
	if err != nil {
		return "", err
	}
	needle := strings.ToLower(query)
	matches := make([]string, 0, maxResults)
	filesScanned := 0
	truncated := false
	var walk func(abs, relDir string)
	walk = func(abs, relDir string) {
		if truncated || filesScanned >= astraAgentMaxSearchFiles {
			return
		}
		entries, e := os.ReadDir(abs)
		if e != nil {
			return
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, ent := range entries {
			if truncated || filesScanned >= astraAgentMaxSearchFiles {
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
			if info.IsDir() {
				if !astraRepoMapSkipDir(name) {
					walk(filepath.Join(abs, name), childRel)
				}
				continue
			}
			if !info.Mode().IsRegular() || !astraRepoMapSupported(name) || info.Size() > astraAgentMaxReadFileBytes {
				continue
			}
			data, e := os.ReadFile(filepath.Join(abs, name))
			if e != nil || !isTextLikeRepoFile(data) {
				continue
			}
			filesScanned++
			consider := func(display string, line int) bool {
				kind, symName := astraRepoMapSymbolParts(display)
				if symName == "" {
					return true
				}
				if kindFilter != "" && !strings.Contains(kind, kindFilter) {
					return true
				}
				cmpName, cmpQuery := symName, query
				if !caseSensitive {
					cmpName, cmpQuery = strings.ToLower(symName), needle
				}
				if exact {
					if cmpName != cmpQuery {
						return true
					}
				} else if !strings.Contains(cmpName, cmpQuery) {
					return true
				}
				if len(matches) >= maxResults {
					truncated = true
					return false
				}
				matches = append(matches, fmt.Sprintf("%s:%d: %s", childRel, line, display))
				return true
			}
			if astSyms, _, astOK := astraRepoMapASTExtract(name, string(data)); astOK {
				for _, sym := range astSyms {
					if !consider(sym.Text, sym.Line) {
						return
					}
				}
			} else {
				lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
				for i, line := range lines {
					if display, ok := astraRepoMapExtractSymbol(name, line); ok {
						if !consider(display, i+1) {
							return
						}
					}
				}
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

func astraAgentFindReferencesTool(workDir, raw string) (string, error) {
	args, rawQuery := astraAgentWorkspaceArgs(raw)
	query := astraAgentArgString(args, "", "query", "symbol", "name", "q")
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
	rel := astraAgentArgString(args, "", "path", "dir", "directory")
	glob := astraAgentArgString(args, "", "glob", "include")
	caseSensitive := astraAgentArgBool(args, true, "case_sensitive")
	maxResults := astraAgentArgInt(args, 100, 1, 300, "max_results", "limit")
	if glob != "" {
		if _, err := filepath.Match(glob, "probe"); err != nil {
			return "", fmt.Errorf("glob 模式无效：%v", err)
		}
	}
	full, cleanRel, err := astraAgentWorkspaceDirPath(workDir, rel)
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
		if truncated || filesScanned >= astraAgentMaxSearchFiles {
			return
		}
		entries, e := os.ReadDir(abs)
		if e != nil {
			return
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, ent := range entries {
			if truncated || filesScanned >= astraAgentMaxSearchFiles {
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
			if info.IsDir() {
				if !astraRepoMapSkipDir(name) {
					walk(filepath.Join(abs, name), childRel)
				}
				continue
			}
			if !info.Mode().IsRegular() || info.Size() > astraAgentMaxSearchFileBytes {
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
			f, e := os.OpenFile(filepath.Join(abs, name), os.O_RDONLY|openNoFollow, 0)
			if e != nil {
				continue
			}
			data, rerr := io.ReadAll(io.LimitReader(f, astraAgentMaxSearchFileBytes+1))
			_ = f.Close()
			if rerr != nil || len(data) > astraAgentMaxSearchFileBytes || bytes.IndexByte(data[:minInt(len(data), 4096)], 0) >= 0 {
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
