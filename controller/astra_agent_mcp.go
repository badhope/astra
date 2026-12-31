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
type astraAgentMCPOAuth struct {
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

type astraAgentMCPServer struct {
	Name    string              `json:"name"`
	Enabled bool                `json:"enabled,omitempty"`
	URL     string              `json:"url,omitempty"`
	Headers map[string]string   `json:"headers,omitempty"`
	Command string              `json:"command,omitempty"`
	Args    []string            `json:"args,omitempty"`
	Env     map[string]string   `json:"env,omitempty"`
	OAuth   *astraAgentMCPOAuth `json:"oauth,omitempty"`
}

type astraAgentMCPToolMeta struct {
	Server     astraAgentMCPServer
	RemoteName string
}

type astraAgentMCPCatalogEntry struct {
	LocalName   string
	RemoteName  string
	ServerName  string
	Description string
}

var (
	astraAgentExtMu         sync.RWMutex
	astraAgentDynamicTools  = map[string]astraAgentToolSpec{}
	astraAgentMCPMeta       = map[string]astraAgentMCPToolMeta{}
	astraAgentMCPCatalog    = map[string]astraAgentMCPCatalogEntry{}
	astraAgentMCPServers    = map[string]astraAgentMCPServer{}
	astraAgentMCPTokenCache = map[string]struct {
		Token  string
		Expiry time.Time
	}{}
	astraAgentMCPTokenMu     sync.Mutex
	astraAgentMCPDirectLimit = 40
	astraAgentMCPLoadErrors  = map[string]string{}
	astraAgentMCPReloadMu    sync.Mutex
)

func astraAgentDynamicToolSpecByName(name string) (astraAgentToolSpec, bool) {
	astraAgentExtMu.RLock()
	defer astraAgentExtMu.RUnlock()
	spec, ok := astraAgentDynamicTools[strings.ToLower(strings.TrimSpace(name))]
	return spec, ok
}

func astraAgentDynamicToolSpecs() []astraAgentToolSpec {
	astraAgentExtMu.RLock()
	defer astraAgentExtMu.RUnlock()
	names := make([]string, 0, len(astraAgentDynamicTools))
	for n := range astraAgentDynamicTools {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]astraAgentToolSpec, 0, len(names))
	for _, n := range names {
		out = append(out, astraAgentDynamicTools[n])
	}
	return out
}

func astraAgentAllToolSpecs() []astraAgentToolSpec {
	out := make([]astraAgentToolSpec, 0, len(astraAgentToolRegistry)+16)
	out = append(out, astraAgentToolRegistry...)
	out = append(out, astraAgentDynamicToolSpecs()...)
	return out
}

func astraAgentSanitizeToolPart(s string) string {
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

func (s astraAgentMCPServer) isStdio() bool {
	return strings.TrimSpace(s.Command) != ""
}

func astraAgentMCPMetaToolSpecs() map[string]astraAgentToolSpec {
	return map[string]astraAgentToolSpec{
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
		"mcp_code_mode": {
			Name:        "mcp_code_mode",
			Description: "MCP Code Mode：在受限 JavaScript 沙箱（无文件/网络/require，5 秒超时，输出上限 32KB）里编写代码批量调用 MCP 工具。可用 tools.list() 查看工具，tools.call(name, arguments) 同步调用（也可用 mcp.call 别名），单次最多 8 次调用；禁止嵌套 mcp_code_mode。用 console.log(...) 输出或返回表达式的值。适合把多次 MCP 查询、筛选、聚合收敛到一步完成。",
			Permission:  "exec",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"code": map[string]any{"type": "string", "description": "要执行的 JavaScript 代码；同步调用 tools.call(name, args) / mcp.call(name, args)，用 console.log 输出或返回结果"},
				},
				"required": []string{"code"},
			},
		},
	}
}

// astraAgentMCPConfigFromEnv 从环境变量读取 MCP 配置（兼容旧部署与环境变量托管）。
func astraAgentMCPConfigFromEnv() []astraAgentMCPServer {
	raw := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_MCP_SERVERS"))
	if raw == "" {
		return nil
	}
	var servers []astraAgentMCPServer
	if err := json.Unmarshal([]byte(raw), &servers); err != nil {
		common.SysError("astra agent mcp config invalid: " + err.Error())
		return nil
	}
	return servers
}

// astraAgentMCPConfigFromDB 从后台配置表读取 MCP 服务配置。
func astraAgentMCPConfigFromDB() ([]astraAgentMCPServer, []*model.AstraAgentMCPServer) {
	rows, err := model.ListAstraAgentMCPServers()
	if err != nil {
		common.SysError("astra agent mcp db config load failed: " + err.Error())
		return nil, nil
	}
	out := make([]astraAgentMCPServer, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		out = append(out, astraAgentMCPServerFromRow(row))
	}
	return out, rows
}

func astraAgentMCPNormalizeServer(srv astraAgentMCPServer) (astraAgentMCPServer, bool) {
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

// astraAgentReloadMCPExtensions 重新加载 MCP 配置并刷新工具注册表（管理员后台修改后调用）。
// 优先复用 discovery store 中未过期且 config_hash 一致的缓存；探测失败时回退旧缓存并记录错误。
func astraAgentReloadMCPExtensions() {
	astraAgentMCPReloadMu.Lock()
	defer astraAgentMCPReloadMu.Unlock()

	astraAgentExtMu.Lock()
	astraAgentDynamicTools = map[string]astraAgentToolSpec{}
	astraAgentMCPMeta = map[string]astraAgentMCPToolMeta{}
	astraAgentMCPCatalog = map[string]astraAgentMCPCatalogEntry{}
	astraAgentMCPServers = map[string]astraAgentMCPServer{}
	astraAgentMCPLoadErrors = map[string]string{}
	astraAgentExtMu.Unlock()

	if v := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_MCP_DIRECT_LIMIT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 5 && n <= 120 {
			astraAgentMCPDirectLimit = n
		}
	}

	configured := astraAgentMCPConfiguredServers()
	names := make([]string, 0, len(configured))
	for name, srv := range configured {
		if srv.Enabled {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	now := time.Now()
	loadedDirect, catalogCount, serverCount := 0, 0, 0
	for _, name := range names {
		srv := configured[name]
		astraAgentExtMu.Lock()
		astraAgentMCPServers[srv.Name] = srv
		astraAgentExtMu.Unlock()

		cached, hasCache, cacheFresh := astraAgentMCPDiscoveryCache(srv, now)
		var tools []astraAgentMCPRemoteTool
		if cacheFresh {
			tools = cached
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			started := time.Now()
			discovered, proto, err := astraAgentMCPListToolsWithProtocol(ctx, srv)
			latencyMs := time.Since(started).Milliseconds()
			cancel()
			if err == nil {
				tools = discovered
				astraAgentMCPRecordDiscoverySuccess(srv, tools, proto, latencyMs)
			} else {
				astraAgentMCPRecordDiscoveryFailure(srv, err.Error(), latencyMs)
				if hasCache {
					tools = cached
					astraAgentExtMu.Lock()
					astraAgentMCPLoadErrors[srv.Name] = astraTruncate(err.Error()+"（已回退旧缓存）", 300)
					astraAgentExtMu.Unlock()
					common.SysError("astra agent mcp list tools failed, using cached tools (" + srv.Name + "): " + err.Error())
				} else {
					astraAgentExtMu.Lock()
					astraAgentMCPLoadErrors[srv.Name] = astraTruncate(err.Error(), 300)
					astraAgentExtMu.Unlock()
					common.SysError("astra agent mcp list tools failed (" + srv.Name + "): " + err.Error())
					continue
				}
			}
		}

		serverCount++
		astraAgentExtMu.Lock()
		for _, t := range tools {
			remote := strings.TrimSpace(t.Name)
			if remote == "" {
				continue
			}
			local := "mcp__" + astraAgentSanitizeToolPart(srv.Name) + "__" + astraAgentSanitizeToolPart(remote)
			if len(local) > 64 {
				local = local[:64]
			}
			if _, exists := astraAgentMCPCatalog[local]; exists {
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
			desc = fmt.Sprintf("[MCP:%s] %s", srv.Name, astraTruncate(desc, 400))
			perm := "exec"
			if ro, ok := t.Annotations["readOnlyHint"].(bool); ok && ro {
				perm = "read"
			}
			astraAgentMCPMeta[local] = astraAgentMCPToolMeta{Server: srv, RemoteName: remote}
			astraAgentMCPCatalog[local] = astraAgentMCPCatalogEntry{
				LocalName: local, RemoteName: remote, ServerName: srv.Name, Description: desc,
			}
			catalogCount++
			if loadedDirect < astraAgentMCPDirectLimit {
				astraAgentDynamicTools[local] = astraAgentToolSpec{
					Name:        local,
					Description: desc,
					Permission:  perm,
					Parameters:  params,
				}
				loadedDirect++
			}
		}
		astraAgentExtMu.Unlock()
	}
	if catalogCount > 0 {
		astraAgentExtMu.Lock()
		for name, spec := range astraAgentMCPMetaToolSpecs() {
			astraAgentDynamicTools[name] = spec
		}
		astraAgentExtMu.Unlock()
		common.SysLog(fmt.Sprintf("astra agent mcp loaded %d servers, %d tools (%d schemas exposed directly)", serverCount, catalogCount, loadedDirect))
	}
}

// astraAgentInitExtensions 在 worker 启动时加载 MCP 工具（环境变量 + 后台数据库配置）。
func astraAgentInitExtensions() {
	astraAgentReloadMCPExtensions()
	astraAgentStartMCPHealthLoop()
}

type astraAgentMCPRemoteTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
}

func astraAgentMCPHTTPRPC(ctx context.Context, srv astraAgentMCPServer, method string, params any, id any) (json.RawMessage, error) {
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
		if token, terr := astraAgentMCPOAuthToken(ctx, srv); terr == nil && token != "" {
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
		return nil, fmt.Errorf("MCP HTTP %d: %s", resp.StatusCode, astraTruncate(strings.TrimSpace(string(raw)), 200))
	}
	if id == nil {
		return nil, nil
	}
	// 兼容 Streamable HTTP 返回 text/event-stream 的情况：从 SSE data 行里找 JSON-RPC 响应。
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		raw = astraAgentMCPExtractSSEJSON(raw)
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

func astraAgentMCPExtractSSEJSON(raw []byte) []byte {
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
const astraAgentMCPStdioIdleTTL = 5 * time.Minute

type astraAgentStdioResp struct {
	result json.RawMessage
	err    error
}

type astraAgentStdioErrBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *astraAgentStdioErrBuf) Write(p []byte) (int, error) {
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

func (b *astraAgentStdioErrBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(b.buf.String())
}

type astraAgentStdioClient struct {
	key       string
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	writeMu   sync.Mutex
	mu        sync.Mutex
	pending   map[int]chan astraAgentStdioResp
	nextID    int
	closed    bool
	closeErr  error
	lastUsed  time.Time
	errBuf    *astraAgentStdioErrBuf
	closeOnce sync.Once
}

var (
	astraAgentMCPStdioPoolMu sync.Mutex
	astraAgentMCPStdioPool   = map[string]*astraAgentStdioClient{}
	astraAgentMCPStdioInitMu sync.Mutex
)

func astraAgentMCPStdioClientKey(srv astraAgentMCPServer) string {
	return srv.Name + "|" + srv.Command + "|" + strings.Join(srv.Args, "\x1f")
}

func (c *astraAgentStdioClient) fail(err error) {
	if err == nil {
		err = fmt.Errorf("MCP stdio 连接已关闭")
	}
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.closeErr = err
		pending := c.pending
		c.pending = map[int]chan astraAgentStdioResp{}
		c.mu.Unlock()
		for _, ch := range pending {
			select {
			case ch <- astraAgentStdioResp{err: err}:
			default:
			}
		}
		if c.stdin != nil {
			_ = c.stdin.Close()
		}
		if c.cmd != nil && c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		astraAgentMCPStdioPoolMu.Lock()
		if astraAgentMCPStdioPool[c.key] == c {
			delete(astraAgentMCPStdioPool, c.key)
		}
		astraAgentMCPStdioPoolMu.Unlock()
	})
}

func (c *astraAgentStdioClient) readLoop(stdout io.Reader) {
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
		resp := astraAgentStdioResp{result: env.Result}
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
			err = fmt.Errorf("MCP stdio 进程结束：%s", astraTruncate(msg, 200))
		} else {
			err = fmt.Errorf("MCP stdio 进程结束")
		}
	}
	c.fail(err)
}

func (c *astraAgentStdioClient) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	ch := make(chan astraAgentStdioResp, 1)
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

func (c *astraAgentStdioClient) notify(method string, params any) error {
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

func astraAgentMCPNewStdioClient(ctx context.Context, srv astraAgentMCPServer) (*astraAgentStdioClient, error) {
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
	errBuf := &astraAgentStdioErrBuf{}
	cmd.Stderr = errBuf
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &astraAgentStdioClient{
		key:      astraAgentMCPStdioClientKey(srv),
		cmd:      cmd,
		stdin:    stdin,
		pending:  map[int]chan astraAgentStdioResp{},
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
			werr = fmt.Errorf("MCP stdio 进程结束：%s", astraTruncate(msg, 200))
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

var astraAgentMCPStdioJanitorOnce sync.Once

func astraAgentMCPPruneStdioPool(now time.Time) {
	astraAgentMCPStdioPoolMu.Lock()
	expiredClients := make([]*astraAgentStdioClient, 0)
	for k, c := range astraAgentMCPStdioPool {
		c.mu.Lock()
		expired := c.closed || now.Sub(c.lastUsed) > astraAgentMCPStdioIdleTTL
		c.mu.Unlock()
		if expired {
			delete(astraAgentMCPStdioPool, k)
			expiredClients = append(expiredClients, c)
		}
	}
	astraAgentMCPStdioPoolMu.Unlock()
	for _, c := range expiredClients {
		c.fail(fmt.Errorf("MCP stdio 连接空闲回收"))
	}
}

func astraAgentMCPAcquireStdio(ctx context.Context, srv astraAgentMCPServer) (*astraAgentStdioClient, error) {
	key := astraAgentMCPStdioClientKey(srv)
	astraAgentMCPStdioJanitorOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for now := range ticker.C {
				astraAgentMCPPruneStdioPool(now)
			}
		}()
	})
	astraAgentMCPPruneStdioPool(time.Now())
	astraAgentMCPStdioPoolMu.Lock()
	if c := astraAgentMCPStdioPool[key]; c != nil {
		c.mu.Lock()
		ok := !c.closed
		c.mu.Unlock()
		if ok {
			astraAgentMCPStdioPoolMu.Unlock()
			return c, nil
		}
		delete(astraAgentMCPStdioPool, key)
	}
	astraAgentMCPStdioPoolMu.Unlock()

	astraAgentMCPStdioInitMu.Lock()
	defer astraAgentMCPStdioInitMu.Unlock()
	astraAgentMCPStdioPoolMu.Lock()
	if c := astraAgentMCPStdioPool[key]; c != nil {
		c.mu.Lock()
		ok := !c.closed
		c.mu.Unlock()
		if ok {
			astraAgentMCPStdioPoolMu.Unlock()
			return c, nil
		}
		delete(astraAgentMCPStdioPool, key)
	}
	astraAgentMCPStdioPoolMu.Unlock()
	c, err := astraAgentMCPNewStdioClient(ctx, srv)
	if err != nil {
		return nil, err
	}
	astraAgentMCPStdioPoolMu.Lock()
	astraAgentMCPStdioPool[key] = c
	astraAgentMCPStdioPoolMu.Unlock()
	return c, nil
}

// astraAgentMCPStdioRoundTrip 复用长连接 stdio MCP 进程；首次连接完成 initialize 握手，后续调用直接复用。
func astraAgentMCPStdioRoundTrip(ctx context.Context, srv astraAgentMCPServer, method string, params any, _ int) (json.RawMessage, error) {
	if method == "initialize" {
		return json.RawMessage(`{}`), nil
	}
	callCtx := ctx
	if _, has := ctx.Deadline(); !has {
		var cancel context.CancelFunc
		callCtx, cancel = context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
	}
	c, err := astraAgentMCPAcquireStdio(callCtx, srv)
	if err != nil {
		return nil, err
	}
	return c.request(callCtx, method, params)
}

func astraAgentMCPRPC(ctx context.Context, srv astraAgentMCPServer, method string, params any, id any) (json.RawMessage, error) {
	if srv.isStdio() {
		if id == nil {
			return nil, nil
		}
		wantID := 2
		if n, ok := id.(int); ok {
			wantID = n
		}
		return astraAgentMCPStdioRoundTrip(ctx, srv, method, params, wantID)
	}
	return astraAgentMCPHTTPRPC(ctx, srv, method, params, id)
}

func astraAgentMCPListToolsWithProtocol(ctx context.Context, srv astraAgentMCPServer) ([]astraAgentMCPRemoteTool, string, error) {
	proto := "2025-03-26"
	if !srv.isStdio() {
		// 标准 Streamable HTTP MCP 握手；部分服务不要求 initialize，失败也继续尝试 tools/list。
		if raw, err := astraAgentMCPHTTPRPC(ctx, srv, "initialize", map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "astra-agent", "version": common.Version},
		}, 1); err == nil && len(raw) > 0 {
			var initRes struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			if json.Unmarshal(raw, &initRes) == nil && strings.TrimSpace(initRes.ProtocolVersion) != "" {
				proto = strings.TrimSpace(initRes.ProtocolVersion)
			}
		}
		_, _ = astraAgentMCPHTTPRPC(ctx, srv, "notifications/initialized", nil, nil)
	}
	var all []astraAgentMCPRemoteTool
	cursor := ""
	for page := 0; page < 5; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := astraAgentMCPRPC(ctx, srv, "tools/list", params, 2)
		if err != nil {
			return nil, proto, err
		}
		var res struct {
			Tools      []astraAgentMCPRemoteTool `json:"tools"`
			NextCursor string                    `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return nil, proto, err
		}
		all = append(all, res.Tools...)
		if res.NextCursor == "" {
			break
		}
		cursor = res.NextCursor
	}
	return all, proto, nil
}

func astraAgentMCPListTools(ctx context.Context, srv astraAgentMCPServer) ([]astraAgentMCPRemoteTool, error) {
	tools, _, err := astraAgentMCPListToolsWithProtocol(ctx, srv)
	return tools, err
}

// ---------- OAuth 客户端凭证 / 授权码 / 刷新令牌 / 元数据发现 ----------
type astraAgentMCPOAuthStored struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ExpiresAt    int64  `json:"expires_at,omitempty"`
	TokenURL     string `json:"token_url,omitempty"`
	Scope        string `json:"scope,omitempty"`
}

type astraAgentMCPOAuthPKCEState struct {
	Server      string `json:"server"`
	Verifier    string `json:"verifier"`
	RedirectURI string `json:"redirect_uri"`
	TokenURL    string `json:"token_url"`
	ExpiresAt   int64  `json:"expires_at"`
}

var astraAgentMCPOAuthStatesMu sync.Mutex

func astraAgentMCPOAuthStateDir() string {
	return filepath.Join(astraAgentMCPOAuthStoreDir(), "pending")
}

func astraAgentMCPOAuthStatePath(state string) string {
	sum := sha256.Sum256([]byte(state))
	return filepath.Join(astraAgentMCPOAuthStateDir(), base64.RawURLEncoding.EncodeToString(sum[:])+".json")
}

func astraAgentMCPOAuthPruneStatesLocked(now time.Time) {
	entries, err := os.ReadDir(astraAgentMCPOAuthStateDir())
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		p := filepath.Join(astraAgentMCPOAuthStateDir(), ent.Name())
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var st astraAgentMCPOAuthPKCEState
		if json.Unmarshal(raw, &st) != nil || now.Unix() > st.ExpiresAt {
			_ = os.Remove(p)
		}
	}
}

func astraAgentMCPOAuthSaveState(state string, st astraAgentMCPOAuthPKCEState) error {
	dir := astraAgentMCPOAuthStateDir()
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
	if err := os.Rename(tmpName, astraAgentMCPOAuthStatePath(state)); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func astraAgentMCPOAuthConsumeState(state string) (astraAgentMCPOAuthPKCEState, bool) {
	path := astraAgentMCPOAuthStatePath(state)
	raw, err := os.ReadFile(path)
	if err != nil {
		return astraAgentMCPOAuthPKCEState{}, false
	}
	_ = os.Remove(path)
	var st astraAgentMCPOAuthPKCEState
	if json.Unmarshal(raw, &st) != nil {
		return astraAgentMCPOAuthPKCEState{}, false
	}
	return st, true
}

func astraAgentMCPOAuthUsesAuthCode(o *astraAgentMCPOAuth) bool {
	if o == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(o.GrantType), "authorization_code") ||
		strings.TrimSpace(o.AuthorizationURL) != "" ||
		strings.TrimSpace(o.RedirectURI) != "" ||
		strings.TrimSpace(o.RefreshToken) != ""
}

func astraAgentMCPOAuthSafeName(name string) string {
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

func astraAgentMCPOAuthStoreDir() string {
	if dir := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_MCP_OAUTH_DIR")); dir != "" {
		return dir
	}
	return "/opt/astra/agent_mcp_oauth"
}

func astraAgentMCPOAuthStorePath(serverName string) string {
	return filepath.Join(astraAgentMCPOAuthStoreDir(), astraAgentMCPOAuthSafeName(serverName)+".json")
}

func astraAgentMCPOAuthLoadStored(serverName string) (astraAgentMCPOAuthStored, bool) {
	raw, err := os.ReadFile(astraAgentMCPOAuthStorePath(serverName))
	if err != nil {
		return astraAgentMCPOAuthStored{}, false
	}
	var st astraAgentMCPOAuthStored
	if json.Unmarshal(raw, &st) != nil {
		return astraAgentMCPOAuthStored{}, false
	}
	return st, true
}

func astraAgentMCPOAuthSaveStored(serverName string, st astraAgentMCPOAuthStored) error {
	dir := astraAgentMCPOAuthStoreDir()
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
	if err := os.Rename(tmpName, astraAgentMCPOAuthStorePath(serverName)); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func astraAgentMCPOAuthResolveEndpoints(ctx context.Context, srv astraAgentMCPServer) (string, string, error) {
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
		meta, err := astraAgentHTTPGetJSON(ctx, disc, srv.Headers)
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
					if m2, e2 := astraAgentHTTPGetJSON(ctx, strings.TrimRight(issuer, "/")+"/.well-known/oauth-authorization-server", srv.Headers); e2 == nil {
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

func astraAgentMCPOAuthFormToken(ctx context.Context, tokenURL string, form url.Values) (astraAgentMCPOAuthStored, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return astraAgentMCPOAuthStored{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return astraAgentMCPOAuthStored{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return astraAgentMCPOAuthStored{}, fmt.Errorf("MCP OAuth token HTTP %d: %s", resp.StatusCode, astraTruncate(string(raw), 160))
	}
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		Scope        string `json:"scope"`
	}
	if err := json.Unmarshal(raw, &tok); err != nil || tok.AccessToken == "" {
		return astraAgentMCPOAuthStored{}, fmt.Errorf("MCP OAuth token 响应无效")
	}
	ttl := time.Duration(tok.ExpiresIn) * time.Second
	if ttl < time.Minute {
		ttl = 5 * time.Minute
	}
	return astraAgentMCPOAuthStored{
		AccessToken:  tok.AccessToken,
		RefreshToken: tok.RefreshToken,
		ExpiresAt:    time.Now().Add(ttl).Unix(),
		Scope:        tok.Scope,
	}, nil
}

func astraAgentMCPOAuthCacheSet(srv astraAgentMCPServer, st astraAgentMCPOAuthStored) {
	cacheKey := srv.Name + "|" + srv.URL
	expiry := time.Unix(st.ExpiresAt, 0)
	if st.ExpiresAt == 0 {
		expiry = time.Now().Add(5 * time.Minute)
	}
	astraAgentMCPTokenMu.Lock()
	astraAgentMCPTokenCache[cacheKey] = struct {
		Token  string
		Expiry time.Time
	}{Token: st.AccessToken, Expiry: expiry}
	astraAgentMCPTokenMu.Unlock()
}

func astraAgentMCPOAuthToken(ctx context.Context, srv astraAgentMCPServer) (string, error) {
	if srv.OAuth == nil {
		return "", nil
	}
	cacheKey := srv.Name + "|" + srv.URL
	astraAgentMCPTokenMu.Lock()
	if ent, ok := astraAgentMCPTokenCache[cacheKey]; ok && ent.Token != "" && time.Now().Add(30*time.Second).Before(ent.Expiry) {
		astraAgentMCPTokenMu.Unlock()
		return ent.Token, nil
	}
	astraAgentMCPTokenMu.Unlock()

	if astraAgentMCPOAuthUsesAuthCode(srv.OAuth) {
		st, ok := astraAgentMCPOAuthLoadStored(srv.Name)
		if ok && st.AccessToken != "" && time.Now().Add(30*time.Second).Before(time.Unix(st.ExpiresAt, 0)) {
			astraAgentMCPOAuthCacheSet(srv, st)
			return st.AccessToken, nil
		}
		if !ok {
			ref := strings.TrimSpace(srv.OAuth.RefreshToken)
			if ref == "" {
				return "", fmt.Errorf("MCP OAuth 尚未授权（服务 %s），请管理员完成 OAuth 授权", srv.Name)
			}
			st = astraAgentMCPOAuthStored{RefreshToken: ref, Scope: srv.OAuth.Scope}
		}
		if st.RefreshToken == "" {
			return "", fmt.Errorf("MCP OAuth 访问令牌已过期且无 refresh_token（服务 %s），请重新授权", srv.Name)
		}
		if st.TokenURL == "" {
			st.TokenURL = strings.TrimSpace(srv.OAuth.TokenURL)
		}
		if st.TokenURL == "" {
			_, resolvedTokenURL, rerr := astraAgentMCPOAuthResolveEndpoints(ctx, srv)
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
		fresh, err := astraAgentMCPOAuthFormToken(ctx, st.TokenURL, form)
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
		_ = astraAgentMCPOAuthSaveStored(srv.Name, fresh)
		astraAgentMCPOAuthCacheSet(srv, fresh)
		return fresh.AccessToken, nil
	}

	_, tokenURL, err := astraAgentMCPOAuthResolveEndpoints(ctx, srv)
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
	st, err := astraAgentMCPOAuthFormToken(ctx, tokenURL, form)
	if err != nil {
		return "", err
	}
	astraAgentMCPOAuthCacheSet(srv, st)
	return st.AccessToken, nil
}

// astraAgentMCPOAuthStart 生成授权码 + PKCE 授权链接，并记录一次性 state。
func astraAgentMCPOAuthStart(ctx context.Context, serverName string) (string, string, error) {
	serverName = strings.TrimSpace(serverName)
	astraAgentExtMu.RLock()
	srv, ok := astraAgentMCPServers[serverName]
	astraAgentExtMu.RUnlock()
	if !ok {
		return "", "", fmt.Errorf("MCP 服务不存在：%s", serverName)
	}
	if srv.OAuth == nil {
		return "", "", fmt.Errorf("MCP 服务未配置 OAuth：%s", serverName)
	}
	authorizeURL, tokenURL, err := astraAgentMCPOAuthResolveEndpoints(ctx, srv)
	if err != nil {
		return "", "", err
	}
	if authorizeURL == "" {
		return "", "", fmt.Errorf("MCP OAuth 未找到 authorization_endpoint（服务 %s）", serverName)
	}
	redirectURI := strings.TrimSpace(srv.OAuth.RedirectURI)
	if redirectURI == "" {
		base := strings.TrimSpace(os.Getenv("ASTRA_PUBLIC_BASE_URL"))
		if base == "" {
			base = "https://astra.badhope.top"
		}
		redirectURI = strings.TrimRight(base, "/") + "/api/astra/agent/mcp/oauth/callback"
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
	astraAgentMCPOAuthStatesMu.Lock()
	astraAgentMCPOAuthPruneStatesLocked(now)
	saveErr := astraAgentMCPOAuthSaveState(state, astraAgentMCPOAuthPKCEState{
		Server:      serverName,
		Verifier:    verifier,
		RedirectURI: redirectURI,
		TokenURL:    tokenURL,
		ExpiresAt:   now.Add(10 * time.Minute).Unix(),
	})
	astraAgentMCPOAuthStatesMu.Unlock()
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

// astraAgentMCPOAuthComplete 用授权码换取访问令牌并持久化到本地受限文件。
func astraAgentMCPOAuthComplete(ctx context.Context, state, code string) error {
	state = strings.TrimSpace(state)
	code = strings.TrimSpace(code)
	if state == "" || code == "" {
		return fmt.Errorf("缺少 OAuth state 或 code")
	}
	astraAgentMCPOAuthStatesMu.Lock()
	pkce, ok := astraAgentMCPOAuthConsumeState(state)
	astraAgentMCPOAuthStatesMu.Unlock()
	if !ok {
		return fmt.Errorf("OAuth state 无效或已使用")
	}
	if time.Now().Unix() > pkce.ExpiresAt {
		return fmt.Errorf("OAuth state 已过期，请重新发起授权")
	}
	astraAgentExtMu.RLock()
	srv, exists := astraAgentMCPServers[pkce.Server]
	astraAgentExtMu.RUnlock()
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
	tok, err := astraAgentMCPOAuthFormToken(ctx, pkce.TokenURL, form)
	if err != nil {
		return err
	}
	tok.TokenURL = pkce.TokenURL
	if tok.Scope == "" {
		tok.Scope = srv.OAuth.Scope
	}
	if err := astraAgentMCPOAuthSaveStored(pkce.Server, tok); err != nil {
		return fmt.Errorf("保存 OAuth 令牌失败：%v", err)
	}
	astraAgentMCPOAuthCacheSet(srv, tok)
	// 授权完成后立即重载工具注册表，让新授权的 MCP 工具马上可用。
	astraAgentReloadMCPExtensions()
	return nil
}

func astraAgentMCPOAuthStatus(serverName string) map[string]any {
	astraAgentExtMu.RLock()
	srv, ok := astraAgentMCPServers[serverName]
	astraAgentExtMu.RUnlock()
	if !ok {
		return map[string]any{"exists": false}
	}
	configured := srv.OAuth != nil
	authCode := configured && astraAgentMCPOAuthUsesAuthCode(srv.OAuth)
	st, hasToken := astraAgentMCPOAuthLoadStored(serverName)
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
	astraAgentExtMu.RLock()
	out["load_error"] = astraAgentMCPLoadErrors[serverName]
	astraAgentExtMu.RUnlock()
	return out
}

func astraAgentHTTPGetJSON(ctx context.Context, rawURL string, headers map[string]string) (map[string]any, error) {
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
func astraAgentMCPCallTool(ctx context.Context, localName, input string) (string, error) {
	args := map[string]any{}
	if strings.TrimSpace(input) != "" {
		if err := json.Unmarshal([]byte(input), &args); err != nil {
			args = map[string]any{"input": input}
		}
	}
	return astraAgentMCPCallToolArgs(ctx, localName, args)
}

func astraAgentMCPCallToolArgs(ctx context.Context, localName string, args map[string]any) (string, error) {
	localName = strings.ToLower(strings.TrimSpace(localName))
	astraAgentExtMu.RLock()
	meta, ok := astraAgentMCPMeta[localName]
	astraAgentExtMu.RUnlock()
	if !ok {
		return "", fmt.Errorf("MCP 工具不存在：%s", localName)
	}
	callCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	raw, err := astraAgentMCPRPC(callCtx, meta.Server, "tools/call", map[string]any{"name": meta.RemoteName, "arguments": args}, 3)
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
		return astraTruncate(string(raw), 4000), nil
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
		text = astraTruncate(string(raw), 4000)
	}
	if res.IsError {
		return "", fmt.Errorf("MCP 工具返回错误：%s", astraTruncate(text, 1000))
	}
	return text, nil
}

func astraAgentMCPSearchTools(input string) (string, error) {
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
	astraAgentExtMu.RLock()
	list := make([]astraAgentMCPCatalogEntry, 0, len(astraAgentMCPCatalog))
	for _, e := range astraAgentMCPCatalog {
		list = append(list, e)
	}
	astraAgentExtMu.RUnlock()
	sort.Slice(list, func(i, j int) bool { return list[i].LocalName < list[j].LocalName })
	out := make([]map[string]any, 0, req.Limit)
	for _, e := range list {
		if req.Server != "" && !strings.Contains(strings.ToLower(e.ServerName), req.Server) {
			continue
		}
		if req.Query != "" && !strings.Contains(strings.ToLower(e.LocalName+" "+e.Description+" "+e.RemoteName), req.Query) {
			continue
		}
		out = append(out, map[string]any{"name": e.LocalName, "server": e.ServerName, "description": astraTruncate(e.Description, 160)})
		if len(out) >= req.Limit {
			break
		}
	}
	b, _ := json.Marshal(out)
	return string(b), nil
}

func astraAgentMCPResource(input string) (string, error) {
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
	astraAgentExtMu.RLock()
	srv, ok := astraAgentMCPServers[req.Server]
	astraAgentExtMu.RUnlock()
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
	raw, err := astraAgentMCPRPC(ctx, srv, method, params, 4)
	if err != nil {
		return "", err
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "  "); err == nil {
		return astraTruncate(pretty.String(), 8000), nil
	}
	return astraTruncate(string(raw), 8000), nil
}

// astraAgentMCPResolveName 支持用全名或远端短名查找已加载的 MCP 工具。
func astraAgentMCPResolveName(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return ""
	}
	astraAgentExtMu.RLock()
	defer astraAgentExtMu.RUnlock()
	if _, ok := astraAgentMCPMeta[n]; ok {
		return n
	}
	for local, e := range astraAgentMCPCatalog {
		if strings.ToLower(e.RemoteName) == n || strings.HasSuffix(local, "__"+astraAgentSanitizeToolPart(n)) {
			return local
		}
	}
	return n
}
