package controller

import (
	"crypto/tls"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/badhope/astra/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/go-ldap/ldap/v3"
	"gorm.io/gorm"
)

const ldapDialTimeout = 10 * time.Second

var ldapUsernameSanitizer = samlUsernameSanitizer

// ldapFilterEscaper escapes a username before inserting it into an LDAP filter.
func ldapBuildUserFilter(template, username string) string {
	escaped := ldap.EscapeFilter(username)
	if strings.Contains(template, "{{username}}") {
		return strings.ReplaceAll(template, "{{username}}", escaped)
	}
	return strings.ReplaceAll(template, "%s", escaped)
}

func ldapAttributeValue(entry *ldap.Entry, name string) string {
	if entry == nil {
		return ""
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	for _, attr := range entry.Attributes {
		if strings.EqualFold(attr.Name, name) && len(attr.Values) > 0 {
			return strings.TrimSpace(attr.Values[0])
		}
	}
	return ""
}

func ldapAttributeValues(entry *ldap.Entry, name string) []string {
	if entry == nil || strings.TrimSpace(name) == "" {
		return nil
	}
	for _, attr := range entry.Attributes {
		if strings.EqualFold(attr.Name, name) {
			out := make([]string, 0, len(attr.Values))
			for _, v := range attr.Values {
				if v = strings.TrimSpace(v); v != "" {
					out = append(out, v)
				}
			}
			return out
		}
	}
	return nil
}

func ldapDNCommonName(dn string) string {
	for _, part := range strings.Split(dn, ",") {
		part = strings.TrimSpace(part)
		if len(part) > 3 && strings.EqualFold(part[:3], "cn=") {
			return strings.TrimSpace(part[3:])
		}
	}
	return ""
}

func ldapGroupMatches(configured string, groups []string) bool {
	configured = strings.ToLower(strings.TrimSpace(configured))
	if configured == "" {
		return false
	}
	for _, group := range groups {
		lower := strings.ToLower(strings.TrimSpace(group))
		if lower == configured {
			return true
		}
		if !strings.Contains(configured, "=") && strings.ToLower(ldapDNCommonName(group)) == configured {
			return true
		}
	}
	return false
}

func ldapIsAdminGroupMember(cfg *system_setting.LDAPSettings, entry *ldap.Entry) bool {
	adminGroups := cfg.AdminGroupList()
	if len(adminGroups) == 0 {
		return false
	}
	groups := ldapAttributeValues(entry, cfg.EffectiveGroupAttribute())
	for _, adminGroup := range adminGroups {
		if ldapGroupMatches(adminGroup, groups) {
			return true
		}
	}
	return false
}

func ldapDial(cfg *system_setting.LDAPSettings) (*ldap.Conn, error) {
	u, err := system_setting.ParseLDAPServerURL(cfg.ServerURL)
	if err != nil {
		return nil, err
	}
	opts := []ldap.DialOpt{}
	if u.Scheme == "ldaps" {
		opts = append(opts, ldap.DialWithTLSConfig(&tls.Config{
			ServerName: u.Hostname(),
			MinVersion: tls.VersionTLS12,
		}))
	}
	conn, err := ldap.DialURL(cfg.ServerURL, opts...)
	if err != nil {
		return nil, err
	}
	conn.SetTimeout(ldapDialTimeout)
	return conn, nil
}

// ldapAuthenticate verifies username/password against the configured directory and
// returns the matched entry. Passwords are never stored or logged.
func ldapAuthenticate(cfg *system_setting.LDAPSettings, username, password string) (*ldap.Entry, error) {
	if strings.TrimSpace(password) == "" {
		return nil, errors.New("empty password")
	}
	conn, err := ldapDial(cfg)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if strings.TrimSpace(cfg.BindDN) != "" {
		if err := conn.Bind(cfg.BindDN, cfg.BindPassword); err != nil {
			return nil, err
		}
	}
	filter := ldapBuildUserFilter(cfg.EffectiveUserFilter(), username)
	attrs := []string{
		cfg.EffectiveUsernameAttribute(),
		cfg.EffectiveEmailAttribute(),
		cfg.EffectiveDisplayNameAttribute(),
		cfg.EffectiveGroupAttribute(),
	}
	attrs = uniqueNonEmptyStrings(attrs)
	request := ldap.NewSearchRequest(
		strings.TrimSpace(cfg.BaseDN),
		ldap.ScopeWholeSubtree,
		ldap.NeverDerefAliases,
		0,
		2,
		false,
		filter,
		attrs,
		nil,
	)
	result, err := conn.Search(request)
	if err != nil {
		return nil, err
	}
	if result == nil || len(result.Entries) != 1 {
		return nil, errors.New("ldap user not found or ambiguous")
	}
	entry := result.Entries[0]
	if strings.TrimSpace(entry.DN) == "" {
		return nil, errors.New("ldap entry has empty DN")
	}
	// Re-bind as the user with the supplied password; empty passwords are rejected above
	// so this can never succeed as an unauthenticated bind.
	if err := conn.Bind(entry.DN, password); err != nil {
		return nil, err
	}
	return entry, nil
}

func uniqueNonEmptyStrings(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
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
	sort.Strings(out)
	return out
}

func ldapNormalizeEmail(raw string) (string, error) {
	return samlNormalizeEmail(raw)
}

func ldapUniqueUsername(candidate, email string) string {
	base := strings.TrimSpace(candidate)
	if base == "" {
		if at := strings.Index(email, "@"); at > 0 {
			base = email[:at]
		}
	}
	base = ldapUsernameSanitizer.ReplaceAllString(base, "")
	base = strings.Trim(base, "._-")
	if base == "" {
		base = "ldapuser"
	}
	limit := model.UserNameMaxLength
	if limit <= 0 || limit > 20 {
		limit = 20
	}
	if utf8.RuneCountInString(base) > limit {
		runes := []rune(base)
		base = strings.TrimRight(string(runes[:limit]), "._-")
		if base == "" {
			base = "ldapuser"
		}
	}
	if exists, err := model.CheckUserExistOrDeleted(base, ""); err == nil && !exists {
		return base
	}
	for i := 0; i < 8; i++ {
		suffix := "-" + common.GetRandomString(4)
		trimmed := base
		if utf8.RuneCountInString(trimmed)+len(suffix) > limit {
			runes := []rune(trimmed)
			trimmed = strings.TrimRight(string(runes[:max(0, limit-len(suffix))]), "._-")
		}
		if trimmed == "" {
			trimmed = "ldap"
		}
		name := trimmed + strings.ToLower(suffix)
		if exists, err := model.CheckUserExistOrDeleted(name, ""); err == nil && !exists {
			return name
		}
	}
	return "ldap" + common.GetRandomString(8)
}

func ldapResolveUser(entry *ldap.Entry, loginName string, cfg *system_setting.LDAPSettings) (*model.User, error) {
	dn := strings.TrimSpace(entry.DN)
	if dn == "" {
		return nil, errors.New("LDAP 条目缺少 DN")
	}
	email, err := ldapNormalizeEmail(ldapAttributeValue(entry, cfg.EffectiveEmailAttribute()))
	if err != nil {
		return nil, errors.New("LDAP 账号未返回有效邮箱，无法登录")
	}
	if !samlEmailDomainAllowed(email, cfg.AllowedDomains()) {
		return nil, errors.New("该邮箱域名不在允许登录的范围内")
	}
	displayName := ldapAttributeValue(entry, cfg.EffectiveDisplayNameAttribute())
	if displayName == "" {
		displayName = ldapAttributeValue(entry, "displayName")
	}
	displayName = samlTruncateRunes(displayName, 20)
	usernameAttr := ldapAttributeValue(entry, cfg.EffectiveUsernameAttribute())
	if usernameAttr == "" {
		usernameAttr = loginName
	}
	// Only synchronize Astra roles when administrator groups are configured.
	// Without AdminGroups, a directory login must not demote manually granted admins.
	syncRole := len(cfg.AdminGroupList()) > 0
	role := common.RoleCommonUser
	if syncRole && ldapIsAdminGroupMember(cfg, entry) {
		role = common.RoleAdminUser
	}
	groupName := cfg.EffectiveDefaultGroup()

	// 1) Existing binding by LDAP entry DN.
	if user, err := model.GetUserByLdapId(dn); err == nil {
		if cfg.EffectiveAutoUpdate() && ldapSyncUserProfile(user, email, displayName, role, groupName, syncRole) {
			if err := model.PublishUserAuthCache(user.Id); err != nil {
				common.SysError(common.LogText("[LDAP] refresh auth cache failed: %s", err.Error()))
			}
		}
		return user, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errors.New("查询 LDAP 账号失败，请稍后重试")
	}
	// 2) Existing account with the same verified email: bind only if unbound.
	if existing, err := model.GetUserByNormalizedEmail(email); err == nil {
		if existing.LdapId != "" && existing.LdapId != dn {
			return nil, errors.New("该邮箱对应的账号已绑定其他 LDAP 身份，请联系管理员处理")
		}
		if existing.LdapId == "" {
			if err := model.BindLDAPAuthIdentity(existing.Id, dn); err != nil {
				if strings.Contains(err.Error(), "已绑定") {
					return nil, errors.New(err.Error())
				}
				return nil, errors.New("关联 LDAP 身份失败，请稍后重试")
			}
			existing.LdapId = dn
		}
		if cfg.EffectiveAutoUpdate() && ldapSyncUserProfile(existing, email, displayName, role, groupName, syncRole) {
			if err := model.PublishUserAuthCache(existing.Id); err != nil {
				common.SysError(common.LogText("[LDAP] refresh auth cache failed: %s", err.Error()))
			}
		}
		return existing, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		if strings.Contains(err.Error(), "多个相同邮箱") {
			return nil, errors.New("存在多个相同邮箱的账号，无法自动关联 LDAP，请联系管理员")
		}
		return nil, errors.New("查询 LDAP 账号失败，请稍后重试")
	}
	// 3) Provision a new account when auto-create is enabled and registration is open.
	if !cfg.EffectiveAutoCreate() {
		return nil, errors.New("LDAP 尚未为你开通账号，且管理员未开启自动创建，请联系管理员")
	}
	if !common.RegisterEnabled {
		return nil, errors.New("站点当前已关闭新用户注册，请联系管理员开通 LDAP 账号")
	}
	if err := model.EnsureEmailAvailable(email, 0); err != nil {
		if errors.Is(err, model.ErrEmailAlreadyTaken) {
			return nil, errors.New("该邮箱地址已被占用，请联系管理员处理")
		}
		return nil, errors.New("校验邮箱失败，请稍后重试")
	}
	uname := ldapUniqueUsername(usernameAttr, email)
	display := displayName
	if display == "" {
		display = uname
	}
	user := &model.User{
		Username:    uname,
		DisplayName: display,
		Email:       email,
		Role:        role,
		Status:      common.UserStatusEnabled,
		Group:       groupName,
		LdapId:      dn,
	}
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		return user.InsertWithTx(tx, 0)
	})
	if err != nil {
		if errors.Is(err, model.ErrEmailAlreadyTaken) {
			return nil, errors.New("该邮箱地址已被占用，请联系管理员处理")
		}
		common.SysError(common.LogText("[LDAP] create user failed: %s", err.Error()))
		return nil, errors.New("创建 LDAP 账号失败，请稍后重试或联系管理员")
	}
	user.FinalizeOAuthUserCreation(0)
	if reloaded, rerr := model.GetUserById(user.Id, false); rerr == nil {
		user = reloaded
	}
	return user, nil
}

// ldapSyncUserProfile updates display name, email, role and group from the directory.
// Existing username is left intact to avoid breaking API-key ownership assumptions.
func ldapSyncUserProfile(user *model.User, email, displayName string, role int, group string, syncRole bool) bool {
	updates := map[string]any{}
	if displayName != "" && user.DisplayName != displayName {
		updates["display_name"] = displayName
	}
	if email != "" && !strings.EqualFold(user.Email, email) {
		updates["email"] = model.NormalizeEmail(email)
	}
	if syncRole && role != user.Role && (user.Role == common.RoleCommonUser || user.Role == common.RoleAdminUser) {
		updates["role"] = role
	}
	if group != "" && user.Group != group {
		updates["group"] = group
	}
	if len(updates) == 0 {
		return false
	}
	if err := model.DB.Model(&model.User{}).Where("id = ?", user.Id).Updates(updates).Error; err != nil {
		common.SysError(common.LogText("[LDAP] update profile failed for user %d: %s", user.Id, err.Error()))
		return false
	}
	if v, ok := updates["display_name"].(string); ok {
		user.DisplayName = v
	}
	if v, ok := updates["email"].(string); ok {
		user.Email = v
	}
	if v, ok := updates["role"].(int); ok {
		user.Role = v
	}
	if v, ok := updates["group"].(string); ok {
		user.Group = v
	}
	return true
}

// AstraLDAPLogin authenticates a user against the configured LDAP/AD directory.
func AstraLDAPLogin(c *gin.Context) {
	cfg := system_setting.GetLDAPSettings()
	if !cfg.Enabled {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "企业目录登录未启用"})
		return
	}
	if err := cfg.ValidateConfiguration(); err != nil {
		common.SysError(common.LogText("[LDAP] configuration invalid: %s", err.Error()))
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "企业目录登录配置不完整，请联系管理员"})
		return
	}
	var loginRequest LoginRequest
	if err := common.DecodeJson(c.Request.Body, &loginRequest); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Invalid parameters"})
		return
	}
	username := strings.TrimSpace(loginRequest.Username)
	password := loginRequest.Password
	if username == "" || password == "" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Invalid parameters"})
		return
	}
	clientIP := c.ClientIP()
	if ok, msg, _ := model.AstraCheckLoginRisk(clientIP, username); !ok {
		model.AstraRecordAuthEvent("ldap_login_blocked", username, 0, clientIP, c.Request.UserAgent(), msg)
		c.JSON(http.StatusTooManyRequests, gin.H{"success": false, "message": msg})
		return
	}
	entry, err := ldapAuthenticate(cfg, username, password)
	if err != nil {
		model.AstraRecordAuthEvent("ldap_login_failed", username, 0, clientIP, c.Request.UserAgent(), "LDAP 认证失败")
		if ok, msg, _ := model.AstraCheckLoginRisk(clientIP, username); !ok {
			c.JSON(http.StatusTooManyRequests, gin.H{"success": false, "message": msg})
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "企业目录账号或密码错误"})
		return
	}
	user, err := ldapResolveUser(entry, username, cfg)
	if err != nil {
		model.AstraRecordAuthEvent("ldap_login_failed", username, 0, clientIP, c.Request.UserAgent(), err.Error())
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	if user.Status != common.UserStatusEnabled {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "该账号已被禁用，请联系管理员"})
		return
	}
	model.AstraRecordAuthEvent("login_success", user.Username, user.Id, clientIP, c.Request.UserAgent(), "ldap")
	c.Set("login_method", "ldap")
	setupLogin(user, nil, c)
}
