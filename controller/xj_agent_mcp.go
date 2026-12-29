package controller

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
)

// ---------- 动态工具（MCP）注册表 ----------
type xjAgentMCPOAuth struct {
	TokenURL         string `json:"token_url,omitempty"`
	DiscoveryURL     string `json:"discovery_url,omitempty"`
	AuthorizationURL string `json:"authorization_url,omitempty"`
	RedirectURI      string `json:"redirect_uri,omitempty"`
	GrantType        string `json:"grant_type,omitempty"`
	ClientID         string `json:"client_id,omitempty"`
	ClientSecret     string `json:"client_secret,omitempty"`
	Scope            string `json:"scope,omitempty"`
	RefreshToken     string `json:"refresh_token,omitempty"`
}

type xjAgentMCPServer struct {
	Name    string            `json:"name"`
	Enabled bool              `json:"enabled,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	OAuth   *xjAgentMCPOAuth  `json:"oauth,omitempty"`
}

type xjAgentMCPToolMeta struct {
	Server     xjAgentMCPServer
	RemoteName string
}

type xjAgentMCPCatalogEntry struct {
	LocalName   string
	RemoteName  string
	ServerName  string
	Description string
}

var (
	xjAgentExtMu         sync.RWMutex
	xjAgentDynamicTools  = map[string]xjAgentToolSpec{}
	xjAgentMCPMeta       = map[string]xjAgentMCPToolMeta{}
	xjAgentMCPCatalog    = map[string]xjAgentMCPCatalogEntry{}
	xjAgentMCPServers    = map[string]xjAgentMCPServer{}
	xjAgentMCPTokenCache = map[string]struct {
		Token  string
		Expiry time.Time
	}{}
	xjAgentMCPTokenMu     sync.Mutex
	xjAgentMCPDirectLimit = 40
	xjAgentMCPLoadErrors  = map[string]string{}
	xjAgentMCPReloadMu    sync.Mutex
)

func xjAgentDynamicToolSpecByName(name string) (xjAgentToolSpec, bool) {
	xjAgentExtMu.RLock()
	defer xjAgentExtMu.RUnlock()
	spec, ok := xjAgentDynamicTools[strings.ToLower(strings.TrimSpace(name))]
	return spec, ok
}

func xjAgentDynamicToolSpecs() []xjAgentToolSpec {
	xjAgentExtMu.RLock()
	defer xjAgentExtMu.RUnlock()
	names := make([]string, 0, len(xjAgentDynamicTools))
	for n := range xjAgentDynamicTools {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]xjAgentToolSpec, 0, len(names))
	for _, n := range names {
		out = append(out, xjAgentDynamicTools[n])
	}
	return out
}

func xjAgentAllToolSpecs() []xjAgentToolSpec {
	out := make([]xjAgentToolSpec, 0, len(xjAgentToolRegistry)+16)
	out = append(out, xjAgentToolRegistry...)
	out = append(out, xjAgentDynamicToolSpecs()...)
	return out
}

func xjAgentSanitizeToolPart(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		out = "tool"
	}
	if len(out) > 28 {
		out = out[:28]
	}
	return out
}

func (s xjAgentMCPServer) isStdio() bool {
	return strings.TrimSpace(s.Command) != ""
}

func xjAgentMCPMetaToolSpecs() map[string]xjAgentToolSpec {
	return map[string]xjAgentToolSpec{
		"mcp_search_tools": {
			Name:        "mcp_search_tools",
			Description: "搜索已配置的 MCP 服务工具（当 MCP 工具较多或没直接出现在工具列表时使用），返回匹配的工具名和说明；找到后用 mcp_call_tool 调用，或对资源/提示词使用 mcp_resource。",
			Permission:  "read",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":  map[string]any{"type": "string", "description": "搜索关键词，可为空"},
					"server": map[string]any{"type": "string", "description": "只搜索某个 MCP 服务名称"},
					"limit":  map[string]any{"type": "integer", "description": "返回条数，1-20，默认 8"},
				},
			},
		},
		"mcp_call_tool": {
			Name:        "mcp_call_tool",
			Description: "调用任意已配置的 MCP 工具（适合通过 mcp_search_tools 找到的工具，或工具较多时避免暴露全部 Schema）。arguments 是传给远端工具的参数对象。",
			Permission:  "exec",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":      map[string]any{"type": "string", "description": "MCP 工具全名（例如 mcp__demo__echo）"},
					"arguments": map[string]any{"type": "object", "description": "工具参数对象"},
				},
				"required": []string{"name"},
			},
		},
		"mcp_resource": {
			Name:        "mcp_resource",
			Description: "访问 MCP 的 resources 与 prompts：action 可选 list_resources / read_resource（需 uri）/ list_prompts / get_prompt（需 name，可选 arguments）。",
			Permission:  "read",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"server":    map[string]any{"type": "string", "description": "MCP 服务名称"},
					"action":    map[string]any{"type": "string", "description": "list_resources / read_resource / list_prompts / get_prompt"},
					"uri":       map[string]any{"type": "string", "description": "资源 URI（read_resource 时必填）"},
					"name":      map[string]any{"type": "string", "description": "Prompt 名称（get_prompt 时必填）"},
					"arguments": map[string]any{"type": "object", "description": "Prompt 参数对象"},
				},
				"required": []string{"server", "action"},
			},
		},
	}
}

// xjAgentMCPConfigFromEnv 从环境变量读取 MCP 配置（兼容旧部署与环境变量托管）。
func xjAgentMCPConfigFromEnv() []xjAgentMCPServer {
	raw := strings.TrimSpace(common.AgentEnv("XJ_AGENT_MCP_SERVERS"))
	if raw == "" {
		return nil
	}
	var servers []xjAgentMCPServer
	if err := json.Unmarshal([]byte(raw), &servers); err != nil {
		common.SysError("xj agent mcp config invalid: " + err.Error())
		return nil
	}
	return servers
}

// xjAgentMCPConfigFromDB 从后台配置表读取 MCP 服务配置。
func xjAgentMCPConfigFromDB() ([]xjAgentMCPServer, []*model.XjAgentMCPServer) {
	rows, err := model.ListXjAgentMCPServers()
	if err != nil {
		common.SysError("xj agent mcp db config load failed: " + err.Error())
		return nil, nil
	}
	out := make([]xjAgentMCPServer, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		out = append(out, xjAgentMCPServerFromRow(row))
	}
	return out, rows
}

func xjAgentMCPNormalizeServer(srv xjAgentMCPServer) (xjAgentMCPServer, bool) {
	srv.Name = strings.TrimSpace(srv.Name)
	srv.URL = strings.TrimSpace(srv.URL)
	srv.Command = strings.TrimSpace(srv.Command)
	if srv.Name == "" || (srv.URL == "" && srv.Command == "") {
		return srv, false
	}
	if srv.URL != "" && srv.Command != "" {
		return srv, false
	}
	return srv, true
}

// xjAgentReloadMCPExtensions 重新加载 MCP 配置并刷新工具注册表（管理员后台修改后调用）。
func xjAgentReloadMCPExtensions() {
	xjAgentMCPReloadMu.Lock()
	defer xjAgentMCPReloadMu.Unlock()

	xjAgentExtMu.Lock()
	xjAgentDynamicTools = map[string]xjAgentToolSpec{}
	xjAgentMCPMeta = map[string]xjAgentMCPToolMeta{}
	xjAgentMCPCatalog = map[string]xjAgentMCPCatalogEntry{}
	xjAgentMCPServers = map[string]xjAgentMCPServer{}
	xjAgentMCPLoadErrors = map[string]string{}
	xjAgentExtMu.Unlock()

	if v := strings.TrimSpace(common.AgentEnv("XJ_AGENT_MCP_DIRECT_LIMIT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 5 && n <= 120 {
			xjAgentMCPDirectLimit = n
		}
	}

	merged := map[string]xjAgentMCPServer{}
	for _, rawSrv := range xjAgentMCPConfigFromEnv() {
		srv, ok := xjAgentMCPNormalizeServer(rawSrv)
		if !ok {
			continue
		}
		srv.Enabled = true
		merged[srv.Name] = srv
	}
	dbServers, _ := xjAgentMCPConfigFromDB()
	for _, rawSrv := range dbServers {
		srv, ok := xjAgentMCPNormalizeServer(rawSrv)
		if !ok {
			continue
		}
		if !srv.Enabled {
			delete(merged, srv.Name)
			continue
		}
		merged[srv.Name] = srv
	}
	names := make([]string, 0, len(merged))
	for name := range merged {
		names = append(names, name)
	}
	sort.Strings(names)

	loadedDirect, catalogCount, serverCount := 0, 0, 0
	for _, name := range names {
		srv := merged[name]
		xjAgentExtMu.Lock()
		xjAgentMCPServers[srv.Name] = srv
		xjAgentExtMu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		tools, err := xjAgentMCPListTools(ctx, srv)
		cancel()
		if err != nil {
			xjAgentExtMu.Lock()
			xjAgentMCPLoadErrors[srv.Name] = xjTruncate(err.Error(), 300)
			xjAgentExtMu.Unlock()
			common.SysError("xj agent mcp list tools failed (" + srv.Name + "): " + err.Error())
			continue
		}
		serverCount++
		xjAgentExtMu.Lock()
		for _, t := range tools {
			remote := strings.TrimSpace(t.Name)
			if remote == "" {
				continue
			}
			local := "mcp__" + xjAgentSanitizeToolPart(srv.Name) + "__" + xjAgentSanitizeToolPart(remote)
			if len(local) > 64 {
				local = local[:64]
			}
			if _, exists := xjAgentMCPCatalog[local]; exists {
				continue
			}
			params := t.InputSchema
			if params == nil || params["type"] == nil {
				params = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			desc := strings.TrimSpace(t.Description)
			if desc == "" {
				desc = "调用 MCP 服务 " + srv.Name + " 的工具 " + remote
			}
			desc = fmt.Sprintf("[MCP:%s] %s", srv.Name, xjTruncate(desc, 400))
			perm := "exec"
			if ro, ok := t.Annotations["readOnlyHint"].(bool); ok && ro {
				perm = "read"
			}
			xjAgentMCPMeta[local] = xjAgentMCPToolMeta{Server: srv, RemoteName: remote}
			xjAgentMCPCatalog[local] = xjAgentMCPCatalogEntry{
				LocalName: local, RemoteName: remote, ServerName: srv.Name, Description: desc,
			}
			catalogCount++
			if loadedDirect < xjAgentMCPDirectLimit {
				xjAgentDynamicTools[local] = xjAgentToolSpec{
					Name:        local,
					Description: desc,
					Permission:  perm,
					Parameters:  params,
				}
				loadedDirect++
			}
		}
		xjAgentExtMu.Unlock()
	}
	if catalogCount > 0 {
		xjAgentExtMu.Lock()
		for name, spec := range xjAgentMCPMetaToolSpecs() {
			xjAgentDynamicTools[name] = spec
		}
		xjAgentExtMu.Unlock()
		common.SysLog(fmt.Sprintf("xj agent mcp loaded %d servers, %d tools (%d schemas exposed directly)", serverCount, catalogCount, loadedDirect))
	}
}

// xjAgentInitExtensions 在 worker 启动时加载 MCP 工具（环境变量 + 后台数据库配置）。
func xjAgentInitExtensions() {
	xjAgentReloadMCPExtensions()
}

type xjAgentMCPRemoteTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
}

func xjAgentMCPHTTPRPC(ctx context.Context, srv xjAgentMCPServer, method string, params any, id any) (json.RawMessage, error) {
	reqBody := map[string]any{"jsonrpc": "2.0", "method": method}
	if id != nil {
		reqBody["id"] = id
	}
	if params != nil {
		reqBody["params"] = params
	}
	b, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range srv.Headers {
		if strings.TrimSpace(k) != "" {
			req.Header.Set(k, v)
		}
	}
	if srv.OAuth != nil {
		if token, terr := xjAgentMCPOAuthToken(ctx, srv); terr == nil && token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		} else if terr != nil {
			return nil, terr
		}
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (8<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > 8<<20 {
		return nil, fmt.Errorf("MCP 响应过大")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("MCP HTTP %d: %s", resp.StatusCode, xjTruncate(strings.TrimSpace(string(raw)), 200))
	}
	if id == nil {
		return nil, nil
	}
	// 兼容 Streamable HTTP 返回 text/event-stream 的情况：从 SSE data 行里找 JSON-RPC 响应。
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		raw = xjAgentMCPExtractSSEJSON(raw)
	}
	var out struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("MCP 响应解析失败：%v", err)
	}
	if out.Error != nil && out.Error.Message != "" {
		return nil, fmt.Errorf("MCP 错误：%s", out.Error.Message)
	}
	return out.Result, nil
}

func xjAgentMCPExtractSSEJSON(raw []byte) []byte {
	var last []byte
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if strings.HasPrefix(payload, "{") {
			last = []byte(payload)
		}
	}
	if len(last) > 0 {
		return last
	}
	return raw
}

// ---------- stdio MCP 长连接池 ----------
const xjAgentMCPStdioIdleTTL = 5 * time.Minute

type xjAgentStdioResp struct {
	result json.RawMessage
	err    error
}

type xjAgentStdioErrBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *xjAgentStdioErrBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := 8192 - b.buf.Len(); room > 0 {
		if len(p) > room {
			p = p[:room]
		}
		_, _ = b.buf.Write(p)
	}
	return len(p), nil
}

func (b *xjAgentStdioErrBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(b.buf.String())
}

type xjAgentStdioClient struct {
	key       string
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	writeMu   sync.Mutex
	mu        sync.Mutex
	pending   map[int]chan xjAgentStdioResp
	nextID    int
	closed    bool
	closeErr  error
	lastUsed  time.Time
	errBuf    *xjAgentStdioErrBuf
	closeOnce sync.Once
}

var (
	xjAgentMCPStdioPoolMu sync.Mutex
	xjAgentMCPStdioPool   = map[string]*xjAgentStdioClient{}
	xjAgentMCPStdioInitMu sync.Mutex
)

func xjAgentMCPStdioClientKey(srv xjAgentMCPServer) string {
	return srv.Name + "|" + srv.Command + "|" + strings.Join(srv.Args, "\x1f")
}

func (c *xjAgentStdioClient) fail(err error) {
	if err == nil {
		err = fmt.Errorf("MCP stdio 连接已关闭")
	}
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.closeErr = err
		pending := c.pending
		c.pending = map[int]chan xjAgentStdioResp{}
		c.mu.Unlock()
		for _, ch := range pending {
			select {
			case ch <- xjAgentStdioResp{err: err}:
			default:
			}
		}
		if c.stdin != nil {
			_ = c.stdin.Close()
		}
		if c.cmd != nil && c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		xjAgentMCPStdioPoolMu.Lock()
		if xjAgentMCPStdioPool[c.key] == c {
			delete(xjAgentMCPStdioPool, c.key)
		}
		xjAgentMCPStdioPoolMu.Unlock()
	})
}

func (c *xjAgentStdioClient) readLoop(stdout io.Reader) {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var env struct {
			Id     json.RawMessage `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(line), &env) != nil || len(env.Id) == 0 || string(env.Id) == "null" {
			continue
		}
		var id int
		if json.Unmarshal(env.Id, &id) != nil {
			continue
		}
		resp := xjAgentStdioResp{result: env.Result}
		if env.Error != nil && env.Error.Message != "" {
			resp.err = fmt.Errorf("MCP 错误：%s", env.Error.Message)
		}
		c.mu.Lock()
		ch := c.pending[id]
		delete(c.pending, id)
		c.mu.Unlock()
		if ch != nil {
			ch <- resp
		}
	}
	err := scanner.Err()
	if err == nil {
		msg := c.errBuf.String()
		if msg != "" {
			err = fmt.Errorf("MCP stdio 进程结束：%s", xjTruncate(msg, 200))
		} else {
			err = fmt.Errorf("MCP stdio 进程结束")
		}
	}
	c.fail(err)
}

func (c *xjAgentStdioClient) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	ch := make(chan xjAgentStdioResp, 1)
	c.mu.Lock()
	if c.closed {
		err := c.closeErr
		c.mu.Unlock()
		if err == nil {
			err = fmt.Errorf("MCP stdio 连接已关闭")
		}
		return nil, err
	}
	c.nextID++
	id := c.nextID
	c.pending[id] = ch
	c.lastUsed = time.Now()
	c.mu.Unlock()

	body := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		body["params"] = params
	}
	line, err := json.Marshal(body)
	if err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, err
	}
	c.writeMu.Lock()
	_, err = c.stdin.Write(append(line, '\n'))
	c.writeMu.Unlock()
	if err != nil {
		c.fail(err)
		return nil, fmt.Errorf("MCP stdio 写入失败：%v", err)
	}
	select {
	case resp := <-ch:
		return resp.result, resp.err
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, ctx.Err()
	}
}

func (c *xjAgentStdioClient) notify(method string, params any) error {
	body := map[string]any{"jsonrpc": "2.0", "method": method}
	if params != nil {
		body["params"] = params
	}
	line, err := json.Marshal(body)
	if err != nil {
		return err
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return fmt.Errorf("MCP stdio 连接已关闭")
	}
	c.lastUsed = time.Now()
	c.mu.Unlock()
	c.writeMu.Lock()
	_, err = c.stdin.Write(append(line, '\n'))
	c.writeMu.Unlock()
	if err != nil {
		c.fail(err)
		return err
	}
	return nil
}

func xjAgentMCPNewStdioClient(ctx context.Context, srv xjAgentMCPServer) (*xjAgentStdioClient, error) {
	cmd := exec.Command(srv.Command, srv.Args...)
	cmd.Dir = os.TempDir()
	env := os.Environ()
	for k, v := range srv.Env {
		if strings.TrimSpace(k) != "" {
			env = append(env, k+"="+v)
		}
	}
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	errBuf := &xjAgentStdioErrBuf{}
	cmd.Stderr = errBuf
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &xjAgentStdioClient{
		key:      xjAgentMCPStdioClientKey(srv),
		cmd:      cmd,
		stdin:    stdin,
		pending:  map[int]chan xjAgentStdioResp{},
		errBuf:   errBuf,
		lastUsed: time.Now(),
	}
	go c.readLoop(stdout)
	go func() {
		werr := cmd.Wait()
		if werr == nil {
			werr = fmt.Errorf("MCP stdio 进程已退出")
		}
		msg := errBuf.String()
		if msg != "" {
			werr = fmt.Errorf("MCP stdio 进程结束：%s", xjTruncate(msg, 200))
		}
		c.fail(werr)
	}()
	if _, err := c.request(ctx, "initialize", map[string]any{
		"protocolVersion": "2025-03-26",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "astra-agent", "version": common.Version},
	}); err != nil {
		c.fail(err)
		return nil, err
	}
	if err := c.notify("notifications/initialized", nil); err != nil {
		c.fail(err)
		return nil, err
	}
	return c, nil
}

var xjAgentMCPStdioJanitorOnce sync.Once

func xjAgentMCPPruneStdioPool(now time.Time) {
	xjAgentMCPStdioPoolMu.Lock()
	expiredClients := make([]*xjAgentStdioClient, 0)
	for k, c := range xjAgentMCPStdioPool {
		c.mu.Lock()
		expired := c.closed || now.Sub(c.lastUsed) > xjAgentMCPStdioIdleTTL
		c.mu.Unlock()
		if expired {
			delete(xjAgentMCPStdioPool, k)
			expiredClients = append(expiredClients, c)
		}
	}
	xjAgentMCPStdioPoolMu.Unlock()
	for _, c := range expiredClients {
		c.fail(fmt.Errorf("MCP stdio 连接空闲回收"))
	}
}

func xjAgentMCPAcquireStdio(ctx context.Context, srv xjAgentMCPServer) (*xjAgentStdioClient, error) {
	key := xjAgentMCPStdioClientKey(srv)
	xjAgentMCPStdioJanitorOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for now := range ticker.C {
				xjAgentMCPPruneStdioPool(now)
			}
		}()
	})
	xjAgentMCPPruneStdioPool(time.Now())
	xjAgentMCPStdioPoolMu.Lock()
	if c := xjAgentMCPStdioPool[key]; c != nil {
		c.mu.Lock()
		ok := !c.closed
		c.mu.Unlock()
		if ok {
			xjAgentMCPStdioPoolMu.Unlock()
			return c, nil
		}
		delete(xjAgentMCPStdioPool, key)
	}
	xjAgentMCPStdioPoolMu.Unlock()

	xjAgentMCPStdioInitMu.Lock()
	defer xjAgentMCPStdioInitMu.Unlock()
	xjAgentMCPStdioPoolMu.Lock()
	if c := xjAgentMCPStdioPool[key]; c != nil {
		c.mu.Lock()
		ok := !c.closed
		c.mu.Unlock()
		if ok {
			xjAgentMCPStdioPoolMu.Unlock()
			return c, nil
		}
		delete(xjAgentMCPStdioPool, key)
	}
	xjAgentMCPStdioPoolMu.Unlock()
	c, err := xjAgentMCPNewStdioClient(ctx, srv)
	if err != nil {
		return nil, err
	}
	xjAgentMCPStdioPoolMu.Lock()
	xjAgentMCPStdioPool[key] = c
	xjAgentMCPStdioPoolMu.Unlock()
	return c, nil
}

// xjAgentMCPStdioRoundTrip 复用长连接 stdio MCP 进程；首次连接完成 initialize 握手，后续调用直接复用。
func xjAgentMCPStdioRoundTrip(ctx context.Context, srv xjAgentMCPServer, method string, params any, _ int) (json.RawMessage, error) {
	if method == "initialize" {
		return json.RawMessage(`{}`), nil
	}
	callCtx := ctx
	if _, has := ctx.Deadline(); !has {
		var cancel context.CancelFunc
		callCtx, cancel = context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
	}
	c, err := xjAgentMCPAcquireStdio(callCtx, srv)
	if err != nil {
		return nil, err
	}
	return c.request(callCtx, method, params)
}

func xjAgentMCPRPC(ctx context.Context, srv xjAgentMCPServer, method string, params any, id any) (json.RawMessage, error) {
	if srv.isStdio() {
		if id == nil {
			return nil, nil
		}
		wantID := 2
		if n, ok := id.(int); ok {
			wantID = n
		}
		return xjAgentMCPStdioRoundTrip(ctx, srv, method, params, wantID)
	}
	return xjAgentMCPHTTPRPC(ctx, srv, method, params, id)
}

func xjAgentMCPListTools(ctx context.Context, srv xjAgentMCPServer) ([]xjAgentMCPRemoteTool, error) {
	if !srv.isStdio() {
		// 标准 Streamable HTTP MCP 握手；部分服务不要求 initialize，失败也继续尝试 tools/list。
		_, _ = xjAgentMCPHTTPRPC(ctx, srv, "initialize", map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "astra-agent", "version": common.Version},
		}, 1)
		_, _ = xjAgentMCPHTTPRPC(ctx, srv, "notifications/initialized", nil, nil)
	}
	var all []xjAgentMCPRemoteTool
	cursor := ""
	for page := 0; page < 5; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := xjAgentMCPRPC(ctx, srv, "tools/list", params, 2)
		if err != nil {
			return nil, err
		}
		var res struct {
			Tools      []xjAgentMCPRemoteTool `json:"tools"`
			NextCursor string                 `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return nil, err
		}
		all = append(all, res.Tools...)
		if res.NextCursor == "" {
			break
		}
		cursor = res.NextCursor
	}
	return all, nil
}

// ---------- OAuth 客户端凭证 / 授权码 / 刷新令牌 / 元数据发现 ----------
type xjAgentMCPOAuthStored struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ExpiresAt    int64  `json:"expires_at,omitempty"`
	TokenURL     string `json:"token_url,omitempty"`
	Scope        string `json:"scope,omitempty"`
}

type xjAgentMCPOAuthPKCEState struct {
	Server      string `json:"server"`
	Verifier    string `json:"verifier"`
	RedirectURI string `json:"redirect_uri"`
	TokenURL    string `json:"token_url"`
	ExpiresAt   int64  `json:"expires_at"`
}

var xjAgentMCPOAuthStatesMu sync.Mutex

func xjAgentMCPOAuthStateDir() string {
	return filepath.Join(xjAgentMCPOAuthStoreDir(), "pending")
}

func xjAgentMCPOAuthStatePath(state string) string {
	sum := sha256.Sum256([]byte(state))
	return filepath.Join(xjAgentMCPOAuthStateDir(), base64.RawURLEncoding.EncodeToString(sum[:])+".json")
}

func xjAgentMCPOAuthPruneStatesLocked(now time.Time) {
	entries, err := os.ReadDir(xjAgentMCPOAuthStateDir())
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		p := filepath.Join(xjAgentMCPOAuthStateDir(), ent.Name())
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var st xjAgentMCPOAuthPKCEState
		if json.Unmarshal(raw, &st) != nil || now.Unix() > st.ExpiresAt {
			_ = os.Remove(p)
		}
	}
}

func xjAgentMCPOAuthSaveState(state string, st xjAgentMCPOAuthPKCEState) error {
	dir := xjAgentMCPOAuthStateDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".state-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, xjAgentMCPOAuthStatePath(state)); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func xjAgentMCPOAuthConsumeState(state string) (xjAgentMCPOAuthPKCEState, bool) {
	path := xjAgentMCPOAuthStatePath(state)
	raw, err := os.ReadFile(path)
	if err != nil {
		return xjAgentMCPOAuthPKCEState{}, false
	}
	_ = os.Remove(path)
	var st xjAgentMCPOAuthPKCEState
	if json.Unmarshal(raw, &st) != nil {
		return xjAgentMCPOAuthPKCEState{}, false
	}
	return st, true
}

func xjAgentMCPOAuthUsesAuthCode(o *xjAgentMCPOAuth) bool {
	if o == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(o.GrantType), "authorization_code") ||
		strings.TrimSpace(o.AuthorizationURL) != "" ||
		strings.TrimSpace(o.RedirectURI) != "" ||
		strings.TrimSpace(o.RefreshToken) != ""
}

func xjAgentMCPOAuthSafeName(name string) string {
	name = strings.TrimSpace(name)
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := b.String()
	if out == "" || out == "." || out == ".." {
		out = "default"
	}
	return out
}

func xjAgentMCPOAuthStoreDir() string {
	if dir := strings.TrimSpace(common.AgentEnv("XJ_AGENT_MCP_OAUTH_DIR")); dir != "" {
		return dir
	}
	return "/opt/astra/agent_mcp_oauth"
}

func xjAgentMCPOAuthStorePath(serverName string) string {
	return filepath.Join(xjAgentMCPOAuthStoreDir(), xjAgentMCPOAuthSafeName(serverName)+".json")
}

func xjAgentMCPOAuthLoadStored(serverName string) (xjAgentMCPOAuthStored, bool) {
	raw, err := os.ReadFile(xjAgentMCPOAuthStorePath(serverName))
	if err != nil {
		return xjAgentMCPOAuthStored{}, false
	}
	var st xjAgentMCPOAuthStored
	if json.Unmarshal(raw, &st) != nil {
		return xjAgentMCPOAuthStored{}, false
	}
	return st, true
}

func xjAgentMCPOAuthSaveStored(serverName string, st xjAgentMCPOAuthStored) error {
	dir := xjAgentMCPOAuthStoreDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".oauth-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, xjAgentMCPOAuthStorePath(serverName)); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func xjAgentMCPOAuthResolveEndpoints(ctx context.Context, srv xjAgentMCPServer) (string, string, error) {
	if srv.OAuth == nil {
		return "", "", fmt.Errorf("MCP 服务未配置 OAuth")
	}
	authorizeURL := strings.TrimSpace(srv.OAuth.AuthorizationURL)
	tokenURL := strings.TrimSpace(srv.OAuth.TokenURL)
	if authorizeURL != "" && tokenURL != "" {
		return authorizeURL, tokenURL, nil
	}
	disc := strings.TrimSpace(srv.OAuth.DiscoveryURL)
	if disc == "" {
		if u, err := url.Parse(srv.URL); err == nil && u.Host != "" {
			disc = u.Scheme + "://" + u.Host + "/.well-known/oauth-protected-resource"
		}
	}
	if disc != "" {
		meta, err := xjAgentHTTPGetJSON(ctx, disc, srv.Headers)
		if err == nil {
			if tokenURL == "" {
				if ep, ok := meta["token_endpoint"].(string); ok {
					tokenURL = ep
				}
			}
			if authorizeURL == "" {
				if ep, ok := meta["authorization_endpoint"].(string); ok {
					authorizeURL = ep
				}
			}
			if arr, ok := meta["authorization_servers"].([]any); ok && len(arr) > 0 {
				if issuer, ok := arr[0].(string); ok && issuer != "" {
					if m2, e2 := xjAgentHTTPGetJSON(ctx, strings.TrimRight(issuer, "/")+"/.well-known/oauth-authorization-server", srv.Headers); e2 == nil {
						if tokenURL == "" {
							if ep, ok := m2["token_endpoint"].(string); ok {
								tokenURL = ep
							}
						}
						if authorizeURL == "" {
							if ep, ok := m2["authorization_endpoint"].(string); ok {
								authorizeURL = ep
							}
						}
					}
				}
			}
		}
	}
	if tokenURL == "" {
		return "", "", fmt.Errorf("MCP OAuth 未找到 token_endpoint（服务 %s）", srv.Name)
	}
	return authorizeURL, tokenURL, nil
}

func xjAgentMCPOAuthFormToken(ctx context.Context, tokenURL string, form url.Values) (xjAgentMCPOAuthStored, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return xjAgentMCPOAuthStored{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return xjAgentMCPOAuthStored{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return xjAgentMCPOAuthStored{}, fmt.Errorf("MCP OAuth token HTTP %d: %s", resp.StatusCode, xjTruncate(string(raw), 160))
	}
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		Scope        string `json:"scope"`
	}
	if err := json.Unmarshal(raw, &tok); err != nil || tok.AccessToken == "" {
		return xjAgentMCPOAuthStored{}, fmt.Errorf("MCP OAuth token 响应无效")
	}
	ttl := time.Duration(tok.ExpiresIn) * time.Second
	if ttl < time.Minute {
		ttl = 5 * time.Minute
	}
	return xjAgentMCPOAuthStored{
		AccessToken:  tok.AccessToken,
		RefreshToken: tok.RefreshToken,
		ExpiresAt:    time.Now().Add(ttl).Unix(),
		Scope:        tok.Scope,
	}, nil
}

func xjAgentMCPOAuthCacheSet(srv xjAgentMCPServer, st xjAgentMCPOAuthStored) {
	cacheKey := srv.Name + "|" + srv.URL
	expiry := time.Unix(st.ExpiresAt, 0)
	if st.ExpiresAt == 0 {
		expiry = time.Now().Add(5 * time.Minute)
	}
	xjAgentMCPTokenMu.Lock()
	xjAgentMCPTokenCache[cacheKey] = struct {
		Token  string
		Expiry time.Time
	}{Token: st.AccessToken, Expiry: expiry}
	xjAgentMCPTokenMu.Unlock()
}

func xjAgentMCPOAuthToken(ctx context.Context, srv xjAgentMCPServer) (string, error) {
	if srv.OAuth == nil {
		return "", nil
	}
	cacheKey := srv.Name + "|" + srv.URL
	xjAgentMCPTokenMu.Lock()
	if ent, ok := xjAgentMCPTokenCache[cacheKey]; ok && ent.Token != "" && time.Now().Add(30*time.Second).Before(ent.Expiry) {
		xjAgentMCPTokenMu.Unlock()
		return ent.Token, nil
	}
	xjAgentMCPTokenMu.Unlock()

	if xjAgentMCPOAuthUsesAuthCode(srv.OAuth) {
		st, ok := xjAgentMCPOAuthLoadStored(srv.Name)
		if ok && st.AccessToken != "" && time.Now().Add(30*time.Second).Before(time.Unix(st.ExpiresAt, 0)) {
			xjAgentMCPOAuthCacheSet(srv, st)
			return st.AccessToken, nil
		}
		if !ok {
			ref := strings.TrimSpace(srv.OAuth.RefreshToken)
			if ref == "" {
				return "", fmt.Errorf("MCP OAuth 尚未授权（服务 %s），请管理员完成 OAuth 授权", srv.Name)
			}
			st = xjAgentMCPOAuthStored{RefreshToken: ref, Scope: srv.OAuth.Scope}
		}
		if st.RefreshToken == "" {
			return "", fmt.Errorf("MCP OAuth 访问令牌已过期且无 refresh_token（服务 %s），请重新授权", srv.Name)
		}
		if st.TokenURL == "" {
			st.TokenURL = strings.TrimSpace(srv.OAuth.TokenURL)
		}
		if st.TokenURL == "" {
			_, resolvedTokenURL, rerr := xjAgentMCPOAuthResolveEndpoints(ctx, srv)
			if rerr != nil {
				return "", rerr
			}
			st.TokenURL = resolvedTokenURL
		}
		form := url.Values{}
		form.Set("grant_type", "refresh_token")
		form.Set("refresh_token", st.RefreshToken)
		form.Set("client_id", srv.OAuth.ClientID)
		if srv.OAuth.ClientSecret != "" {
			form.Set("client_secret", srv.OAuth.ClientSecret)
		}
		if srv.OAuth.Scope != "" {
			form.Set("scope", srv.OAuth.Scope)
		}
		fresh, err := xjAgentMCPOAuthFormToken(ctx, st.TokenURL, form)
		if err != nil {
			return "", fmt.Errorf("MCP OAuth 刷新令牌失败：%v", err)
		}
		if fresh.RefreshToken == "" {
			fresh.RefreshToken = st.RefreshToken
		}
		fresh.TokenURL = st.TokenURL
		if fresh.Scope == "" {
			fresh.Scope = st.Scope
		}
		_ = xjAgentMCPOAuthSaveStored(srv.Name, fresh)
		xjAgentMCPOAuthCacheSet(srv, fresh)
		return fresh.AccessToken, nil
	}

	_, tokenURL, err := xjAgentMCPOAuthResolveEndpoints(ctx, srv)
	if err != nil {
		return "", err
	}
	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", srv.OAuth.ClientID)
	form.Set("client_secret", srv.OAuth.ClientSecret)
	if srv.OAuth.Scope != "" {
		form.Set("scope", srv.OAuth.Scope)
	}
	st, err := xjAgentMCPOAuthFormToken(ctx, tokenURL, form)
	if err != nil {
		return "", err
	}
	xjAgentMCPOAuthCacheSet(srv, st)
	return st.AccessToken, nil
}

// xjAgentMCPOAuthStart 生成授权码 + PKCE 授权链接，并记录一次性 state。
func xjAgentMCPOAuthStart(ctx context.Context, serverName string) (string, string, error) {
	serverName = strings.TrimSpace(serverName)
	xjAgentExtMu.RLock()
	srv, ok := xjAgentMCPServers[serverName]
	xjAgentExtMu.RUnlock()
	if !ok {
		return "", "", fmt.Errorf("MCP 服务不存在：%s", serverName)
	}
	if srv.OAuth == nil {
		return "", "", fmt.Errorf("MCP 服务未配置 OAuth：%s", serverName)
	}
	authorizeURL, tokenURL, err := xjAgentMCPOAuthResolveEndpoints(ctx, srv)
	if err != nil {
		return "", "", err
	}
	if authorizeURL == "" {
		return "", "", fmt.Errorf("MCP OAuth 未找到 authorization_endpoint（服务 %s）", serverName)
	}
	redirectURI := strings.TrimSpace(srv.OAuth.RedirectURI)
	if redirectURI == "" {
		base := strings.TrimSpace(os.Getenv("XJ_PUBLIC_BASE_URL"))
		if base == "" {
			base = "https://astra.badhope.top"
		}
		redirectURI = strings.TrimRight(base, "/") + "/api/xj/agent/mcp/oauth/callback"
	}
	stateRaw := make([]byte, 24)
	verifierRaw := make([]byte, 32)
	if _, err := rand.Read(stateRaw); err != nil {
		return "", "", err
	}
	if _, err := rand.Read(verifierRaw); err != nil {
		return "", "", err
	}
	state := base64.RawURLEncoding.EncodeToString(stateRaw)
	verifier := base64.RawURLEncoding.EncodeToString(verifierRaw)
	challengeSum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(challengeSum[:])

	now := time.Now()
	xjAgentMCPOAuthStatesMu.Lock()
	xjAgentMCPOAuthPruneStatesLocked(now)
	saveErr := xjAgentMCPOAuthSaveState(state, xjAgentMCPOAuthPKCEState{
		Server:      serverName,
		Verifier:    verifier,
		RedirectURI: redirectURI,
		TokenURL:    tokenURL,
		ExpiresAt:   now.Add(10 * time.Minute).Unix(),
	})
	xjAgentMCPOAuthStatesMu.Unlock()
	if saveErr != nil {
		return "", "", fmt.Errorf("保存 OAuth state 失败：%v", saveErr)
	}

	u, err := url.Parse(authorizeURL)
	if err != nil {
		return "", "", err
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", srv.OAuth.ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	if srv.OAuth.Scope != "" {
		q.Set("scope", srv.OAuth.Scope)
	}
	u.RawQuery = q.Encode()
	return u.String(), state, nil
}

// xjAgentMCPOAuthComplete 用授权码换取访问令牌并持久化到本地受限文件。
func xjAgentMCPOAuthComplete(ctx context.Context, state, code string) error {
	state = strings.TrimSpace(state)
	code = strings.TrimSpace(code)
	if state == "" || code == "" {
		return fmt.Errorf("缺少 OAuth state 或 code")
	}
	xjAgentMCPOAuthStatesMu.Lock()
	pkce, ok := xjAgentMCPOAuthConsumeState(state)
	xjAgentMCPOAuthStatesMu.Unlock()
	if !ok {
		return fmt.Errorf("OAuth state 无效或已使用")
	}
	if time.Now().Unix() > pkce.ExpiresAt {
		return fmt.Errorf("OAuth state 已过期，请重新发起授权")
	}
	xjAgentExtMu.RLock()
	srv, exists := xjAgentMCPServers[pkce.Server]
	xjAgentExtMu.RUnlock()
	if !exists || srv.OAuth == nil {
		return fmt.Errorf("MCP 服务配置已变化，请重新发起授权")
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", pkce.RedirectURI)
	form.Set("client_id", srv.OAuth.ClientID)
	if srv.OAuth.ClientSecret != "" {
		form.Set("client_secret", srv.OAuth.ClientSecret)
	}
	form.Set("code_verifier", pkce.Verifier)
	tok, err := xjAgentMCPOAuthFormToken(ctx, pkce.TokenURL, form)
	if err != nil {
		return err
	}
	tok.TokenURL = pkce.TokenURL
	if tok.Scope == "" {
		tok.Scope = srv.OAuth.Scope
	}
	if err := xjAgentMCPOAuthSaveStored(pkce.Server, tok); err != nil {
		return fmt.Errorf("保存 OAuth 令牌失败：%v", err)
	}
	xjAgentMCPOAuthCacheSet(srv, tok)
	// 授权完成后立即重载工具注册表，让新授权的 MCP 工具马上可用。
	xjAgentReloadMCPExtensions()
	return nil
}

func xjAgentMCPOAuthStatus(serverName string) map[string]any {
	xjAgentExtMu.RLock()
	srv, ok := xjAgentMCPServers[serverName]
	xjAgentExtMu.RUnlock()
	if !ok {
		return map[string]any{"exists": false}
	}
	configured := srv.OAuth != nil
	authCode := configured && xjAgentMCPOAuthUsesAuthCode(srv.OAuth)
	st, hasToken := xjAgentMCPOAuthLoadStored(serverName)
	expired := hasToken && st.ExpiresAt > 0 && time.Now().Unix() >= st.ExpiresAt
	out := map[string]any{
		"exists":        true,
		"configured":    configured,
		"auth_code":     authCode,
		"authorized":    hasToken && st.AccessToken != "" && (!expired || st.RefreshToken != ""),
		"has_refresh":   hasToken && st.RefreshToken != "",
		"needs_auth":    authCode && (!hasToken || st.AccessToken == "") && !(hasToken && st.RefreshToken != ""),
		"expired":       expired,
		"expires_at":    st.ExpiresAt,
		"token_url_set": configured && strings.TrimSpace(srv.OAuth.TokenURL) != "",
	}
	xjAgentExtMu.RLock()
	out["load_error"] = xjAgentMCPLoadErrors[serverName]
	xjAgentExtMu.RUnlock()
	return out
}

func xjAgentHTTPGetJSON(ctx context.Context, rawURL string, headers map[string]string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		if strings.TrimSpace(k) != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var out map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// ---------- MCP 工具调用 / 搜索 / resources & prompts ----------
func xjAgentMCPCallTool(ctx context.Context, localName, input string) (string, error) {
	args := map[string]any{}
	if strings.TrimSpace(input) != "" {
		if err := json.Unmarshal([]byte(input), &args); err != nil {
			args = map[string]any{"input": input}
		}
	}
	return xjAgentMCPCallToolArgs(ctx, localName, args)
}

func xjAgentMCPCallToolArgs(ctx context.Context, localName string, args map[string]any) (string, error) {
	localName = strings.ToLower(strings.TrimSpace(localName))
	xjAgentExtMu.RLock()
	meta, ok := xjAgentMCPMeta[localName]
	xjAgentExtMu.RUnlock()
	if !ok {
		return "", fmt.Errorf("MCP 工具不存在：%s", localName)
	}
	callCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	raw, err := xjAgentMCPRPC(callCtx, meta.Server, "tools/call", map[string]any{"name": meta.RemoteName, "arguments": args}, 3)
	if err != nil {
		return "", err
	}
	var res struct {
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			MimeType string `json:"mimeType"`
		} `json:"content"`
		StructuredContent any  `json:"structuredContent"`
		IsError           bool `json:"isError"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return xjTruncate(string(raw), 4000), nil
	}
	parts := make([]string, 0, len(res.Content))
	for _, c := range res.Content {
		if strings.TrimSpace(c.Text) != "" {
			parts = append(parts, c.Text)
		} else if c.Type == "image" {
			parts = append(parts, fmt.Sprintf("[image: %s]", c.MimeType))
		} else if c.Type == "resource" {
			parts = append(parts, c.Text)
		}
	}
	text := strings.TrimSpace(strings.Join(parts, "\n"))
	if text == "" && res.StructuredContent != nil {
		if b, err := json.Marshal(res.StructuredContent); err == nil {
			text = string(b)
		}
	}
	if text == "" {
		text = xjTruncate(string(raw), 4000)
	}
	if res.IsError {
		return "", fmt.Errorf("MCP 工具返回错误：%s", xjTruncate(text, 1000))
	}
	return text, nil
}

func xjAgentMCPSearchTools(input string) (string, error) {
	var req struct {
		Query  string `json:"query"`
		Server string `json:"server"`
		Limit  int    `json:"limit"`
	}
	if strings.TrimSpace(input) != "" {
		_ = json.Unmarshal([]byte(input), &req)
	}
	req.Query = strings.ToLower(strings.TrimSpace(req.Query))
	req.Server = strings.ToLower(strings.TrimSpace(req.Server))
	if req.Limit <= 0 || req.Limit > 20 {
		req.Limit = 8
	}
	xjAgentExtMu.RLock()
	list := make([]xjAgentMCPCatalogEntry, 0, len(xjAgentMCPCatalog))
	for _, e := range xjAgentMCPCatalog {
		list = append(list, e)
	}
	xjAgentExtMu.RUnlock()
	sort.Slice(list, func(i, j int) bool { return list[i].LocalName < list[j].LocalName })
	out := make([]map[string]any, 0, req.Limit)
	for _, e := range list {
		if req.Server != "" && !strings.Contains(strings.ToLower(e.ServerName), req.Server) {
			continue
		}
		if req.Query != "" && !strings.Contains(strings.ToLower(e.LocalName+" "+e.Description+" "+e.RemoteName), req.Query) {
			continue
		}
		out = append(out, map[string]any{"name": e.LocalName, "server": e.ServerName, "description": xjTruncate(e.Description, 160)})
		if len(out) >= req.Limit {
			break
		}
	}
	b, _ := json.Marshal(out)
	return string(b), nil
}

func xjAgentMCPResource(input string) (string, error) {
	var req struct {
		Server    string         `json:"server"`
		Action    string         `json:"action"`
		URI       string         `json:"uri"`
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if err := json.Unmarshal([]byte(input), &req); err != nil {
		return "", fmt.Errorf("mcp_resource 参数不是合法 JSON：%v", err)
	}
	req.Server = strings.TrimSpace(req.Server)
	req.Action = strings.ToLower(strings.TrimSpace(req.Action))
	xjAgentExtMu.RLock()
	srv, ok := xjAgentMCPServers[req.Server]
	xjAgentExtMu.RUnlock()
	if !ok {
		return "", fmt.Errorf("MCP 服务不存在：%s", req.Server)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var method string
	var params map[string]any
	switch req.Action {
	case "list_resources":
		method, params = "resources/list", map[string]any{}
	case "read_resource":
		if req.URI == "" {
			return "", fmt.Errorf("read_resource 需要 uri")
		}
		method, params = "resources/read", map[string]any{"uri": req.URI}
	case "list_prompts":
		method, params = "prompts/list", map[string]any{}
	case "get_prompt":
		if req.Name == "" {
			return "", fmt.Errorf("get_prompt 需要 name")
		}
		args := req.Arguments
		if args == nil {
			args = map[string]any{}
		}
		method, params = "prompts/get", map[string]any{"name": req.Name, "arguments": args}
	default:
		return "", fmt.Errorf("不支持的 action：%s", req.Action)
	}
	raw, err := xjAgentMCPRPC(ctx, srv, method, params, 4)
	if err != nil {
		return "", err
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "  "); err == nil {
		return xjTruncate(pretty.String(), 8000), nil
	}
	return xjTruncate(string(raw), 8000), nil
}

// xjAgentMCPResolveName 支持用全名或远端短名查找已加载的 MCP 工具。
func xjAgentMCPResolveName(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return ""
	}
	xjAgentExtMu.RLock()
	defer xjAgentExtMu.RUnlock()
	if _, ok := xjAgentMCPMeta[n]; ok {
		return n
	}
	for local, e := range xjAgentMCPCatalog {
		if strings.ToLower(e.RemoteName) == n || strings.HasSuffix(local, "__"+xjAgentSanitizeToolPart(n)) {
			return local
		}
	}
	return n
}
