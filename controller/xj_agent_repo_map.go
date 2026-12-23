package controller

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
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
