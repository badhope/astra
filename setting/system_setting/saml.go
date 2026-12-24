package system_setting

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/badhope/astra/setting/config"
)

// SAMLSettings 是 Astra 作为 SAML 2.0 Service Provider 的企业单点登录配置。
// IdP 元数据（实体 ID、SSO 地址、签名证书）由管理员填写；SP 元数据由 Astra 自动生成。
type SAMLSettings struct {
	Enabled              bool   `json:"enabled"`
	DisplayName          string `json:"display_name"`
	IdPEntityID          string `json:"idp_entity_id"`
	IdPSSOURL            string `json:"idp_sso_url"`
	IdPCertificate       string `json:"idp_certificate"`
	SPEntityID           string `json:"sp_entity_id"`
	AutoCreate           bool   `json:"auto_create"`
	AllowedEmailDomains  string `json:"allowed_email_domains"`
	AttributeEmail       string `json:"attribute_email"`
	AttributeDisplayName string `json:"attribute_display_name"`
	AttributeUsername    string `json:"attribute_username"`
}

var defaultSAMLSettings = SAMLSettings{AutoCreate: true}

func init() {
	config.GlobalConfig.Register("saml", &defaultSAMLSettings)
}

func GetSAMLSettings() *SAMLSettings {
	return &defaultSAMLSettings
}

func (s *SAMLSettings) GetEffectiveDisplayName() string {
	if s == nil {
		return "SAML SSO"
	}
	if v := strings.TrimSpace(s.DisplayName); v != "" {
		return v
	}
	return "SAML SSO"
}

func (s *SAMLSettings) EffectiveSPEntityID(serverAddress string) string {
	if s != nil {
		if v := strings.TrimSpace(s.SPEntityID); v != "" {
			return v
		}
	}
	base := strings.TrimRight(strings.TrimSpace(serverAddress), "/")
	if base == "" {
		return "/api/oauth/saml/metadata"
	}
	return base + "/api/oauth/saml/metadata"
}

func (s *SAMLSettings) EffectiveACSURL(serverAddress string) string {
	base := strings.TrimRight(strings.TrimSpace(serverAddress), "/")
	return base + "/api/oauth/saml/acs"
}

func (s *SAMLSettings) EffectiveMetadataURL(serverAddress string) string {
	base := strings.TrimRight(strings.TrimSpace(serverAddress), "/")
	return base + "/api/oauth/saml/metadata"
}

// AllowedDomains 返回规范化的邮箱域名白名单（小写、去掉 @ 前缀）。
func (s *SAMLSettings) AllowedDomains() []string {
	if s == nil {
		return nil
	}
	parts := strings.FieldsFunc(s.AllowedEmailDomains, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == ' ' || r == '\t'
	})
	out := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, part := range parts {
		d := strings.Trim(strings.ToLower(strings.TrimSpace(part)), "@")
		d = strings.TrimPrefix(d, ".")
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out
}

// ParseSAMLIdPCertificates 解析 IdP 签名证书：支持一个或多个 PEM 证书；也支持纯 base64 DER。
func ParseSAMLIdPCertificates(raw string) ([]*x509.Certificate, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("IdP 签名证书不能为空")
	}
	if len(raw) > 64*1024 {
		return nil, errors.New("IdP 签名证书过大")
	}
	var certs []*x509.Certificate
	rest := []byte(raw)
	for {
		block, next := pem.Decode(rest)
		if block == nil {
			break
		}
		rest = next
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("IdP 证书解析失败: %w", err)
		}
		certs = append(certs, cert)
		if len(certs) > 5 {
			return nil, errors.New("IdP 签名证书最多支持 5 张（用于证书轮换）")
		}
	}
	if len(certs) == 0 {
		compact := strings.Join(strings.Fields(raw), "")
		der, err := base64.StdEncoding.DecodeString(compact)
		if err != nil {
			// 尝试标准无填充与 URL 编码。
			if der2, err2 := base64.RawStdEncoding.DecodeString(compact); err2 == nil {
				der = der2
			} else if der3, err3 := base64.RawURLEncoding.DecodeString(compact); err3 == nil {
				der = der3
			} else {
				return nil, errors.New("IdP 签名证书格式无效，请粘贴 PEM 证书或 base64 DER")
			}
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, fmt.Errorf("IdP 证书解析失败: %w", err)
		}
		certs = append(certs, cert)
	}
	if len(certs) == 0 {
		return nil, errors.New("未找到有效的 IdP 证书")
	}
	now := time.Now().UTC()
	for _, cert := range certs {
		if now.After(cert.NotAfter) {
			return nil, fmt.Errorf("IdP 证书已过期（%s）", cert.NotAfter.Format("2006-01-02"))
		}
	}
	return certs, nil
}

// ValidateConfiguration 校验启用 SAML 所需的必填项与格式。
func (s *SAMLSettings) ValidateConfiguration() error {
	if s == nil {
		return errors.New("SAML 配置为空")
	}
	if strings.TrimSpace(s.IdPEntityID) == "" {
		return errors.New("请填写 IdP Entity ID")
	}
	if len(s.IdPEntityID) > 500 {
		return errors.New("IdP Entity ID 过长")
	}
	u, err := url.Parse(strings.TrimSpace(s.IdPSSOURL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return errors.New("IdP SSO URL 必须是有效的 http/https 地址")
	}
	if u.User != nil {
		return errors.New("IdP SSO URL 不能包含用户信息")
	}
	if v := strings.TrimSpace(s.SPEntityID); v != "" {
		sp, err := url.Parse(v)
		if err != nil || (sp.Scheme != "https" && sp.Scheme != "http") || sp.Host == "" {
			return errors.New("SP Entity ID 必须是有效的 http/https 地址；留空则自动使用站点地址")
		}
	}
	if _, err := ParseSAMLIdPCertificates(s.IdPCertificate); err != nil {
		return err
	}
	for _, d := range s.AllowedDomains() {
		if strings.ContainsAny(d, " /\\@:") || !strings.Contains(d, ".") {
			return fmt.Errorf("允许的邮箱域名格式无效：%s", d)
		}
	}
	for name, v := range map[string]string{
		"邮箱属性名":  s.AttributeEmail,
		"显示名属性名": s.AttributeDisplayName,
		"用户名属性名": s.AttributeUsername,
	} {
		if len(strings.TrimSpace(v)) > 255 {
			return fmt.Errorf("%s过长", name)
		}
	}
	return nil
}
