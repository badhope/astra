package controller

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- search_knowledge：轻量文档知识库/词法检索（Open WebUI RAG 的轻量替代） ----------

var astraKnowledgeExts = map[string]bool{
	".md": true, ".mdx": true, ".txt": true, ".rst": true, ".adoc": true,
	".json": true, ".yaml": true, ".yml": true, ".toml": true,
	".go": true, ".py": true, ".js": true, ".ts": true, ".tsx": true, ".java": true,
	".rs": true, ".c": true, ".h": true, ".cpp": true, ".sql": true, ".sh": true,
}

func astraKnowledgeSkipDir(name string) bool {
	switch name {
	case ".git", "node_modules", "vendor", "dist", "build", ".next", "target", "__pycache__", ".venv", "venv":
		return true
	}
	return false
}

func astraKnowledgeTokens(q string) []string {
	q = strings.ToLower(strings.TrimSpace(q))
	out := make([]string, 0, 8)
	seen := map[string]bool{}
	add := func(t string) {
		t = strings.TrimSpace(t)
		if len([]rune(t)) < 2 || seen[t] {
			return
		}
		seen[t] = true
		out = append(out, t)
	}
	for _, f := range strings.FieldsFunc(q, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == ',' || r == '，' || r == '。' || r == '？' || r == '?'
	}) {
		add(f)
	}
	// 中文连续片段补充二元切分，避免整句无法匹配。
	for _, f := range strings.Fields(q) {
		rs := []rune(f)
		if len(rs) >= 4 {
			for i := 0; i+1 < len(rs); i++ {
				add(string(rs[i : i+2]))
			}
		}
	}
	return out
}

func astraAgentSearchKnowledgeTool(workspaceDir, inputStr string) (string, error) {
	var a struct {
		Query      string `json:"query"`
		Path       string `json:"path"`
		MaxResults int    `json:"max_results"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(inputStr)), &a); err != nil || strings.TrimSpace(a.Query) == "" {
		return "", fmt.Errorf("search_knowledge 需要 JSON：{\"query\":\"关键词或问题\"}")
	}
	if a.MaxResults <= 0 {
		a.MaxResults = 5
	}
	if a.MaxResults > 20 {
		a.MaxResults = 20
	}
	root := workspaceDir
	if strings.TrimSpace(a.Path) != "" {
		p, err := astraAgentWorkspaceSafePath(workspaceDir, a.Path)
		if err != nil {
			return "", err
		}
		root = p
	}
	tokens := astraKnowledgeTokens(a.Query)
	if len(tokens) == 0 {
		return "", fmt.Errorf("query 过短")
	}
	type chunk struct {
		path  string
		line  int
		text  string
		score int
	}
	chunks := make([]chunk, 0, 256)
	files := 0
	if li, e := os.Lstat(root); e != nil || !li.IsDir() || li.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("知识库路径不存在或不安全")
	}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		// Never follow symlinks: a workspace entry could otherwise expose host files.
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			if path != root && astraKnowledgeSkipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if files >= 600 || !astraKnowledgeExts[strings.ToLower(filepath.Ext(d.Name()))] {
			return nil
		}
		st, e := d.Info()
		if e != nil || !st.Mode().IsRegular() || st.Size() > 256*1024 {
			return nil
		}
		f, e := os.OpenFile(path, os.O_RDONLY|openNoFollow, 0)
		if e != nil {
			return nil
		}
		data, e := io.ReadAll(io.LimitReader(f, 256*1024+1))
		_ = f.Close()
		if e != nil || len(data) > 256*1024 {
			return nil
		}
		files++
		rel, _ := filepath.Rel(workspaceDir, path)
		lines := strings.Split(string(data), "\n")
		const chunkLines = 12
		for i := 0; i < len(lines); i += chunkLines {
			end := i + chunkLines
			if end > len(lines) {
				end = len(lines)
			}
			text := strings.Join(lines[i:end], "\n")
			lower := strings.ToLower(text)
			score := 0
			for _, t := range tokens {
				score += strings.Count(lower, t)
			}
			if score > 0 {
				chunks = append(chunks, chunk{path: filepath.ToSlash(rel), line: i + 1, text: text, score: score})
			}
		}
		return nil
	})
	if len(chunks) == 0 {
		return "知识库中没有匹配结果。可在工作区放入 Markdown/文本/源码文档后重试。", nil
	}
	sort.SliceStable(chunks, func(i, j int) bool {
		if chunks[i].score != chunks[j].score {
			return chunks[i].score > chunks[j].score
		}
		if chunks[i].path != chunks[j].path {
			return chunks[i].path < chunks[j].path
		}
		return chunks[i].line < chunks[j].line
	})
	if len(chunks) > a.MaxResults {
		chunks = chunks[:a.MaxResults]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "知识库检索：%s（匹配 %d 段，展示前 %d 段）\n", a.Query, len(chunks), len(chunks))
	for i, c := range chunks {
		fmt.Fprintf(&b, "\n[%d] %s:%d (score=%d)\n%s\n", i+1, c.path, c.line, c.score, astraTruncate(strings.TrimSpace(c.text), 900))
	}
	return strings.TrimSpace(b.String()), nil
}

// ---------- 外部工具插件（DeepSeek Harness 插件体系的轻量实现） ----------

type astraAgentToolPlugin struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Command     string   `json:"command"`
	Args        []string `json:"args,omitempty"`
	TimeoutSec  int      `json:"timeout_sec,omitempty"`
}

var astraAgentPluginNameRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

func astraAgentPluginDir(workspaceDir string) string {
	return filepath.Join(workspaceDir, ".astra", "plugins")
}

func astraAgentLoadToolPlugin(workspaceDir, name string) (*astraAgentToolPlugin, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if !astraAgentPluginNameRe.MatchString(name) {
		return nil, fmt.Errorf("插件名非法：%s", name)
	}
	data, ok, err := astraAgentReadWorkspaceRegular(workspaceDir, ".astra/plugins/"+name+".json")
	if err != nil {
		return nil, fmt.Errorf("插件 %s 读取失败：%v", name, err)
	}
	if !ok || len(data) > 64*1024 {
		return nil, fmt.Errorf("插件 %s 不存在", name)
	}
	var p astraAgentToolPlugin
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("插件 %s 配置解析失败：%v", name, err)
	}
	p.Name = name
	if strings.TrimSpace(p.Command) == "" {
		return nil, fmt.Errorf("插件 %s 缺少 command", name)
	}
	if p.TimeoutSec <= 0 {
		p.TimeoutSec = 30
	}
	if p.TimeoutSec > 120 {
		p.TimeoutSec = 120
	}
	return &p, nil
}

func astraAgentListToolPluginsTool(workspaceDir string) (string, error) {
	dir := astraAgentPluginDir(workspaceDir)
	if _, err := os.Lstat(dir); err != nil {
		if os.IsNotExist(err) {
			return "当前工作区没有工具插件。可在 .astra/plugins/<name>.json 定义（command/args/description/timeout_sec）。", nil
		}
		return "", err
	}
	safeDir, _, err := astraAgentWorkspaceDirPath(workspaceDir, ".astra/plugins")
	if err != nil {
		return "", err
	}
	ents, err := os.ReadDir(safeDir)
	if err != nil {
		return "", err
	}
	names := make([]string, 0, len(ents))
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			continue
		}
		base := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		if p, err := astraAgentLoadToolPlugin(workspaceDir, base); err == nil {
			names = append(names, fmt.Sprintf("- %s: %s（command=%s）", p.Name, p.Description, p.Command))
		}
	}
	if len(names) == 0 {
		return "当前工作区没有可用工具插件。", nil
	}
	sort.Strings(names)
	return "工作区工具插件：\n" + strings.Join(names, "\n") + "\n调用：plugin_call {\"name\":\"...\",\"arguments\":{...}}（参数 JSON 通过 stdin 传入，输出读 stdout）", nil
}

func astraAgentCallToolPlugin(ctx context.Context, workspaceDir, inputStr string) (string, error) {
	var a struct {
		Name      string `json:"name"`
		Arguments any    `json:"arguments"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(inputStr)), &a); err != nil || strings.TrimSpace(a.Name) == "" {
		return "", fmt.Errorf("plugin_call 需要 JSON：{\"name\":\"插件名\",\"arguments\":{...}}")
	}
	p, err := astraAgentLoadToolPlugin(workspaceDir, a.Name)
	if err != nil {
		return "", err
	}
	argBytes, _ := json.Marshal(a.Arguments)
	if len(argBytes) == 0 {
		argBytes = []byte("{}")
	}
	if len(argBytes) > 256*1024 {
		return "", fmt.Errorf("插件 %s 参数过大（最多 256KB）", p.Name)
	}
	if _, err := astraAgentValidateSandboxWorkDir(workspaceDir); err != nil {
		return "", err
	}
	execPath, err := astraAgentResolveSandboxExecutable(workspaceDir, p.Command)
	if err != nil {
		return "", fmt.Errorf("插件 %s 无法在沙箱内执行：%v", p.Name, err)
	}
	for _, arg := range p.Args {
		if strings.ContainsRune(arg, 0) {
			return "", fmt.Errorf("插件 %s 参数包含非法字符", p.Name)
		}
	}
	container, err := astraAgentExtensionUsesContainer()
	if err != nil {
		return "", err
	}
	sandboxWorkspace := astraAgentSandboxPathForWork(workspaceDir, workspaceDir, container)
	argv := append([]string{execPath}, p.Args...)
	env := []string{"ASTRA_PLUGIN_ARGS=" + string(argBytes), "ASTRA_WORKSPACE=" + sandboxWorkspace}
	var out bytes.Buffer
	writer := &limitedWriter{buf: &out, max: 32 * 1024}
	code, timedOut, runErr := astraAgentRunExtensionCommand(
		ctx, workspaceDir, time.Duration(p.TimeoutSec)*time.Second, "astra-agent-plugin",
		argv, env, argBytes, writer, writer,
	)
	if timedOut {
		return "", fmt.Errorf("插件 %s 执行超时（%d 秒）；输出：%s", p.Name, p.TimeoutSec, astraTruncate(out.String(), 1200))
	}
	if runErr != nil {
		return "", fmt.Errorf("插件 %s 执行失败（退出码 %d）：%v；输出：%s", p.Name, code, runErr, astraTruncate(out.String(), 1200))
	}
	res := strings.TrimSpace(out.String())
	if res == "" {
		res = "（插件无输出）"
	}
	return astraTruncate(res, 24000), nil
}

type limitedWriter struct {
	buf *bytes.Buffer
	max int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if w.buf.Len() < w.max {
		n := w.max - w.buf.Len()
		if n > len(p) {
			n = len(p)
		}
		_, _ = w.buf.Write(p[:n])
	}
	return len(p), nil
}

// ---------- lsp：通用 stdio LSP 客户端（诊断 / 悬停 / 定义 / 引用） ----------

type astraAgentLSPConfig struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
}

type astraAgentLSPClient struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	reader    *bufio.Reader
	nextID    int
	timeout   time.Duration
	unit      string
	closeOnce sync.Once
}

func astraAgentLSPConfigFor(workspaceDir, language string) (*astraAgentLSPConfig, error) {
	if strings.TrimSpace(language) == "" {
		return nil, fmt.Errorf("缺少 language 或 file 参数")
	}
	data, ok, err := astraAgentReadWorkspaceRegular(workspaceDir, ".astra/lsp.json")
	if err != nil || !ok || len(data) > 64*1024 {
		return nil, fmt.Errorf("未配置 LSP（工作区 .astra/lsp.json 缺失或无效）")
	}
	var cfg struct {
		Servers map[string]astraAgentLSPConfig `json:"servers"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return nil, fmt.Errorf(".astra/lsp.json 解析失败")
	}
	// 兼容 {"go":{"command":"gopls"}} 与 {"servers":{...}} 两种写法。
	if len(cfg.Servers) == 0 {
		var flat map[string]astraAgentLSPConfig
		if json.Unmarshal(data, &flat) == nil {
			cfg.Servers = flat
		}
	}
	c, ok := cfg.Servers[strings.ToLower(strings.TrimSpace(language))]
	if !ok || strings.TrimSpace(c.Command) == "" {
		return nil, fmt.Errorf("未配置 %s 语言的 LSP 服务", language)
	}
	return &c, nil
}

func astraAgentLSPLanguageForFile(file string) string {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".go":
		return "go"
	case ".py":
		return "python"
	case ".ts", ".tsx", ".js", ".jsx":
		return "typescript"
	case ".rs":
		return "rust"
	case ".java":
		return "java"
	}
	return ""
}

func astraAgentLSPStart(ctx context.Context, workspaceDir string, cfg *astraAgentLSPConfig) (*astraAgentLSPClient, error) {
	if _, err := astraAgentValidateSandboxWorkDir(workspaceDir); err != nil {
		return nil, err
	}
	if err := astraAgentPrepareSandboxWork(workspaceDir); err != nil {
		return nil, err
	}
	execPath, err := astraAgentResolveSandboxExecutable(workspaceDir, cfg.Command)
	if err != nil {
		return nil, fmt.Errorf("LSP 命令无法在沙箱内执行：%v", err)
	}
	container, err := astraAgentExtensionUsesContainer()
	if err != nil {
		return nil, err
	}
	for _, arg := range cfg.Args {
		if strings.ContainsRune(arg, 0) {
			return nil, fmt.Errorf("LSP 参数包含非法字符")
		}
	}
	argv := append([]string{execPath}, cfg.Args...)
	for i := 1; i < len(argv); i++ {
		if filepath.IsAbs(argv[i]) {
			argv[i] = astraAgentSandboxPathForWork(workspaceDir, argv[i], container)
		}
	}
	fullArgs, unit, err := astraAgentBuildExtensionCommand(workspaceDir, 60, "astra-agent-lsp", astraAgentWrapEnvArgv(argv, nil))
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(fullArgs[0], fullArgs[1:]...)
	cmd.Dir = workspaceDir
	cmd.Env = []string{"PATH=" + astraAgentExtensionPath, "LC_ALL=C.UTF-8", "LANG=C.UTF-8"}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动 LSP 失败：%v", err)
	}
	c := &astraAgentLSPClient{cmd: cmd, stdin: stdin, reader: bufio.NewReaderSize(stdout, 64*1024), timeout: 4 * time.Second, unit: unit}
	// 兜底：超时/任务取消时回收子进程。
	go func() {
		<-ctx.Done()
		_ = c.close()
	}()
	return c, nil
}

func (c *astraAgentLSPClient) close() error {
	if c == nil {
		return nil
	}
	c.closeOnce.Do(func() {
		if c.stdin != nil {
			_ = c.stdin.Close()
		}
		astraAgentStopExtensionUnit(c.unit)
		if c.cmd != nil && c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
			_, _ = c.cmd.Process.Wait()
		}
	})
	return nil
}

func (c *astraAgentLSPClient) send(v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(c.stdin, "Content-Length: %d\r\n\r\n%s", len(body), body)
	return err
}

func (c *astraAgentLSPClient) readMessage(timeout time.Duration) (map[string]any, error) {
	type result struct {
		msg map[string]any
		err error
	}
	ch := make(chan result, 1)
	go func() {
		contentLen := -1
		for {
			line, err := c.reader.ReadString('\n')
			if err != nil {
				ch <- result{nil, err}
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			if strings.HasPrefix(strings.ToLower(line), "content-length:") {
				contentLen, _ = strconv.Atoi(strings.TrimSpace(strings.SplitN(line, ":", 2)[1]))
			}
		}
		if contentLen <= 0 || contentLen > 8*1024*1024 {
			ch <- result{nil, fmt.Errorf("LSP 响应长度非法")}
			return
		}
		buf := make([]byte, contentLen)
		_, err := io.ReadFull(c.reader, buf)
		if err != nil {
			ch <- result{nil, err}
			return
		}
		var msg map[string]any
		if err := json.Unmarshal(buf, &msg); err != nil {
			ch <- result{nil, err}
			return
		}
		ch <- result{msg, nil}
	}()
	select {
	case r := <-ch:
		return r.msg, r.err
	case <-time.After(timeout):
		return nil, fmt.Errorf("LSP 响应超时")
	}
}

func (c *astraAgentLSPClient) request(method string, params any, timeout time.Duration) (map[string]any, error) {
	c.nextID++
	id := c.nextID
	if err := c.send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		msg, err := c.readMessage(time.Until(deadline) + 50*time.Millisecond)
		if err != nil {
			return nil, err
		}
		if rid, ok := msg["id"]; ok && fmt.Sprint(rid) == strconv.Itoa(id) {
			if e, ok := msg["error"]; ok && e != nil {
				return nil, fmt.Errorf("LSP error: %v", e)
			}
			res, _ := msg["result"].(map[string]any)
			return res, nil
		}
		// 忽略诊断通知等非目标消息（诊断由专门 wait 读取）。
	}
	return nil, fmt.Errorf("LSP 请求超时：%s", method)
}

func astraAgentLSPTool(ctx context.Context, workspaceDir, inputStr string) (string, error) {
	var a struct {
		Action    string `json:"action"`
		Language  string `json:"language"`
		File      string `json:"file"`
		Line      int    `json:"line"`
		Character int    `json:"character"`
		Query     string `json:"query"`
		TimeoutMs int    `json:"timeout_ms"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(inputStr)), &a); err != nil {
		return "", fmt.Errorf("lsp 需要 JSON：{\"action\":\"diagnostics|hover|definition|references\",\"file\":\"相对路径\",\"line\":1,\"character\":1}")
	}
	a.Action = strings.ToLower(strings.TrimSpace(a.Action))
	if a.Action == "" {
		a.Action = "diagnostics"
	}
	if a.Action != "diagnostics" && a.Action != "hover" && a.Action != "definition" && a.Action != "references" {
		return "", fmt.Errorf("lsp 不支持 action=%s（可选 diagnostics、hover、definition、references）", a.Action)
	}
	lang := strings.ToLower(strings.TrimSpace(a.Language))
	if lang == "" {
		lang = astraAgentLSPLanguageForFile(a.File)
	}
	cfg, err := astraAgentLSPConfigFor(workspaceDir, lang)
	if err != nil {
		return "", err
	}
	filePath, err := astraAgentWorkspaceSafePath(workspaceDir, a.File)
	if err != nil {
		return "", err
	}
	if st, e := os.Lstat(filePath); e != nil || !st.Mode().IsRegular() || st.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("读取文件失败：不是普通文件")
	} else if st.Size() > 2*1024*1024 {
		return "", fmt.Errorf("文件超过 2MB，不适合通过 LSP 打开")
	}
	content, err := os.ReadFile(filePath)
	if err != nil {
		return "", fmt.Errorf("读取文件失败：%v", err)
	}
	if a.TimeoutMs <= 0 || a.TimeoutMs > 15000 {
		a.TimeoutMs = 4000
	}
	timeout := time.Duration(a.TimeoutMs) * time.Millisecond
	c, err := astraAgentLSPStart(ctx, workspaceDir, cfg)
	if err != nil {
		return "", err
	}
	defer c.close()
	container, err := astraAgentExtensionUsesContainer()
	if err != nil {
		return "", err
	}
	uriPath := filepath.ToSlash(filePath)
	rootPath := filepath.ToSlash(workspaceDir)
	if container {
		uriPath = astraAgentSandboxPathForWork(workspaceDir, filePath, true)
		rootPath = astraAgentContainerWorkDir
	}
	uri := (&url.URL{Scheme: "file", Path: uriPath}).String()
	rootURI := (&url.URL{Scheme: "file", Path: rootPath}).String()
	_, err = c.request("initialize", map[string]any{
		"processId": os.Getpid(),
		"rootUri":   rootURI,
		"capabilities": map[string]any{
			"textDocument": map[string]any{
				"publishDiagnostics": map[string]any{},
				"hover":              map[string]any{"contentFormat": []string{"markdown", "plaintext"}},
				"definition":         map[string]any{"linkSupport": true},
				"references":         map[string]any{},
			},
		},
	}, timeout)
	if err != nil {
		return "", err
	}
	_ = c.send(map[string]any{"jsonrpc": "2.0", "method": "initialized", "params": map[string]any{}})
	_ = c.send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{
		"textDocument": map[string]any{"uri": uri, "languageId": lang, "version": 1, "text": string(content)},
	}})
	defer func() {
		_ = c.send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didClose", "params": map[string]any{"textDocument": map[string]any{"uri": uri}}})
		_ = c.send(map[string]any{"jsonrpc": "2.0", "method": "shutdown", "params": nil})
		_ = c.send(map[string]any{"jsonrpc": "2.0", "method": "exit", "params": nil})
	}()
	line := a.Line
	if line > 0 {
		line--
	}
	char := a.Character
	if char > 0 {
		char--
	}
	pos := map[string]any{"line": line, "character": char}
	switch a.Action {
	case "diagnostics":
		deadline := time.Now().Add(timeout)
		for time.Now().Before(deadline) {
			msg, e := c.readMessage(time.Until(deadline) + 50*time.Millisecond)
			if e != nil {
				break
			}
			if msg["method"] == "textDocument/publishDiagnostics" {
				params, _ := msg["params"].(map[string]any)
				if u, _ := params["uri"].(string); u == uri {
					b, _ := json.MarshalIndent(params["diagnostics"], "", "  ")
					if string(b) == "null" || string(b) == "[]" {
						return "LSP 诊断：无错误或警告。", nil
					}
					return "LSP 诊断：\n" + astraTruncate(string(b), 16000), nil
				}
			}
		}
		return "LSP 诊断：服务未在超时内返回 publishDiagnostics（可能仍在分析或语言服务未配置诊断）。", nil
	case "hover":
		res, e := c.request("textDocument/hover", map[string]any{"textDocument": map[string]any{"uri": uri}, "position": pos}, timeout)
		if e != nil {
			return "", e
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		if len(b) == 0 || string(b) == "null" {
			return "LSP 悬停：无结果。", nil
		}
		return astraTruncate(string(b), 8000), nil
	case "definition":
		res, e := c.request("textDocument/definition", map[string]any{"textDocument": map[string]any{"uri": uri}, "position": pos}, timeout)
		if e != nil {
			return "", e
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		if len(b) == 0 || string(b) == "null" {
			return "LSP 定义：无结果。", nil
		}
		return astraTruncate(string(b), 8000), nil
	case "references":
		res, e := c.request("textDocument/references", map[string]any{"textDocument": map[string]any{"uri": uri}, "position": pos, "context": map[string]any{"includeDeclaration": true}}, timeout)
		if e != nil {
			return "", e
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		if len(b) == 0 || string(b) == "null" {
			return "LSP 引用：无结果。", nil
		}
		return astraTruncate(string(b), 8000), nil
	}
	return "", nil
}
