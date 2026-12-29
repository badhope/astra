// astra-egress-proxy 是 Astra Agent 沙箱的唯一出站出口：
// 仅允许白名单域名、仅允许 80/443、仅允许公网 IP，阻止内网/回环/链路本地/云元数据地址。
package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/pkg/egressauth"
)

const (
	defaultListen          = "127.0.0.99:3128"
	defaultTokenSecretFile = "/etc/astra-egress-secret"
	maxRequestBody         = 16 << 20
	proxyTaskAuthUsername  = "astra-task"
)

// 默认开发依赖白名单；包含子域名（例如 github.com 覆盖 api.github.com）。
var defaultAllow = []string{
	"github.com",
	"githubusercontent.com",
	"githubassets.com",
	"pypi.org",
	"pythonhosted.org",
	"npmjs.org",
	"npmjs.com",
	"yarnpkg.com",
	"nodejs.org",
	"golang.org",
	"proxy.golang.org",
	"sum.golang.org",
	"go.dev",
	"pkg.go.dev",
	"rust-lang.org",
	"crates.io",
	"deb.debian.org",
	"security.debian.org",
	"archive.ubuntu.com",
	"security.ubuntu.com",
	"cdn.jsdelivr.net",
	"unpkg.com",
}

var reservedCIDRs []*net.IPNet

func init() {
	for _, s := range []string{
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
		"172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.168.0.0/16",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
		"::/128", "::1/128", "fc00::/7", "fe80::/10", "ff00::/8", "2001:db8::/32", "64:ff9b::/96",
	} {
		_, n, err := net.ParseCIDR(s)
		if err == nil {
			reservedCIDRs = append(reservedCIDRs, n)
		}
	}
}

type proxy struct {
	allow   []string
	secret  []byte
	dialer  *net.Dialer
	client  *http.Client
	timeout time.Duration
}

func newProxy(allow []string) *proxy {
	return newProxyWithSecret(allow, nil)
}

func newProxyWithSecret(allow []string, secret []byte) *proxy {
	d := &net.Dialer{
		Timeout:   20 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   safeDialControl,
	}
	tr := &http.Transport{
		Proxy:                 nil,
		DialContext:           d.DialContext,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          64,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	}
	return &proxy{
		allow:   allow,
		secret:  append([]byte(nil), secret...),
		dialer:  d,
		client:  &http.Client{Transport: tr, CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }},
		timeout: 120 * time.Second,
	}
}

func safeDialControl(network, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || !isPublicIP(ip) {
		return fmt.Errorf("blocked non-public address %s", host)
	}
	return nil
}

func isPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, n := range reservedCIDRs {
		if n.Contains(ip) {
			return false
		}
	}
	return true
}

func normalizeAllow(list []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, raw := range list {
		d := strings.TrimSpace(strings.ToLower(strings.TrimSuffix(raw, ".")))
		d = strings.TrimPrefix(d, ".")
		if d == "" || strings.ContainsAny(d, "/\\:@ ") || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out
}

func allowFromEnv() []string {
	raw := strings.TrimSpace(common.AgentEnv("ASTRA_EGRESS_ALLOW"))
	if raw == "" {
		return normalizeAllow(defaultAllow)
	}
	return normalizeAllow(strings.Split(raw, ","))
}

func loadTokenSecretFromEnv() []byte {
	if raw := strings.TrimSpace(common.AgentEnv("ASTRA_EGRESS_TOKEN_SECRET")); raw != "" {
		return []byte(raw)
	}
	path := strings.TrimSpace(common.AgentEnv("ASTRA_EGRESS_TOKEN_SECRET_FILE"))
	if path == "" {
		path = defaultTokenSecretFile
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return []byte(strings.TrimSpace(string(raw)))
}

func (p *proxy) hostAllowed(host string) bool {
	return hostAllowedIn(p.allow, host)
}

func hostAllowedIn(allow []string, host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "" {
		return false
	}
	if ip := net.ParseIP(h); ip != nil {
		// 直接使用 IP 访问不在域名白名单内（公网 IP 也拒绝，避免绕过域名策略）。
		return false
	}
	for _, d := range allow {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

// taskAllowlist 解析 Proxy-Authorization 中的任务级白名单令牌。
// 未携带代理鉴权时返回全局白名单（保持历史行为）；携带但无效时必须拒绝，
// 不能静默降级，否则过期/伪造令牌会意外获得基础白名单访问。
func (p *proxy) taskAllowlist(w http.ResponseWriter, r *http.Request) ([]string, bool) {
	raw := strings.TrimSpace(r.Header.Get("Proxy-Authorization"))
	if raw == "" {
		return p.allow, true
	}
	fields := strings.Fields(raw)
	if len(fields) != 2 || !strings.EqualFold(fields[0], "basic") {
		p.proxyAuthFailed(w, "malformed header")
		return nil, false
	}
	decoded, err := base64.StdEncoding.DecodeString(fields[1])
	if err != nil {
		p.proxyAuthFailed(w, "bad encoding")
		return nil, false
	}
	user, pass, ok := strings.Cut(string(decoded), ":")
	if !ok || user != proxyTaskAuthUsername {
		p.proxyAuthFailed(w, "bad username")
		return nil, false
	}
	if len(p.secret) < 16 {
		p.proxyAuthFailed(w, "token secret not configured")
		return nil, false
	}
	claims, err := egressauth.Verify(p.secret, pass, time.Now())
	if err != nil {
		p.proxyAuthFailed(w, err.Error())
		return nil, false
	}
	allow := make([]string, 0, len(p.allow)+len(claims.Domains))
	allow = append(allow, p.allow...)
	allow = append(allow, claims.Domains...)
	if len(claims.Domains) > 0 {
		log.Printf("AUTH OK task=%d extras=%d", claims.TaskID, len(claims.Domains))
	}
	return allow, true
}

func (p *proxy) proxyAuthFailed(w http.ResponseWriter, reason string) {
	log.Printf("DENY AUTH: %s", reason)
	w.Header().Set("Proxy-Authenticate", `Basic realm="astra-egress"`)
	http.Error(w, "proxy authentication required", http.StatusProxyAuthRequired)
}

func (p *proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if reset, _ := p.timeoutContext(r); reset != nil {
		defer reset()
	}
	if !r.URL.IsAbs() && r.Method == http.MethodGet && r.URL.Path == "/__health" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "service": "astra-egress-proxy", "allow_count": len(p.allow), "task_allowlist_ready": len(p.secret) >= 16})
		return
	}
	allow, ok := p.taskAllowlist(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodConnect {
		p.handleConnect(w, r, allow)
		return
	}
	p.handleHTTP(w, r, allow)
}

func (p *proxy) timeoutContext(r *http.Request) (context.CancelFunc, context.Context) {
	ctx, cancel := context.WithTimeout(r.Context(), p.timeout)
	*r = *r.WithContext(ctx)
	return cancel, ctx
}

func splitHostPortDefault(raw, defPort string) (host, port string, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", errors.New("empty host")
	}
	if strings.Contains(raw, ":") {
		host, port, err = net.SplitHostPort(raw)
		if err != nil {
			return "", "", err
		}
	} else {
		host, port = raw, defPort
	}
	host = strings.Trim(host, "[]")
	if host == "" || port == "" {
		return "", "", errors.New("missing host or port")
	}
	if port != "80" && port != "443" {
		return "", "", fmt.Errorf("port %s is not allowed", port)
	}
	return host, port, nil
}

func (p *proxy) handleConnect(w http.ResponseWriter, r *http.Request, allow []string) {
	host, port, err := splitHostPortDefault(r.Host, "443")
	if err != nil {
		http.Error(w, "bad connect target: "+err.Error(), http.StatusBadRequest)
		return
	}
	if !hostAllowedIn(allow, host) {
		log.Printf("DENY CONNECT %s:%s", host, port)
		http.Error(w, "host not in egress allowlist", http.StatusForbidden)
		return
	}
	upstream, err := p.dialer.DialContext(r.Context(), "tcp", net.JoinHostPort(host, port))
	if err != nil {
		log.Printf("DIAL FAIL %s:%s: %v", host, port, err)
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		_ = upstream.Close()
		http.Error(w, "hijack unsupported", http.StatusInternalServerError)
		return
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		_ = upstream.Close()
		return
	}
	_, _ = conn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
	if rw.Reader.Buffered() > 0 {
		// 极少数客户端在 200 前已发送 TLS 数据，先转发缓冲数据。
		_, _ = io.CopyN(upstream, rw.Reader, int64(rw.Reader.Buffered()))
	}
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(upstream, conn)
		if tc, ok := upstream.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(conn, upstream)
		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
		done <- struct{}{}
	}()
	<-done
	_ = upstream.Close()
	_ = conn.Close()
	<-done
}

var hopHeaders = map[string]bool{
	"Connection": true, "Proxy-Connection": true, "Keep-Alive": true, "Proxy-Authenticate": true,
	"Proxy-Authorization": true, "Te": true, "Trailer": true, "Transfer-Encoding": true, "Upgrade": true,
}

func (p *proxy) handleHTTP(w http.ResponseWriter, r *http.Request, allow []string) {
	if !r.URL.IsAbs() {
		http.Error(w, "absolute proxy request required", http.StatusBadRequest)
		return
	}
	if !strings.EqualFold(r.URL.Scheme, "http") {
		http.Error(w, "only plain http or CONNECT is supported", http.StatusBadRequest)
		return
	}
	host := r.URL.Hostname()
	if host == "" {
		http.Error(w, "missing host", http.StatusBadRequest)
		return
	}
	port := r.URL.Port()
	if port == "" {
		port = "80"
	}
	if port != "80" {
		http.Error(w, "port not allowed", http.StatusForbidden)
		return
	}
	if !hostAllowedIn(allow, host) {
		log.Printf("DENY HTTP %s", host)
		http.Error(w, "host not in egress allowlist", http.StatusForbidden)
		return
	}
	out := r.Clone(r.Context())
	out.RequestURI = ""
	out.Header = r.Header.Clone()
	for k := range out.Header {
		if hopHeaders[http.CanonicalHeaderKey(k)] {
			out.Header.Del(k)
		}
	}
	// 不向目标站点泄露代理鉴权字段；目标 URL 必须由白名单主机 + 原始路径组成。
	out.URL = &url.URL{Scheme: "http", Host: r.URL.Host, Path: r.URL.Path, RawPath: r.URL.RawPath, RawQuery: r.URL.RawQuery}
	if r.Body != nil {
		out.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
		defer r.Body.Close()
	}
	resp, err := p.client.Do(out)
	if err != nil {
		log.Printf("HTTP UPSTREAM FAIL %s: %v", host, err)
		http.Error(w, "upstream request failed", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for k, vals := range resp.Header {
		if hopHeaders[http.CanonicalHeaderKey(k)] {
			continue
		}
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 64<<20))
}

// 兼容某些客户端发 CONNECT 目标带 IPv6 方括号或缺少端口的情况，也支持标准库 bufio 预读。
var _ = bufio.NewReader

func main() {
	listen := strings.TrimSpace(common.AgentEnv("ASTRA_EGRESS_LISTEN"))
	if listen == "" {
		listen = defaultListen
	}
	allow := allowFromEnv()
	if len(allow) == 0 {
		log.Fatal("egress allowlist is empty; refusing to start")
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		log.Fatalf("listen %s: %v", listen, err)
	}
	secret := loadTokenSecretFromEnv()
	if len(secret) > 0 {
		if _, err := egressauth.NewSecret(secret); err != nil {
			log.Printf("WARN egress task token secret ignored: %v", err)
			secret = nil
		}
	}
	if len(secret) == 0 {
		log.Printf("WARN egress task token secret not configured; task-level allowlists are disabled")
	}
	p := newProxyWithSecret(allow, secret)
	srv := &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second}
	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
		<-sig
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()
	log.Printf("astra-egress-proxy listening on %s with %d allowlist domains (task tokens: %v)", listen, len(allow), len(secret) >= 16)
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
