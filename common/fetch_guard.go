package common

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
)

var forbiddenFetchHostnames = map[string]struct{}{
	"":                         {},
	"localhost":                {},
	"metadata":                 {},
	"metadata.google.internal": {},
	"instance-data":            {},
	"ip6-localhost":            {},
}

var forbiddenFetchHostSuffixes = []string{
	".localhost", ".local", ".internal", ".home.arpa",
}

// IsPublicIP 仅允许真正可路由的公网单播地址，拒绝回环、内网、链路本地、CGNAT、
// 文档/基准测试保留段、组播、广播以及 IPv6 NAT64/6to4/Teredo 等可用于绕过 SSRF 校验的地址。
func IsPublicIP(ip net.IP) bool {
	return ip != nil && !isPrivateIP(ip)
}

// IsForbiddenFetchHostname 拦截保留主机名与带 zone 标识的主机名。
func IsForbiddenFetchHostname(host string) bool {
	host = strings.TrimSpace(strings.ToLower(host))
	host = strings.TrimSuffix(host, ".")
	if _, ok := forbiddenFetchHostnames[host]; ok {
		return true
	}
	if strings.Contains(host, "%") {
		return true
	}
	for _, suffix := range forbiddenFetchHostSuffixes {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

// LookupPublicIPs 解析主机名并拒绝任何解析到非公网地址的结果。
func LookupPublicIPs(ctx context.Context, host string) ([]net.IP, error) {
	host = strings.TrimSpace(strings.ToLower(host))
	host = strings.TrimSuffix(host, ".")
	if IsForbiddenFetchHostname(host) {
		return nil, fmt.Errorf("不允许访问内网或本机地址")
	}
	if ip := net.ParseIP(host); ip != nil {
		if !IsPublicIP(ip) {
			return nil, fmt.Errorf("不允许访问内网或本机地址")
		}
		return []net.IP{ip}, nil
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(addrs) == 0 {
		return nil, fmt.Errorf("域名解析失败")
	}
	ips := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		if !IsPublicIP(a.IP) {
			return nil, fmt.Errorf("不允许访问内网或本机地址")
		}
		ips = append(ips, a.IP)
	}
	return ips, nil
}

// ValidateStrictFetchURL 校验用户可控抓取 URL：只允许 http/https、禁止 URL
// 账号信息、仅允许 80/443 端口，并要求解析结果全部为公网地址。
func ValidateStrictFetchURL(ctx context.Context, u *url.URL) error {
	if u == nil || (strings.ToLower(u.Scheme) != "http" && strings.ToLower(u.Scheme) != "https") || u.Hostname() == "" || u.Opaque != "" {
		return fmt.Errorf("网址无效，只支持 http/https")
	}
	if u.User != nil {
		return fmt.Errorf("网址不能包含账号信息")
	}
	port := u.Port()
	if port == "" {
		if strings.EqualFold(u.Scheme, "https") {
			port = "443"
		} else {
			port = "80"
		}
	}
	if port != "80" && port != "443" {
		return fmt.Errorf("只允许访问 80/443 标准端口")
	}
	_, err := LookupPublicIPs(ctx, u.Hostname())
	return err
}
