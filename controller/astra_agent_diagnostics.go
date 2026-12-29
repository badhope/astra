package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/scanner"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type astraDiagFile struct {
	abs string
	rel string
	ext string
}

// astraAgentDiagnosticsTool 提供轻量、确定性的代码诊断：
// Go 使用标准库 parser 做语法检查，JSON 做合法性校验，Python 用 ast.parse 检查语法，
// Shell 用 bash -n，JS 在 node 可用时用 node --check。只做静态检查，不执行用户代码。
func astraAgentDiagnosticsTool(ctx context.Context, workDir, raw string) (string, error) {
	args, rawPath := astraAgentWorkspaceArgs(raw)
	rel := astraAgentArgString(args, rawPath, "path", "dir", "directory")
	full, cleanRel, err := astraAgentWorkspaceDirPath(workDir, rel)
	if err != nil {
		return "", err
	}
	maxFiles := astraAgentArgInt(args, 200, 1, 1000, "max_files", "files", "limit")
	files := make([]astraDiagFile, 0, 32)
	truncated := false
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
			if !info.Mode().IsRegular() || info.Size() > astraAgentMaxReadFileBytes {
				continue
			}
			ext := strings.ToLower(filepath.Ext(name))
			if !astraDiagSupportedExt(ext) {
				continue
			}
			if len(files) >= maxFiles {
				truncated = true
				return
			}
			files = append(files, astraDiagFile{abs: filepath.Join(abs, name), rel: childRel, ext: ext})
		}
	}
	walk(full, cleanRel)
	if len(files) == 0 {
		return "未发现可诊断的源码文件（支持 Go/Python/JS/TS/JSON/Shell）。", nil
	}
	var errs []string
	const maxErrors = 80
	addErr := func(msg string) {
		msg = strings.TrimSpace(msg)
		if msg == "" || len(errs) >= maxErrors {
			return
		}
		errs = append(errs, msg)
	}
	var pyFiles []astraDiagFile
	var shFiles []astraDiagFile
	var nodeFiles []astraDiagFile
	scanned := 0
	for _, f := range files {
		if len(errs) >= maxErrors {
			break
		}
		scanned++
		switch f.ext {
		case ".go":
			astraDiagGoFile(f, addErr)
		case ".json":
			astraDiagJSONFile(f, addErr)
		case ".py":
			pyFiles = append(pyFiles, f)
		case ".sh", ".bash":
			if len(shFiles) < 60 {
				shFiles = append(shFiles, f)
			}
		case ".js", ".mjs", ".cjs":
			if len(nodeFiles) < 60 {
				nodeFiles = append(nodeFiles, f)
			}
		}
	}
	if len(pyFiles) > 0 {
		for _, line := range astraDiagPythonFiles(ctx, workDir, pyFiles, 20*time.Second) {
			addErr(line)
		}
	}
	if len(shFiles) > 0 {
		for _, f := range shFiles {
			if len(errs) >= maxErrors {
				break
			}
			cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
			cmd := exec.CommandContext(cctx, "bash", "-n", f.rel)
			cmd.Dir = workDir
			out, runErr := cmd.CombinedOutput()
			cancel()
			if runErr != nil {
				msg := strings.TrimSpace(string(out))
				if msg == "" {
					msg = runErr.Error()
				}
				lines := strings.Split(msg, "\n")
				if len(lines) > 3 {
					lines = lines[:3]
				}
				addErr(strings.Join(lines, " | "))
			}
		}
	}
	if len(nodeFiles) > 0 {
		if nodePath, lookErr := exec.LookPath("node"); lookErr == nil {
			for _, f := range nodeFiles {
				if len(errs) >= maxErrors {
					break
				}
				cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				cmd := exec.CommandContext(cctx, nodePath, "--check", f.rel)
				cmd.Dir = workDir
				out, runErr := cmd.CombinedOutput()
				cancel()
				if runErr != nil {
					msg := strings.TrimSpace(string(out))
					if msg == "" {
						msg = runErr.Error()
					}
					lines := strings.Split(msg, "\n")
					if len(lines) > 4 {
						lines = lines[:4]
					}
					addErr(strings.Join(lines, " | "))
				}
			}
		}
	}
	var b strings.Builder
	if len(errs) == 0 {
		b.WriteString(fmt.Sprintf("诊断通过：扫描 %d 个文件，未发现语法或 JSON 错误。", scanned))
	} else {
		b.WriteString(fmt.Sprintf("诊断完成：扫描 %d 个文件，发现 %d 个问题%s：\n", scanned, len(errs), map[bool]string{true: "（已截断到 80 条）", false: ""}[len(errs) >= maxErrors]))
		for _, e := range errs {
			b.WriteString("- " + e + "\n")
		}
	}
	if truncated {
		b.WriteString(fmt.Sprintf("\n[文件数达到上限 %d，可用 path 限定目录或调大 max_files]", maxFiles))
	}
	if len(pyFiles) > 0 && len(errs) < maxErrors {
		// 说明文件范围，便于模型知道哪些语言参与了检查。
	}
	return strings.TrimSpace(b.String()), nil
}

func astraDiagSupportedExt(ext string) bool {
	switch ext {
	case ".go", ".py", ".js", ".mjs", ".cjs", ".json", ".sh", ".bash":
		return true
	}
	return false
}

func astraDiagGoFile(f astraDiagFile, addErr func(string)) {
	data, err := os.ReadFile(f.abs)
	if err != nil {
		addErr(f.rel + ": 无法读取文件")
		return
	}
	fset := token.NewFileSet()
	_, parseErr := parser.ParseFile(fset, f.rel, data, parser.AllErrors)
	if parseErr == nil {
		return
	}
	var list scanner.ErrorList
	if errors.As(parseErr, &list) {
		for i, e := range list {
			if i >= 20 || e == nil {
				break
			}
			if e.Pos.Line > 0 {
				addErr(fmt.Sprintf("%s:%d:%d: %s", f.rel, e.Pos.Line, e.Pos.Column, e.Msg))
			} else {
				addErr(fmt.Sprintf("%s: %s", f.rel, e.Msg))
			}
		}
		return
	}
	addErr(fmt.Sprintf("%s: %v", f.rel, parseErr))
}

func astraDiagJSONFile(f astraDiagFile, addErr func(string)) {
	data, err := os.ReadFile(f.abs)
	if err != nil {
		addErr(f.rel + ": 无法读取文件")
		return
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		if se, ok := err.(*json.SyntaxError); ok {
			line, col := astraDiagLineCol(data, se.Offset)
			addErr(fmt.Sprintf("%s:%d:%d: %s", f.rel, line, col, se.Error()))
		} else {
			line, col := 0, 0
			if ute, ok := err.(*json.UnmarshalTypeError); ok {
				line, col = astraDiagLineCol(data, ute.Offset)
			}
			addErr(fmt.Sprintf("%s:%d:%d: %s", f.rel, line, col, err.Error()))
		}
	}
}

func astraDiagLineCol(data []byte, offset int64) (int, int) {
	if offset < 1 {
		return 1, 1
	}
	if offset > int64(len(data))+1 {
		offset = int64(len(data)) + 1
	}
	line, col := 1, 1
	for i := int64(0); i < offset-1 && i < int64(len(data)); i++ {
		if data[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col
}

func astraDiagPythonFiles(ctx context.Context, workDir string, files []astraDiagFile, timeout time.Duration) []string {
	py, err := exec.LookPath("python3")
	if err != nil {
		return []string{"未找到 python3，跳过 Python 语法检查"}
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	script := `import ast, sys
for f in sys.argv[1:]:
    try:
        with open(f, "r", encoding="utf-8") as fh:
            src = fh.read()
        ast.parse(src, filename=f)
    except SyntaxError as e:
        print("%s:%s:%s: %s" % (f, e.lineno or 0, e.offset or 0, e.msg))
    except Exception as e:
        print("%s:0:0: %s" % (f, e))
`
	args := []string{"-I", "-c", script}
	for _, f := range files {
		args = append(args, f.rel)
	}
	cmd := exec.CommandContext(cctx, py, args...)
	cmd.Dir = workDir
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "PYTHONIOENCODING=utf-8", "PYTHONDONTWRITEBYTECODE=1"}
	out, _ := cmd.Output()
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	res := make([]string, 0, len(lines))
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			res = append(res, l)
		}
	}
	return res
}
