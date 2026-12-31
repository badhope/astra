package controller

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
)

var astraAgentHTTPBaseOverride string

func astraAgentHTTPBase() string {
	if astraAgentHTTPBaseOverride != "" {
		return strings.TrimRight(astraAgentHTTPBaseOverride, "/")
	}
	if b, err := os.ReadFile("/opt/astra/deploy/active_port"); err == nil {
		if p := strings.TrimSpace(string(b)); p != "" {
			return "http://127.0.0.1:" + p
		}
	}
	return "http://127.0.0.1:3012"
}

type astraAgentToolCall struct {
	Thought string `json:"thought"`
	Action  string `json:"action"`
	Input   any    `json:"input"`
	Name    string `json:"name"`
	Content string `json:"content"`
}

func astraAgentInputString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if v == nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// astraAgentLooksLikeMalformedToolJSON 判断模型输出是否看起来是本该解析成工具调用的 JSON，
// 但结构损坏（例如旧协议里 input 嵌套错误、多余括号）。用于避免把原始 JSON 当成 final answer。
func astraAgentLooksLikeMalformedToolJSON(content string) bool {
	s := strings.TrimSpace(content)
	if s == "" {
		return false
	}
	t := strings.TrimLeft(s, "`\n\r\t ")
	if !strings.HasPrefix(t, "{") && !strings.HasPrefix(t, "[") {
		return false
	}
	return strings.Contains(s, `"action"`) && (strings.Contains(s, `"input"`) || strings.Contains(s, `"thought"`))
}

func astraExtractJSON(content string) (*astraAgentToolCall, bool) {
	s := strings.TrimSpace(content)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	s = strings.TrimSpace(s)
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start < 0 || end <= start {
		return nil, false
	}
	cand := s[start : end+1]
	var tc astraAgentToolCall
	if err := json.Unmarshal([]byte(cand), &tc); err != nil {
		return nil, false
	}
	if strings.TrimSpace(tc.Action) == "" {
		return nil, false
	}
	return &tc, true
}

// astraExtractJSONBatch 解析旧协议模型一次返回的多个 JSON 工具调用（数组、连续对象或代码块包裹）。
// 上游不支持原生 tools 时，模型偶尔会并行输出多条动作；不能把整段 JSON 当成最终答复。
func astraExtractJSONBatch(content string) ([]astraAgentToolCall, bool) {
	s := strings.TrimSpace(content)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, false
	}
	if strings.HasPrefix(s, "[") {
		var arr []astraAgentToolCall
		if err := json.Unmarshal([]byte(s), &arr); err == nil && len(arr) > 0 {
			for _, tc := range arr {
				if strings.TrimSpace(tc.Action) == "" {
					return nil, false
				}
			}
			return arr, true
		}
	}
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start < 0 || end <= start {
		return nil, false
	}
	dec := json.NewDecoder(strings.NewReader(s[start : end+1]))
	out := make([]astraAgentToolCall, 0, 2)
	for {
		var tc astraAgentToolCall
		err := dec.Decode(&tc)
		if err == io.EOF {
			break
		}
		if err != nil || strings.TrimSpace(tc.Action) == "" {
			return nil, false
		}
		out = append(out, tc)
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

func astraTruncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…（已截断）"
}

func astraAgentWebSearch(ctx context.Context, q string) (string, error) {
	u := astraAgentHTTPBase() + "/api/astra/search?count=5&q=" + url.QueryEscape(q)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var j struct {
		Success bool `json:"success"`
		Data    struct {
			Results []struct {
				Title   string `json:"title"`
				Url     string `json:"url"`
				Snippet string `json:"snippet"`
			} `json:"results"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &j); err != nil || !j.Success {
		return "搜索暂时没有结果", nil
	}
	if len(j.Data.Results) == 0 {
		return "没有搜到相关结果", nil
	}
	var sb strings.Builder
	for i, r := range j.Data.Results {
		sb.WriteString(fmt.Sprintf("[%d] %s\n%s\n%s\n\n", i+1, r.Title, r.Url, astraTruncate(r.Snippet, 220)))
	}
	return sb.String(), nil
}

// astraPublicIP 委托 common.IsPublicIP，避免与公共 SSRF 防护维护两份网段表。
func astraPublicIP(ip net.IP) bool {
	return common.IsPublicIP(ip)
}

func astraLookupPublicIPs(ctx context.Context, host string) ([]net.IP, error) {
	return common.LookupPublicIPs(ctx, host)
}

func astraValidateFetchURL(ctx context.Context, u *url.URL) error {
	return common.ValidateStrictFetchURL(ctx, u)
}

func astraAgentSafeHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:                 nil,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		IdleConnTimeout:       5 * time.Second,
		DisableKeepAlives:     true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if port != "80" && port != "443" {
				return nil, fmt.Errorf("只允许访问 80/443 标准端口")
			}
			ips, err := astraLookupPublicIPs(ctx, host)
			if err != nil {
				return nil, err
			}
			var lastErr error
			for _, ip := range ips {
				conn, e := dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
				if e == nil {
					return conn, nil
				}
				lastErr = e
			}
			if lastErr == nil {
				lastErr = fmt.Errorf("连接失败")
			}
			return nil, lastErr
		},
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return fmt.Errorf("重定向次数过多")
			}
			return astraValidateFetchURL(req.Context(), req.URL)
		},
	}
	return client
}

func astraAgentFetchURL(ctx context.Context, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("网址无效，只支持 http/https")
	}
	if err := astraValidateFetchURL(ctx, u); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0 Safari/537.36")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json,text/plain;q=0.9,*/*;q=0.5")
	resp, err := astraAgentSafeHTTPClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("网页返回 HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > 2<<20 {
		return "", fmt.Errorf("网页内容过大")
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if ct != "" && !strings.Contains(ct, "text/html") && !strings.Contains(ct, "text/plain") && !strings.Contains(ct, "application/json") && !strings.Contains(ct, "text/xml") && !strings.Contains(ct, "application/xml") && !strings.Contains(ct, "text/markdown") && !strings.Contains(ct, "text/csv") && !strings.Contains(ct, "application/xhtml") {
		return "", fmt.Errorf("不支持抓取该内容类型：%s", ct)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 800<<10))
	if err != nil {
		return "", err
	}
	if strings.Contains(ct, "application/json") || strings.Contains(ct, "text/plain") || strings.Contains(ct, "text/csv") {
		return astraTruncate(string(body), 7000), nil
	}
	txt := astraHTMLToText(string(body))
	if strings.TrimSpace(txt) == "" {
		return "页面没有可读文本（可能需要登录或由 JS 渲染）", nil
	}
	return astraTruncate(txt, 7000), nil
}

func astraSanitizeFileName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base(name)
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == 0 || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' {
			return '_'
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		name = "file.txt"
	}
	if utf8.RuneCountInString(name) > 80 {
		name = string([]rune(name)[:80])
	}
	return name
}

func astraAgentSaveArtifact(taskId int, name string, content []byte) (astraAgentArtifact, error) {
	if len(content) > astraAgentMaxArtifactBytes {
		return astraAgentArtifact{}, fmt.Errorf("单个产物文件不能超过 30MB")
	}
	dir := filepath.Join(astraAgentArtifactRoot, strconv.Itoa(taskId))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return astraAgentArtifact{}, err
	}
	name = astraSanitizeFileName(name)
	full := filepath.Join(dir, name)
	// 覆盖同名产物前，把旧内容归档到 .history，供前端查看历史 / Diff / 恢复。
	astraAgentArchiveArtifactVersion(taskId, name)
	f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|openNoFollow, 0o600)
	if err != nil {
		return astraAgentArtifact{}, err
	}
	if _, err := f.Write(content); err != nil {
		f.Close()
		return astraAgentArtifact{}, err
	}
	if err := f.Close(); err != nil {
		return astraAgentArtifact{}, err
	}
	return astraAgentArtifact{Name: name, Size: int64(len(content))}, nil
}

// astraAgentSandboxUser 沙箱运行用户名。
const astraAgentSandboxUser = "astraagent"

// astraAgentSandboxUserName 返回沙箱运行用户名。
func astraAgentSandboxUserName() string {
	return astraAgentSandboxUser
}

var (
	astraSandboxIDsOnce sync.Once
	astraSandboxUID     = -1
	astraSandboxGID     = -1
)

func astraAgentSandboxIDs() (int, int, error) {
	if astraAgentSkipUnixOwnership() {
		return 0, 0, nil
	}
	astraSandboxIDsOnce.Do(func() {
		if u, err := user.Lookup(astraAgentSandboxUser); err == nil {
			if uid, e := strconv.Atoi(u.Uid); e == nil {
				astraSandboxUID = uid
			}
			if gid, e := strconv.Atoi(u.Gid); e == nil {
				astraSandboxGID = gid
			}
		}
	})
	if astraSandboxUID <= 0 || astraSandboxGID <= 0 {
		return 0, 0, fmt.Errorf("代码沙箱运行用户 %s 未配置", astraAgentSandboxUser)
	}
	return astraSandboxUID, astraSandboxGID, nil
}

var astraAgentWorkspaceNameRe = regexp.MustCompile(`^task-[0-9]+-[0-9a-f]{16}$`)

// astraAgentWorkspacePath 校验工作区名称只允许 sandbox 根目录下的 task-<id>-<16位随机hex>。
func astraAgentWorkspacePath(taskId int, name string) (string, bool) {
	if name == "" || filepath.Base(name) != name || !astraAgentWorkspaceNameRe.MatchString(name) {
		return "", false
	}
	if !strings.HasPrefix(name, fmt.Sprintf("task-%d-", taskId)) {
		return "", false
	}
	return filepath.Join(astraAgentSandboxRoot, name), true
}

// astraAgentEnsureWorkspace 为任务准备持久化工作区：同任务跨步骤复用，随机后缀避免被其他任务猜测路径。
func astraAgentEnsureWorkspace(task *model.AstraAgentTask) (string, error) {
	uid, gid, err := astraAgentSandboxIDs()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(astraAgentSandboxRoot, 0o711); err != nil {
		return "", err
	}
	// 项目任务复用持久化项目工作区，不创建/删除 task- 临时目录。
	if task.ProjectId > 0 {
		p, _ := model.GetAstraAgentProjectById(task.ProjectId)
		if p == nil {
			return "", fmt.Errorf("关联的项目不存在")
		}
		dir := ""
		if strings.TrimSpace(task.Worktree) != "" {
			wtDir, ok := astraAgentTaskWorktreePath(task, p)
			if !ok {
				return "", fmt.Errorf("项目分支工作树路径无效")
			}
			dir = wtDir
		} else {
			projDir, ok := astraAgentProjectWorkspacePath(p.Id, p.Workspace)
			if !ok {
				return "", fmt.Errorf("项目工作区路径无效")
			}
			dir = projDir
		}
		fi, e := os.Lstat(dir)
		if e != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			if strings.TrimSpace(task.Worktree) != "" {
				return "", fmt.Errorf("项目分支工作树不存在或已被清理")
			}
			return "", fmt.Errorf("项目工作区不存在或已被删除")
		}
		_ = astraAgentChown(dir, uid, gid)
		_ = os.Chmod(dir, 0o700)
		task.Workspace = p.Workspace
		return dir, nil
	}
	if dir, ok := astraAgentWorkspacePath(task.Id, task.Workspace); ok {
		if fi, e := os.Lstat(dir); e == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
			_ = astraAgentChown(dir, uid, gid)
			_ = os.Chmod(dir, 0o700)
			return dir, nil
		}
	}
	for i := 0; i < 3; i++ {
		raw := make([]byte, 8)
		if _, err := rand.Read(raw); err != nil {
			return "", err
		}
		name := fmt.Sprintf("task-%d-%s", task.Id, hex.EncodeToString(raw))
		dir := filepath.Join(astraAgentSandboxRoot, name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			if os.IsExist(err) {
				continue
			}
			return "", err
		}
		if err := astraAgentChown(dir, uid, gid); err != nil {
			_ = os.RemoveAll(dir)
			return "", err
		}
		_ = os.Chmod(dir, 0o700)
		ok, err := model.UpdateAstraAgentTaskOwned(task.Id, task.WorkerId, map[string]any{"workspace": name})
		if err != nil || !ok {
			_ = os.RemoveAll(dir)
			if err != nil {
				return "", err
			}
			return "", fmt.Errorf("任务已停止或已被其他 worker 接管")
		}
		task.Workspace = name
		return dir, nil
	}
	return "", fmt.Errorf("创建任务工作区失败，请重试")
}

// astraAgentRemoveWorkspace 删除已结束任务的工作区；校验路径格式，避免误删 sandbox 外目录。
func astraAgentRemoveWorkspace(taskId int, name string) {
	dir, ok := astraAgentWorkspacePath(taskId, name)
	if !ok {
		return
	}
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return
	}
	_ = os.RemoveAll(dir)
}

// astraAgentWriteWorkspaceFile 以 root 身份向沙箱工作区写文件时拒绝跟随符号链接；
// 文件名会经过 sanitize，确保只能落在 workDir 一级目录下。
func astraAgentWriteWorkspaceFile(workDir, name string, content []byte) error {
	uid, gid, err := astraAgentSandboxIDs()
	if err != nil {
		return err
	}
	name = astraSanitizeFileName(name)
	full := filepath.Join(workDir, name)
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
	if err := astraAgentChown(full, uid, gid); err != nil {
		return err
	}
	return os.Chmod(full, 0o600)
}

// astraAgentWriteMainPy 覆盖写入本轮 main.py；如果上一轮 Python 把 main.py 替换成软链接，
// 先删掉链接本身，再用 O_NOFOLLOW 打开，避免宿主 root 把代码写到工作区外。
func astraAgentWriteMainPy(workDir string, code []byte) error {
	uid, gid, err := astraAgentSandboxIDs()
	if err != nil {
		return err
	}
	mainPath := filepath.Join(workDir, "main.py")
	// 这是宿主每轮自己生成的脚本，先删掉上一轮可能被替换的软链接/硬链接/异常文件再重建。
	if err := os.Remove(mainPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	f, err := os.OpenFile(mainPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL|openNoFollow, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(code); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := astraAgentChown(mainPath, uid, gid); err != nil {
		return err
	}
	return os.Chmod(mainPath, 0o600)
}

// astraAgentMergeArtifacts 按文件名去重，工作区跨步骤复用时更新已有产物的步骤和大小。
func astraAgentMergeArtifacts(list []astraAgentArtifact, more []astraAgentArtifact) []astraAgentArtifact {
	if len(more) == 0 {
		return list
	}
	idx := make(map[string]int, len(list))
	for i, a := range list {
		idx[a.Name] = i
	}
	for _, a := range more {
		if i, ok := idx[a.Name]; ok {
			list[i] = a
		} else {
			idx[a.Name] = len(list)
			list = append(list, a)
		}
	}
	return list
}

// astraAgentReadArtifactFile 只读取任务目录里的普通文件：
// 用 Lstat 拒绝符号链接/FIFO/设备文件，再用 O_NOFOLLOW + fstat 二次确认，避免沙箱里的
// 用户代码通过软链接让宿主 root 进程代读 /etc/shadow 等敏感文件，或通过 FIFO 把 worker 卡死。
func astraAgentReadArtifactFile(workDir, name string) ([]byte, error) {
	full := filepath.Join(workDir, name)
	li, err := os.Lstat(full)
	if err != nil {
		return nil, err
	}
	if !li.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file")
	}
	if li.Size() > astraAgentMaxArtifactBytes {
		return nil, fmt.Errorf("file too large")
	}
	f, err := os.OpenFile(full, os.O_RDONLY|openNoFollow, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file")
	}
	if fi.Size() > astraAgentMaxArtifactBytes {
		return nil, fmt.Errorf("file too large")
	}
	data, err := io.ReadAll(io.LimitReader(f, astraAgentMaxArtifactBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > astraAgentMaxArtifactBytes {
		return nil, fmt.Errorf("file too large")
	}
	return data, nil
}

type astraAgentWorkspaceFile struct {
	Name string
	Data []byte
}

// astraAgentReadWorkspaceFiles 递归读取工作区产物（借鉴 Codex 工作区产物回收）：
// - 只进入真实目录，不跟随任何符号链接；
// - 跳过隐藏文件/目录和顶层 main.py、.mpl；
// - 限制深度 4、数量 20、单文件 30MB、总计 100MB；
// - 子目录产物扁平化为 dir__file 文件名，重名自动追加 -2/-3。
func astraAgentReadWorkspaceFiles(work string) ([]astraAgentWorkspaceFile, bool) {
	li, err := os.Lstat(work)
	if err != nil || !li.IsDir() || li.Mode()&os.ModeSymlink != 0 {
		return nil, true
	}
	files := make([]astraAgentWorkspaceFile, 0, 8)
	skipped := false
	fileCount := 0
	var totalSize int64
	usedNames := map[string]int{}
	var walk func(dir, prefix string, depth int)
	walk = func(dir, prefix string, depth int) {
		if depth > 4 {
			skipped = true
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			skipped = true
			return
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") || (prefix == "" && name == "main.py") {
				continue
			}
			full := filepath.Join(dir, name)
			info, err := e.Info()
			if err != nil {
				skipped = true
				continue
			}
			mode := info.Mode()
			if mode&os.ModeSymlink != 0 {
				skipped = true
				continue
			}
			if info.IsDir() {
				walk(full, prefix+name+"/", depth+1)
				continue
			}
			if !mode.IsRegular() {
				skipped = true
				continue
			}
			if fileCount >= astraAgentMaxArtifactCount {
				skipped = true
				return
			}
			size := info.Size()
			if size > astraAgentMaxArtifactBytes {
				skipped = true
				continue
			}
			if totalSize+size > astraAgentMaxArtifactTotal {
				skipped = true
				continue
			}
			f, err := os.OpenFile(full, os.O_RDONLY|openNoFollow, 0)
			if err != nil {
				skipped = true
				continue
			}
			data, readErr := io.ReadAll(io.LimitReader(f, astraAgentMaxArtifactBytes+1))
			_ = f.Close()
			if readErr != nil || int64(len(data)) > astraAgentMaxArtifactBytes {
				skipped = true
				continue
			}
			flat := name
			if prefix != "" {
				flat = strings.ReplaceAll(prefix+name, "/", "__")
			}
			flat = astraSanitizeFileName(flat)
			if n := usedNames[flat]; n > 0 {
				usedNames[flat] = n + 1
				ext := filepath.Ext(flat)
				base := strings.TrimSuffix(flat, ext)
				flat = fmt.Sprintf("%s-%d%s", base, n+1, ext)
			} else {
				usedNames[flat] = 1
			}
			files = append(files, astraAgentWorkspaceFile{Name: flat, Data: data})
			fileCount++
			totalSize += int64(len(data))
		}
	}
	walk(work, "", 1)
	return files, skipped
}

// astraAgentRunPython 在独立 systemd 临时服务里运行用户代码：低权限用户、禁网、只读系统、仅任务目录可写。
func astraAgentRunPython(ctx context.Context, taskId int, work string, step int, code string) (string, []astraAgentArtifact, error) {
	if strings.TrimSpace(code) == "" {
		return "", nil, fmt.Errorf("代码为空")
	}
	if !strings.HasPrefix(filepath.Clean(work), astraAgentSandboxRoot+string(os.PathSeparator)) {
		return "", nil, fmt.Errorf("任务工作区路径非法")
	}
	li, err := os.Lstat(work)
	if err != nil || !li.IsDir() || li.Mode()&os.ModeSymlink != 0 {
		return "", nil, fmt.Errorf("任务工作区不存在")
	}
	uid, gid, err := astraAgentSandboxIDs()
	if err != nil {
		return "", nil, err
	}
	if err := astraAgentChown(work, uid, gid); err != nil {
		return "", nil, err
	}
	_ = os.Chmod(work, 0o700)
	mplDir := filepath.Join(work, ".mpl")
	if mli, e := os.Lstat(mplDir); e == nil && !mli.IsDir() {
		_ = os.RemoveAll(mplDir)
	}
	if err := os.MkdirAll(mplDir, 0o700); err != nil {
		return "", nil, err
	}
	_ = astraAgentChown(mplDir, uid, gid)
	if err := astraAgentWriteMainPy(work, []byte(code)); err != nil {
		return "", nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, time.Duration(astraAgentStepTimeoutSeconds+5)*time.Second)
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
		fmt.Sprintf("--property=RuntimeMaxSec=%ds", astraAgentStepTimeoutSeconds),
		"--setenv=PATH=/usr/local/bin:/usr/bin:/bin",
		"--setenv=LC_ALL=C.UTF-8",
		"--setenv=PYTHONIOENCODING=utf-8",
		"--setenv=HOME=" + work,
		"--setenv=TMPDIR=" + work,
		"--setenv=MPLCONFIGDIR=" + mplDir,
		"--setenv=OPENBLAS_NUM_THREADS=1",
		"--setenv=OMP_NUM_THREADS=1",
		"--setenv=MKL_NUM_THREADS=1",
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
	exe, cmdArgs, cleanupID, werr := astraAgentSandboxExecCommand(work, astraAgentStepTimeoutSeconds, cleanupID, props, []string{"/usr/bin/python3", "-I", "main.py"})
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
	out := buf.String()
	if cctx.Err() == context.DeadlineExceeded {
		out += fmt.Sprintf("\n[执行超时：%d 秒，进程已终止]", astraAgentStepTimeoutSeconds)
	} else if runErr != nil && strings.TrimSpace(out) == "" {
		out += "\n[退出状态：" + runErr.Error() + "]"
	}
	out = astraTruncate(strings.TrimSpace(out), 6000)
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
	return out, arts, nil
}
