package controller

import (
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/badhope/astra/setting/system_setting"
	"github.com/glebarez/sqlite"
	"github.com/go-ldap/ldap/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestLDAPSettingsValidation(t *testing.T) {
	valid := &system_setting.LDAPSettings{
		Enabled:             true,
		ServerURL:           "ldaps://ldap.example.com:636",
		BindDN:              "cn=svc,dc=example,dc=com",
		BindPassword:        "secret",
		BaseDN:              "ou=people,dc=example,dc=com",
		UserFilter:          "(uid={{username}})",
		DefaultGroup:        "staff",
		AllowedEmailDomains: "example.com, corp.example.com",
	}
	require.NoError(t, valid.ValidateConfiguration())
	assert.Equal(t, "LDAP", (&system_setting.LDAPSettings{}).GetEffectiveDisplayName())
	assert.Equal(t, "(uid={{username}})", (&system_setting.LDAPSettings{}).EffectiveUserFilter())

	cases := []struct {
		name   string
		mutate func(*system_setting.LDAPSettings)
	}{
		{"bad scheme", func(c *system_setting.LDAPSettings) { c.ServerURL = "http://ldap.example.com" }},
		{"missing host", func(c *system_setting.LDAPSettings) { c.ServerURL = "ldap:///dc=example" }},
		{"missing base", func(c *system_setting.LDAPSettings) { c.BaseDN = "" }},
		{"missing placeholder", func(c *system_setting.LDAPSettings) { c.UserFilter = "(uid=admin)" }},
		{"password without bind dn", func(c *system_setting.LDAPSettings) { c.BindDN = "" }},
		{"bad allowed domain", func(c *system_setting.LDAPSettings) { c.AllowedEmailDomains = "not a domain" }},
		{"url userinfo", func(c *system_setting.LDAPSettings) { c.ServerURL = "ldap://user:pass@ldap.example.com" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := *valid
			tc.mutate(&cfg)
			assert.Error(t, cfg.ValidateConfiguration())
		})
	}
}

func TestLDAPFilterEscapingAndGroups(t *testing.T) {
	filter := ldapBuildUserFilter("(uid={{username}})", `a*()\b`)
	assert.Equal(t, `(uid=a\2a\28\29\5cb)`, filter)
	assert.Equal(t, `(uid=alice)`, ldapBuildUserFilter("(uid=%s)", "alice"))

	dn := "cn=astra-admins,ou=groups,dc=example,dc=com"
	assert.True(t, ldapGroupMatches("astra-admins", []string{dn}))
	assert.True(t, ldapGroupMatches(dn, []string{strings.ToLower(dn)}))
	assert.False(t, ldapGroupMatches("other-admins", []string{dn}))
	assert.False(t, ldapGroupMatches("", []string{dn}))

	cfg := &system_setting.LDAPSettings{GroupAttribute: "memberOf", AdminGroups: "astra-admins, cn=ops"}
	entry := &ldap.Entry{DN: "uid=alice,ou=people,dc=example,dc=com", Attributes: []*ldap.EntryAttribute{{
		Name: "memberOf", Values: []string{"cn=astra-admins,ou=groups,dc=example,dc=com"},
	}}}
	assert.True(t, ldapIsAdminGroupMember(cfg, entry))
	entry.Attributes[0].Values = []string{"cn=regular,ou=groups,dc=example,dc=com"}
	assert.False(t, ldapIsAdminGroupMember(cfg, entry))
}

func liftLDAPDB(t *testing.T) {
	t.Helper()
	oldDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Log{}))
	oldRedis := common.RedisEnabled
	common.RedisEnabled = false
	model.DB = db
	t.Cleanup(func() {
		model.DB = oldDB
		common.RedisEnabled = oldRedis
	})
}

func TestLDAPResolveUserAutoProvisionAndSync(t *testing.T) {
	liftLDAPDB(t)
	oldRegister := common.RegisterEnabled
	common.RegisterEnabled = true
	t.Cleanup(func() { common.RegisterEnabled = oldRegister })

	cfg := &system_setting.LDAPSettings{
		Enabled:              true,
		AutoCreate:           true,
		AutoUpdate:           true,
		DefaultGroup:         "staff",
		GroupAttribute:       "memberOf",
		AdminGroups:          "astra-admins",
		EmailAttribute:       "mail",
		DisplayNameAttribute: "cn",
		UsernameAttribute:    "uid",
		AllowedEmailDomains:  "example.com",
	}
	dn := "uid=alice,ou=people,dc=example,dc=com"
	entry := &ldap.Entry{DN: dn, Attributes: []*ldap.EntryAttribute{
		{Name: "uid", Values: []string{"alice"}},
		{Name: "mail", Values: []string{"alice@example.com"}},
		{Name: "cn", Values: []string{"Alice Wang"}},
		{Name: "memberOf", Values: []string{"cn=astra-admins,ou=groups,dc=example,dc=com"}},
	}}
	user, err := ldapResolveUser(entry, "alice", cfg)
	require.NoError(t, err)
	require.NotNil(t, user)
	assert.Equal(t, dn, user.LdapId)
	assert.Equal(t, "alice@example.com", user.Email)
	assert.Equal(t, "Alice Wang", user.DisplayName)
	assert.Equal(t, common.RoleAdminUser, user.Role)
	assert.Equal(t, "staff", user.Group)

	// Directory change is reflected on subsequent login (auto-update).
	entry.Attributes[2].Values = []string{"Alice Updated"}
	entry.Attributes[3].Values = []string{"cn=regular,ou=groups,dc=example,dc=com"}
	user2, err := ldapResolveUser(entry, "alice", cfg)
	require.NoError(t, err)
	assert.Equal(t, user.Id, user2.Id)
	stored, err := model.GetUserById(user.Id, false)
	require.NoError(t, err)
	assert.Equal(t, "Alice Updated", stored.DisplayName)
	assert.Equal(t, common.RoleCommonUser, stored.Role)

	// Without AdminGroups LDAP must not overwrite a manually granted admin role.
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", user.Id).Update("role", common.RoleAdminUser).Error)
	cfg.AdminGroups = ""
	entry.Attributes[2].Values = []string{"Alice Manual"}
	_, err = ldapResolveUser(entry, "alice", cfg)
	require.NoError(t, err)
	stored, err = model.GetUserById(user.Id, false)
	require.NoError(t, err)
	assert.Equal(t, "Alice Manual", stored.DisplayName)
	assert.Equal(t, common.RoleAdminUser, stored.Role)

	// Auto-update disabled keeps the stored profile and clears admin role? No: sync skipped.
	cfg.AutoUpdate = false
	entry.Attributes[2].Values = []string{"Should Not Apply"}
	_, err = ldapResolveUser(entry, "alice", cfg)
	require.NoError(t, err)
	stored, _ = model.GetUserById(user.Id, false)
	assert.Equal(t, "Alice Manual", stored.DisplayName)

	// Domain whitelist blocks other verified emails.
	entry2 := &ldap.Entry{DN: "uid=bob,ou=people,dc=example,dc=com", Attributes: []*ldap.EntryAttribute{
		{Name: "uid", Values: []string{"bob"}},
		{Name: "mail", Values: []string{"bob@other.example"}},
		{Name: "cn", Values: []string{"Bob"}},
	}}
	_, err = ldapResolveUser(entry2, "bob", cfg)
	assert.Error(t, err)

	// Missing email is rejected.
	entry3 := &ldap.Entry{DN: "uid=noemail,ou=people,dc=example,dc=com", Attributes: []*ldap.EntryAttribute{
		{Name: "uid", Values: []string{"noemail"}},
	}}
	_, err = ldapResolveUser(entry3, "noemail", cfg)
	assert.Error(t, err)

	// Auto-create disabled rejects unknown users.
	cfg.AutoCreate = false
	entry4 := &ldap.Entry{DN: "uid=carol,ou=people,dc=example,dc=com", Attributes: []*ldap.EntryAttribute{
		{Name: "uid", Values: []string{"carol"}},
		{Name: "mail", Values: []string{"carol@example.com"}},
		{Name: "cn", Values: []string{"Carol"}},
	}}
	_, err = ldapResolveUser(entry4, "carol", cfg)
	assert.Error(t, err)
}

func TestLDAPAuthenticateRejectsEmptyPasswordAndUnreachableServer(t *testing.T) {
	cfg := &system_setting.LDAPSettings{ServerURL: "ldap://127.0.0.1:1", BindDN: "cn=svc", BindPassword: "x", BaseDN: "dc=example", UserFilter: "(uid={{username}})"}
	_, err := ldapAuthenticate(cfg, "alice", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "empty password")

	// A TCP listener that closes immediately must fail authentication (and not panic).
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	cfg.ServerURL = fmt.Sprintf("ldap://%s", ln.Addr().String())
	_, err = ldapAuthenticate(cfg, "alice", "password")
	require.Error(t, err)
}
