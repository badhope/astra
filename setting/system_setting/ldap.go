package system_setting

import (
	"errors"
	"net/url"
	"strings"

	"github.com/badhope/astra/setting/config"
)

// LDAPSettings 配置企业目录（LDAP / Active Directory）直连登录与账号同步。
// 用户使用目录账号密码登录 Astra，密码只在登录请求中用于向目录服务器验证，不会被保存。
type LDAPSettings struct {
	Enabled              bool   `json:"enabled"`
	DisplayName          string `json:"display_name"`
	ServerURL            string `json:"server_url"`
	BindDN               string `json:"bind_dn"`
	BindPassword         string `json:"bind_password"`
	BaseDN               string `json:"base_dn"`
	UserFilter           string `json:"user_filter"`
	UsernameAttribute    string `json:"username_attribute"`
	EmailAttribute       string `json:"email_attribute"`
	DisplayNameAttribute string `json:"display_name_attribute"`
	GroupAttribute       string `json:"group_attribute"`
	AdminGroups          string `json:"admin_groups"`
	DefaultGroup         string `json:"default_group"`
	AutoCreate           bool   `json:"auto_create"`
	AutoUpdate           bool   `json:"auto_update"`
	AllowedEmailDomains  string `json:"allowed_email_domains"`
}

var defaultLDAPSettings = LDAPSettings{
	AutoCreate:     true,
	AutoUpdate:     true,
	DefaultGroup:   "default",
	UserFilter:     "(uid={{username}})",
	EmailAttribute: "mail",
	GroupAttribute: "memberOf",
}

func init() {
	config.GlobalConfig.Register("ldap", &defaultLDAPSettings)
}

func GetLDAPSettings() *LDAPSettings {
	return &defaultLDAPSettings
}

func (s *LDAPSettings) GetEffectiveDisplayName() string {
	if s == nil {
		return "LDAP"
	}
	if v := strings.TrimSpace(s.DisplayName); v != "" {
		return v
	}
	return "LDAP"
}

func (s *LDAPSettings) EffectiveUserFilter() string {
	if s == nil || strings.TrimSpace(s.UserFilter) == "" {
		return "(uid={{username}})"
	}
	return strings.TrimSpace(s.UserFilter)
}

func (s *LDAPSettings) EffectiveUsernameAttribute() string {
	if s == nil || strings.TrimSpace(s.UsernameAttribute) == "" {
		return "uid"
	}
	return strings.TrimSpace(s.UsernameAttribute)
}

func (s *LDAPSettings) EffectiveEmailAttribute() string {
	if s == nil || strings.TrimSpace(s.EmailAttribute) == "" {
		return "mail"
	}
	return strings.TrimSpace(s.EmailAttribute)
}

func (s *LDAPSettings) EffectiveDisplayNameAttribute() string {
	if s == nil || strings.TrimSpace(s.DisplayNameAttribute) == "" {
		return "cn"
	}
	return strings.TrimSpace(s.DisplayNameAttribute)
}

func (s *LDAPSettings) EffectiveGroupAttribute() string {
	if s == nil || strings.TrimSpace(s.GroupAttribute) == "" {
		return "memberOf"
	}
	return strings.TrimSpace(s.GroupAttribute)
}

func (s *LDAPSettings) EffectiveAutoCreate() bool {
	return s == nil || s.AutoCreate
}

func (s *LDAPSettings) EffectiveAutoUpdate() bool {
	return s == nil || s.AutoUpdate
}

func (s *LDAPSettings) EffectiveDefaultGroup() string {
	if s == nil || strings.TrimSpace(s.DefaultGroup) == "" {
		return "default"
	}
	return strings.TrimSpace(s.DefaultGroup)
}

func (s *LDAPSettings) AdminGroupList() []string {
	if s == nil {
		return nil
	}
	parts := strings.FieldsFunc(s.AdminGroups, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\t'
	})
	out := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, part := range parts {
		v := strings.TrimSpace(part)
		if v == "" {
			continue
		}
		key := strings.ToLower(v)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, v)
	}
	return out
}

func ldapTrimAllowedDomain(part string) string {
	d := strings.Trim(strings.ToLower(strings.TrimSpace(part)), "@")
	return strings.TrimPrefix(d, ".")
}

// AllowedDomains 返回规范化的邮箱域名白名单（支持逗号、分号、空白分隔）。
func (s *LDAPSettings) AllowedDomains() []string {
	if s == nil {
		return nil
	}
	parts := strings.FieldsFunc(s.AllowedEmailDomains, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == ' ' || r == '\t'
	})
	out := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, part := range parts {
		d := ldapTrimAllowedDomain(part)
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out
}

// ParseLDAPServerURL 校验并解析 ldap:// 或 ldaps:// 地址。
func ParseLDAPServerURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("LDAP 服务器地址不能为空")
	}
	if len(raw) > 512 {
		return nil, errors.New("LDAP 服务器地址过长")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return nil, errors.New("LDAP 服务器地址必须为 ldap:// 或 ldaps:// 地址")
	}
	if u.Scheme != "ldap" && u.Scheme != "ldaps" {
		return nil, errors.New("LDAP 服务器地址仅支持 ldap:// 或 ldaps://")
	}
	if u.User != nil {
		return nil, errors.New("LDAP 服务器地址不能包含用户名或密码")
	}
	if u.Path != "" && u.Path != "/" {
		return nil, errors.New("LDAP 服务器地址不能包含路径")
	}
	return u, nil
}

// ValidateConfiguration 在启用 LDAP 登录前校验必要配置。
func (s *LDAPSettings) ValidateConfiguration() error {
	if s == nil {
		return errors.New("LDAP 配置为空")
	}
	if _, err := ParseLDAPServerURL(s.ServerURL); err != nil {
		return err
	}
	if strings.TrimSpace(s.BaseDN) == "" {
		return errors.New("LDAP Base DN 不能为空")
	}
	filter := s.EffectiveUserFilter()
	if !strings.Contains(filter, "{{username}}") {
		return errors.New("LDAP 用户过滤器必须包含 {{username}} 占位符")
	}
	if strings.TrimSpace(s.BindPassword) != "" && strings.TrimSpace(s.BindDN) == "" {
		return errors.New("填写 LDAP 绑定密码时必须同时填写绑定 DN")
	}
	for _, d := range s.AllowedDomains() {
		if strings.ContainsAny(d, " /\\@:") || !strings.Contains(d, ".") {
			return errors.New("LDAP 允许的邮箱域名格式不正确")
		}
	}
	return nil
}
