package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/middleware"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupSCIMTest(t *testing.T) (*gin.Engine, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	oldDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserAccessToken{}, &model.UserSession{}))
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	oldRedisEnabled := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = oldRedisEnabled })
	t.Setenv("SCIM_TOKEN", "scim-test-token")
	engine := gin.New()
	group := engine.Group("/scim/v2")
	group.Use(middleware.SCIMAuth())
	group.GET("/ServiceProviderConfig", SCIMServiceProviderConfig)
	group.GET("/Users", SCIMListUsers)
	group.POST("/Users", SCIMCreateUser)
	group.GET("/Users/:id", SCIMGetUser)
	group.PUT("/Users/:id", SCIMReplaceUser)
	group.PATCH("/Users/:id", SCIMPatchUser)
	group.DELETE("/Users/:id", SCIMDeleteUser)
	return engine, "scim-test-token"
}

func scimRequest(t *testing.T, engine *gin.Engine, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/scim+json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	return rec
}

func TestSCIMAuthAndServiceProviderConfig(t *testing.T) {
	engine, token := setupSCIMTest(t)
	rec := scimRequest(t, engine, http.MethodGet, "/scim/v2/Users", "", "")
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	rec = scimRequest(t, engine, http.MethodGet, "/scim/v2/Users", "wrong", "")
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	rec = scimRequest(t, engine, http.MethodGet, "/scim/v2/ServiceProviderConfig", token, "")
	require.Equal(t, http.StatusOK, rec.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, []any{"urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"}, body["schemas"])
	assert.NotContains(t, body, "data")
	assert.Equal(t, true, body["patch"].(map[string]any)["supported"])

	t.Setenv("SCIM_TOKEN", "")
	rec = scimRequest(t, engine, http.MethodGet, "/scim/v2/Users", token, "")
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
}

func TestSCIMUserProvisioningLifecycle(t *testing.T) {
	engine, token := setupSCIMTest(t)
	createBody := `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:User"],"userName":"alice@example.com","displayName":"Alice Wang","externalId":"ext-alice","emails":[{"value":"alice@example.com","primary":true,"type":"work"}],"active":true,"name":{"givenName":"Alice","familyName":"Wang"}}`
	rec := scimRequest(t, engine, http.MethodPost, "/scim/v2/Users", token, createBody)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var created scimUser
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	require.NotEmpty(t, created.ID)
	assert.Equal(t, "alice@example.com", created.UserName)
	assert.Equal(t, "Alice Wang", created.DisplayName)
	assert.Equal(t, "ext-alice", created.ExternalID)
	require.NotNil(t, created.Active)
	assert.True(t, *created.Active)
	assert.Equal(t, "User", created.Meta.ResourceType)

	var stored model.User
	require.NoError(t, model.DB.Where("scim_id = ?", created.ID).First(&stored).Error)
	assert.Equal(t, "alice@example.com", stored.Email)
	assert.Equal(t, common.UserStatusEnabled, stored.Status)
	assert.NotEqual(t, "alice@example.com", stored.Password)
	assert.True(t, strings.HasPrefix(stored.Password, "$2"))

	// Duplicate userName/email is rejected with SCIM conflict.
	rec = scimRequest(t, engine, http.MethodPost, "/scim/v2/Users", token, createBody)
	assert.Equal(t, http.StatusConflict, rec.Code)

	// Filter list by userName.
	rec = scimRequest(t, engine, http.MethodGet, `/scim/v2/Users?filter=userName%20eq%20%22alice%40example.com%22`, token, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var list struct {
		TotalResults int        `json:"totalResults"`
		Resources    []scimUser `json:"Resources"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	assert.Equal(t, 1, list.TotalResults)
	require.Len(t, list.Resources, 1)
	assert.Equal(t, created.ID, list.Resources[0].ID)

	// PATCH active=false disables the user via standard SCIM path.
	patchBody := `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[{"op":"replace","path":"active","value":false},{"op":"replace","path":"displayName","value":"Alice Chen"}]}`
	rec = scimRequest(t, engine, http.MethodPatch, "/scim/v2/Users/"+created.ID, token, patchBody)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, model.DB.First(&stored, stored.Id).Error)
	assert.Equal(t, common.UserStatusDisabled, stored.Status)
	assert.Equal(t, "Alice Chen", stored.DisplayName)
	assert.Greater(t, stored.AuthVersion, int64(0), "disable via PATCH must bump auth_version")

	// GET returns current active state.
	rec = scimRequest(t, engine, http.MethodGet, "/scim/v2/Users/"+created.ID, token, "")
	require.Equal(t, http.StatusOK, rec.Code)
	var fetched scimUser
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &fetched))
	require.NotNil(t, fetched.Active)
	assert.False(t, *fetched.Active)

	// PUT replaces profile and re-enables.
	replaceBody := `{"userName":"alice@example.com","displayName":"Alice Li","externalId":"ext-alice-2","emails":[{"value":"alice.li@example.com","primary":true}],"active":true}`
	rec = scimRequest(t, engine, http.MethodPut, "/scim/v2/Users/"+created.ID, token, replaceBody)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, model.DB.First(&stored, stored.Id).Error)
	assert.Equal(t, "Alice Li", stored.DisplayName)
	assert.Equal(t, "alice.li@example.com", stored.Email)
	assert.Equal(t, "ext-alice-2", stored.SamlId)
	assert.Equal(t, common.UserStatusEnabled, stored.Status)

	// Unsupported patch path is a 400 and does not mutate.
	rec = scimRequest(t, engine, http.MethodPatch, "/scim/v2/Users/"+created.ID, token, `{"Operations":[{"op":"replace","path":"unknownField","value":"x"}]}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	// DELETE removes the user and subsequent lookup is 404.
	rec = scimRequest(t, engine, http.MethodDelete, "/scim/v2/Users/"+created.ID, token, "")
	assert.Equal(t, http.StatusNoContent, rec.Code)
	rec = scimRequest(t, engine, http.MethodGet, "/scim/v2/Users/"+created.ID, token, "")
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestSCIMSecurityAndEdgeCases(t *testing.T) {
	engine, token := setupSCIMTest(t)

	// Bearer scheme is case-insensitive.
	req := httptest.NewRequest(http.MethodGet, "/scim/v2/Users", nil)
	req.Header.Set("Authorization", "bearer "+token)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	// Client supplied id is ignored; server always assigns the SCIM id.
	rec = scimRequest(t, engine, http.MethodPost, "/scim/v2/Users", token,
		`{"id":"42","userName":"noid@example.com","externalId":"ext-1","active":true}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var created scimUser
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	assert.NotEqual(t, "42", created.ID)
	assert.NotEmpty(t, created.ID)
	assert.NotContains(t, rec.Body.String(), `"emails"`, "empty email list must be omitted")

	// externalId maps to saml_id and must be unique.
	rec = scimRequest(t, engine, http.MethodPost, "/scim/v2/Users", token,
		`{"userName":"other@example.com","externalId":"ext-1","active":true}`)
	assert.Equal(t, http.StatusConflict, rec.Code)

	// Replacing with empty email/externalId clears both columns.
	rec = scimRequest(t, engine, http.MethodPost, "/scim/v2/Users", token,
		`{"userName":"clear@example.com","externalId":"ext-clear","emails":[{"value":"clear@example.com","primary":true}],"active":true}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var clearUser scimUser
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &clearUser))
	rec = scimRequest(t, engine, http.MethodPut, "/scim/v2/Users/"+clearUser.ID, token,
		`{"userName":"clear@example.com","active":true}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var stored model.User
	require.NoError(t, model.DB.Where("scim_id = ?", clearUser.ID).First(&stored).Error)
	assert.Equal(t, "", stored.Email)
	assert.Equal(t, "", stored.SamlId)

	// Root users cannot be changed or deleted through SCIM.
	root := model.User{Username: "scim-root", Role: common.RoleRootUser, Status: common.UserStatusEnabled, Password: "x"}
	require.NoError(t, model.DB.Create(&root).Error)
	rec = scimRequest(t, engine, http.MethodPatch, "/scim/v2/Users/"+strconv.Itoa(root.Id), token,
		`{"Operations":[{"op":"replace","path":"active","value":false}]}`)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	rec = scimRequest(t, engine, http.MethodDelete, "/scim/v2/Users/"+strconv.Itoa(root.Id), token, "")
	assert.Equal(t, http.StatusForbidden, rec.Code)
}
