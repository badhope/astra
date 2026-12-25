// Package egressauth 定义沙箱出站代理与 API 之间共享的任务级白名单令牌格式。
// 令牌使用 HMAC-SHA256 签名，代理无需访问数据库即可校验任务附加域名。
package egressauth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

const (
	TokenVersion      = "v1"
	MaxExtraDomains   = 20
	MaxTokenBytes     = 8 << 10
	MaxDomainLen      = 253
	DefaultTokenTTL   = 24 * time.Hour
	minSecretLenBytes = 16
)

var b64 = base64.RawURLEncoding

// Claims 是任务级出站白名单令牌的载荷。
type Claims struct {
	TaskID    int      `json:"tid"`
	Domains   []string `json:"domains,omitempty"`
	ExpiresAt int64    `json:"exp"`
	IssuedAt  int64    `json:"iat,omitempty"`
}

// Secret 是用于签发和校验令牌的共享密钥。
type Secret struct {
	Value []byte
}

// NewSecret 校验并封装代理共享密钥；生产密钥至少 16 字节随机值。
func NewSecret(value []byte) (*Secret, error) {
	b := append([]byte(nil), value...)
	if len(strings.TrimSpace(string(b))) < minSecretLenBytes {
		return nil, errors.New("egress token secret is too short")
	}
	return &Secret{Value: b}, nil
}

// Sign 生成 `v1.<payload>.<signature>` 格式的令牌。
func Sign(secret []byte, claims Claims) (string, error) {
	if len(secret) < minSecretLenBytes {
		return "", errors.New("egress token secret is too short")
	}
	domains, err := NormalizeDomains(claims.Domains)
	if err != nil {
		return "", err
	}
	if claims.TaskID < 0 {
		return "", errors.New("task id must not be negative")
	}
	if claims.ExpiresAt <= time.Now().Unix() {
		return "", errors.New("token expiry must be in the future")
	}
	claims.Domains = domains
	raw, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	payload := b64.EncodeToString(raw)
	unsigned := TokenVersion + "." + payload
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(unsigned))
	token := unsigned + "." + b64.EncodeToString(mac.Sum(nil))
	if len(token) > MaxTokenBytes {
		return "", errors.New("token too large")
	}
	return token, nil
}

// Verify 校验令牌签名、版本与过期时间，返回已验证的声明。
func Verify(secret []byte, token string, now time.Time) (*Claims, error) {
	if len(secret) < minSecretLenBytes {
		return nil, errors.New("egress token secret is not configured")
	}
	if len(token) == 0 || len(token) > MaxTokenBytes {
		return nil, errors.New("invalid token length")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != TokenVersion {
		return nil, errors.New("invalid token format")
	}
	unsigned := parts[0] + "." + parts[1]
	sig, err := b64.DecodeString(parts[2])
	if err != nil {
		return nil, errors.New("invalid token signature encoding")
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(unsigned))
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return nil, errors.New("invalid token signature")
	}
	raw, err := b64.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("invalid token payload encoding")
	}
	var claims Claims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return nil, errors.New("invalid token payload")
	}
	if claims.TaskID < 0 {
		return nil, errors.New("invalid task id")
	}
	if claims.ExpiresAt <= now.Unix() {
		return nil, errors.New("token expired")
	}
	domains, err := NormalizeDomains(claims.Domains)
	if err != nil {
		return nil, fmt.Errorf("invalid token domains: %w", err)
	}
	claims.Domains = domains
	return &claims, nil
}

// NormalizeDomains 校验并规范化任务级附加域名白名单。
// 仅接受公网可解析的普通主机名，拒绝 IP 字面量、通配符、端口、路径与单标签内网主机名。
func NormalizeDomains(list []string) ([]string, error) {
	seen := make(map[string]bool, len(list))
	out := make([]string, 0, len(list))
	for _, raw := range list {
		d := strings.ToLower(strings.TrimSpace(raw))
		d = strings.TrimSuffix(d, ".")
		d = strings.TrimPrefix(d, ".")
		if d == "" {
			continue
		}
		if strings.ContainsAny(d, "/\\:@*?[] ") || strings.Contains(d, "..") {
			return nil, fmt.Errorf("域名格式无效：%s", raw)
		}
		if len(d) > MaxDomainLen {
			return nil, fmt.Errorf("域名过长：%s", raw)
		}
		if net.ParseIP(d) != nil {
			return nil, fmt.Errorf("不允许直接填写 IP 地址：%s", raw)
		}
		labels := strings.Split(d, ".")
		if len(labels) < 2 {
			return nil, fmt.Errorf("请填写完整域名（例如 api.example.com）：%s", raw)
		}
		last := labels[len(labels)-1]
		if last == "local" || last == "internal" || last == "localhost" || last == "lan" || last == "home" {
			return nil, fmt.Errorf("不允许使用内网保留域名：%s", raw)
		}
		for _, label := range labels {
			if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
				return nil, fmt.Errorf("域名格式无效：%s", raw)
			}
			for i := 0; i < len(label); i++ {
				ch := label[i]
				if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') && ch != '-' {
					return nil, fmt.Errorf("域名格式无效：%s", raw)
				}
			}
		}
		// 顶级域不能为纯数字（排除 IPv4 变体与畸形域名）。
		if _, err := strconv.Atoi(last); err == nil {
			return nil, fmt.Errorf("域名格式无效：%s", raw)
		}
		if seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	if len(out) > MaxExtraDomains {
		return nil, fmt.Errorf("任务级网络白名单最多 %d 个域名", MaxExtraDomains)
	}
	return out, nil
}
