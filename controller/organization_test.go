package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupOrgTest(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	oldDB := model.DB
	oldRedis := common.RedisEnabled
	common.RedisEnabled = false
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.Organization{}, &model.OrganizationMember{}, &model.PasskeyCredential{}, &model.TwoFA{}, &model.UserOAuthBinding{}, &model.UserSession{}, &model.ExternalIdentityClaim{}, &model.Log{}))
	model.DB = db
	t.Cleanup(func() {
		model.DB = oldDB
		common.RedisEnabled = oldRedis
	})
}

func orgReq(t *testing.T, method, path, body string, userID, role int, params gin.Params, handler gin.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(method, path, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = params
	if userID > 0 {
		c.Set("id", userID)
		c.Set("role", role)
	}
	handler(c)
	c.Writer.WriteHeaderNow()
	return rec
}

func createOrgTestUser(t *testing.T, name string, role int) *model.User {
	t.Helper()
	u := &model.User{Username: name, Email: name + "@example.com", Password: "x", Role: role, Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, AffCode: "aff-" + name}
	require.NoError(t, model.DB.Create(u).Error)
	return u
}

func TestOrganizationRBACLifecycle(t *testing.T) {
	setupOrgTest(t)
	owner := createOrgTestUser(t, "owner", common.RoleCommonUser)
	alice := createOrgTestUser(t, "alice", common.RoleCommonUser)
	bob := createOrgTestUser(t, "bob", common.RoleCommonUser)

	rec := orgReq(t, http.MethodPost, "/api/organizations", `{"name":"Acme","slug":"acme-corp","description":"first"}`, owner.Id, owner.Role, nil, CreateOrganization)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var org model.Organization
	require.NoError(t, model.DB.Where("slug = ?", "acme-corp").First(&org).Error)
	assert.Equal(t, owner.Id, org.CreatedBy)

	// Duplicate slug returns conflict.
	rec = orgReq(t, http.MethodPost, "/api/organizations", `{"name":"Other","slug":"acme-corp"}`, owner.Id, owner.Role, nil, CreateOrganization)
	assert.Equal(t, http.StatusConflict, rec.Code)

	// Owner lists own org; non-member sees none and cannot read detail.
	rec = orgReq(t, http.MethodGet, "/api/organizations", "", owner.Id, owner.Role, nil, ListOrganizations)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "acme-corp")
	rec = orgReq(t, http.MethodGet, "/api/organizations", "", alice.Id, alice.Role, nil, ListOrganizations)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "acme-corp")
	rec = orgReq(t, http.MethodGet, "/api/organizations/1", "", alice.Id, alice.Role, gin.Params{{Key: "id", Value: fmt.Sprint(org.Id)}}, GetOrganization)
	assert.Equal(t, http.StatusForbidden, rec.Code)

	// Owner adds alice and bob as members; duplicate add conflicts.
	for _, member := range []*model.User{alice, bob} {
		body := fmt.Sprintf(`{"user_id":%d,"role":"member"}`, member.Id)
		rec = orgReq(t, http.MethodPost, "/api/organizations/1/members", body, owner.Id, owner.Role, gin.Params{{Key: "id", Value: fmt.Sprint(org.Id)}}, AddOrganizationMember)
		assert.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	}
	rec = orgReq(t, http.MethodPost, "/api/organizations/1/members", fmt.Sprintf(`{"user_id":%d}`, alice.Id), owner.Id, owner.Role, gin.Params{{Key: "id", Value: fmt.Sprint(org.Id)}}, AddOrganizationMember)
	assert.Equal(t, http.StatusConflict, rec.Code)

	// Add by username/email identity works for an existing user.
	carol := createOrgTestUser(t, "carol", common.RoleCommonUser)
	rec = orgReq(t, http.MethodPost, "/api/organizations/1/members", `{"identity":"carol","role":"admin"}`, owner.Id, owner.Role, gin.Params{{Key: "id", Value: fmt.Sprint(org.Id)}}, AddOrganizationMember)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	// Only the owner may grant admin; an org admin can still add plain members.
	dave := createOrgTestUser(t, "dave", common.RoleCommonUser)
	rec = orgReq(t, http.MethodPost, "/api/organizations/1/members", fmt.Sprintf(`{"user_id":%d,"role":"admin"}`, dave.Id), carol.Id, carol.Role, gin.Params{{Key: "id", Value: fmt.Sprint(org.Id)}}, AddOrganizationMember)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	rec = orgReq(t, http.MethodPost, "/api/organizations/1/members", fmt.Sprintf(`{"user_id":%d,"role":"member"}`, dave.Id), carol.Id, carol.Role, gin.Params{{Key: "id", Value: fmt.Sprint(org.Id)}}, AddOrganizationMember)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	// An explicitly empty description clears the field instead of keeping stale data.
	rec = orgReq(t, http.MethodPatch, "/api/organizations/1", `{"description":""}`, owner.Id, owner.Role, gin.Params{{Key: "id", Value: fmt.Sprint(org.Id)}}, UpdateOrganization)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, model.DB.First(&org, org.Id).Error)
	assert.Equal(t, "Acme", org.Name)
	assert.Equal(t, "", org.Description)

	// Plain member cannot add/update members or update org.
	memberParams := gin.Params{{Key: "id", Value: fmt.Sprint(org.Id)}}
	rec = orgReq(t, http.MethodPost, "/api/organizations/1/members", fmt.Sprintf(`{"user_id":%d}`, bob.Id), alice.Id, alice.Role, memberParams, AddOrganizationMember)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	rec = orgReq(t, http.MethodPatch, "/api/organizations/1", `{"name":"Hacked"}`, alice.Id, alice.Role, memberParams, UpdateOrganization)
	assert.Equal(t, http.StatusForbidden, rec.Code)

	// Admin cannot promote member to owner, but owner can.
	updateParams := func(userID int) gin.Params {
		return gin.Params{{Key: "id", Value: fmt.Sprint(org.Id)}, {Key: "user_id", Value: fmt.Sprint(userID)}}
	}
	rec = orgReq(t, http.MethodPatch, "/api/organizations/1/members/2", `{"role":"owner"}`, carol.Id, carol.Role, updateParams(bob.Id), UpdateOrganizationMemberRole)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	rec = orgReq(t, http.MethodPatch, "/api/organizations/1/members/2", `{"role":"owner"}`, owner.Id, owner.Role, updateParams(bob.Id), UpdateOrganizationMemberRole)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	// With two owners, one may step down; last owner cannot be removed.
	rec = orgReq(t, http.MethodPatch, "/api/organizations/1/members/2", `{"role":"member"}`, owner.Id, owner.Role, updateParams(owner.Id), UpdateOrganizationMemberRole)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = orgReq(t, http.MethodDelete, "/api/organizations/1/members/2", "", bob.Id, bob.Role, updateParams(bob.Id), RemoveOrganizationMember)
	assert.Equal(t, http.StatusConflict, rec.Code)

	// Admin can remove a plain member and cannot remove owner.
	// bob is still an owner; an admin cannot remove an owner.
	rec = orgReq(t, http.MethodDelete, "/api/organizations/1/members/2", "", carol.Id, carol.Role, updateParams(bob.Id), RemoveOrganizationMember)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	// Admin can remove a plain member; Owner can remove an admin; plain member can leave.
	rec = orgReq(t, http.MethodDelete, "/api/organizations/1/members/2", "", carol.Id, carol.Role, updateParams(alice.Id), RemoveOrganizationMember)
	assert.Equal(t, http.StatusNoContent, rec.Code)
	rec = orgReq(t, http.MethodDelete, "/api/organizations/1/members/2", "", bob.Id, bob.Role, updateParams(carol.Id), RemoveOrganizationMember)
	assert.Equal(t, http.StatusNoContent, rec.Code)

	// Non-owner cannot delete org; owner can.
	// member/former admin carol (now not a member) cannot delete; owner bob can.
	rec = orgReq(t, http.MethodDelete, "/api/organizations/1", "", carol.Id, carol.Role, memberParams, DeleteOrganization)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	rec = orgReq(t, http.MethodDelete, "/api/organizations/1", "", bob.Id, bob.Role, memberParams, DeleteOrganization)
	assert.Equal(t, http.StatusNoContent, rec.Code)
	var remaining int64
	model.DB.Model(&model.Organization{}).Count(&remaining)
	assert.Zero(t, remaining)
}

func TestMergeUserAccountsTransfersAssetsAndGuards(t *testing.T) {
	setupOrgTest(t)
	source := createOrgTestUser(t, "merge-src", common.RoleCommonUser)
	target := createOrgTestUser(t, "merge-dst", common.RoleCommonUser)
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", source.Id).Updates(map[string]any{"quota": 100, "used_quota": 5, "ldap_id": "uid=src,dc=example"}).Error)
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", target.Id).Updates(map[string]any{"quota": 200, "used_quota": 7}).Error)
	require.NoError(t, model.DB.Create(&model.Token{UserId: source.Id, Key: "sk-merge-src", Name: "src-token", Status: common.TokenStatusEnabled}).Error)
	require.NoError(t, model.DB.Create(&model.PasskeyCredential{UserID: source.Id, CredentialID: "cred-src", PublicKey: "pk"}).Error)
	actor := createOrgTestUser(t, "merge-actor", common.RoleRootUser)

	require.NoError(t, model.MergeUserAccounts(source.Id, target.Id, actor.Id))
	var reloaded model.User
	require.NoError(t, model.DB.First(&reloaded, target.Id).Error)
	assert.Equal(t, 300, reloaded.Quota)
	assert.Equal(t, 12, reloaded.UsedQuota)
	assert.Equal(t, "uid=src,dc=example", reloaded.LdapId)
	var token model.Token
	require.NoError(t, model.DB.Unscoped().Where("name = ?", "src-token").First(&token).Error)
	assert.Equal(t, target.Id, token.UserId)
	var passkey model.PasskeyCredential
	require.NoError(t, model.DB.Where("credential_id = ?", "cred-src").First(&passkey).Error)
	assert.Equal(t, target.Id, passkey.UserID)
	_, err := model.GetUserById(source.Id, false)
	assert.Error(t, err)

	// Root accounts cannot be merged; both-passkey conflict is rejected.
	other := createOrgTestUser(t, "merge-other", common.RoleCommonUser)
	assert.Error(t, model.MergeUserAccounts(other.Id, actor.Id, actor.Id))
	conflictSrc := createOrgTestUser(t, "merge-conflict-src", common.RoleCommonUser)
	conflictDst := createOrgTestUser(t, "merge-conflict-dst", common.RoleCommonUser)
	require.NoError(t, model.DB.Create(&model.PasskeyCredential{UserID: conflictSrc.Id, CredentialID: "cred-a", PublicKey: "pk"}).Error)
	require.NoError(t, model.DB.Create(&model.PasskeyCredential{UserID: conflictDst.Id, CredentialID: "cred-b", PublicKey: "pk"}).Error)
	assert.Error(t, model.MergeUserAccounts(conflictSrc.Id, conflictDst.Id, actor.Id))

	// Disabled targets must not absorb another account.
	disabledSrc := createOrgTestUser(t, "merge-disabled-src", common.RoleCommonUser)
	disabledDst := createOrgTestUser(t, "merge-disabled-dst", common.RoleCommonUser)
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", disabledDst.Id).Update("status", common.UserStatusDisabled).Error)
	assert.Error(t, model.MergeUserAccounts(disabledSrc.Id, disabledDst.Id, actor.Id))

	// Conflicting external identity claims abort the merge instead of deleting the source claim.
	claimSrc := createOrgTestUser(t, "merge-claim-src", common.RoleCommonUser)
	claimDst := createOrgTestUser(t, "merge-claim-dst", common.RoleCommonUser)
	require.NoError(t, model.DB.Create(&model.ExternalIdentityClaim{Provider: "github", Subject: "sub-src", UserId: claimSrc.Id}).Error)
	require.NoError(t, model.DB.Create(&model.ExternalIdentityClaim{Provider: "github", Subject: "sub-dst", UserId: claimDst.Id}).Error)
	assert.Error(t, model.MergeUserAccounts(claimSrc.Id, claimDst.Id, actor.Id))
	var claimCount int64
	model.DB.Model(&model.ExternalIdentityClaim{}).Where("user_id = ?", claimSrc.Id).Count(&claimCount)
	assert.Equal(t, int64(1), claimCount, "failed merge must not delete source claims")
}
