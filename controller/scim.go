package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	scimUserSchema  = "urn:ietf:params:scim:schemas:core:2.0:User"
	scimListSchema  = "urn:ietf:params:scim:api:messages:2.0:ListResponse"
	scimErrorSchema = "urn:ietf:params:scim:api:messages:2.0:Error"
	scimContentType = "application/scim+json"
	scimPatchSchema = "urn:ietf:params:scim:api:messages:2.0:PatchOp"
)

type scimName struct {
	Formatted  string `json:"formatted,omitempty"`
	GivenName  string `json:"givenName,omitempty"`
	FamilyName string `json:"familyName,omitempty"`
}

type scimEmail struct {
	Value   string `json:"value"`
	Type    string `json:"type,omitempty"`
	Primary bool   `json:"primary,omitempty"`
}

type scimRole struct {
	Value   string `json:"value"`
	Display string `json:"display,omitempty"`
	Primary bool   `json:"primary,omitempty"`
}

type scimMeta struct {
	ResourceType string `json:"resourceType"`
	Created      string `json:"created,omitempty"`
	LastModified string `json:"lastModified,omitempty"`
	Location     string `json:"location,omitempty"`
}

type scimUser struct {
	Schemas     []string    `json:"schemas,omitempty"`
	ID          string      `json:"id,omitempty"`
	ExternalID  string      `json:"externalId,omitempty"`
	UserName    string      `json:"userName"`
	DisplayName string      `json:"displayName,omitempty"`
	Name        *scimName   `json:"name,omitempty"`
	Emails      []scimEmail `json:"emails,omitempty"`
	Active      *bool       `json:"active,omitempty"`
	Roles       []scimRole  `json:"roles,omitempty"`
	Meta        *scimMeta   `json:"meta,omitempty"`
}

type scimPatchOperation struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	Value any    `json:"value"`
}

type scimPatchRequest struct {
	Schemas    []string             `json:"schemas"`
	Operations []scimPatchOperation `json:"operations"`
}

func scimError(c *gin.Context, status int, detail string) {
	c.JSON(status, gin.H{"schemas": []string{scimErrorSchema}, "status": strconv.Itoa(status), "detail": detail})
}

func scimUserID(user *model.User) string {
	if strings.TrimSpace(user.ScimId) != "" {
		return user.ScimId
	}
	return strconv.Itoa(user.Id)
}

func scimUserResponse(c *gin.Context, user *model.User) scimUser {
	active := user.Status == common.UserStatusEnabled
	email := strings.TrimSpace(user.Email)
	display := strings.TrimSpace(user.DisplayName)
	if display == "" {
		display = user.Username
	}
	resp := scimUser{
		Schemas:     []string{scimUserSchema},
		ID:          scimUserID(user),
		UserName:    user.Username,
		DisplayName: display,
		Active:      &active,
		Roles:       []scimRole{{Value: scimRoleValue(user.Role), Display: scimRoleDisplay(user.Role), Primary: true}},
		Meta: &scimMeta{
			ResourceType: "User",
			Created:      scimTime(user.CreatedAt),
			LastModified: scimTime(user.LastLoginAt),
			Location:     fmt.Sprintf("%s/scim/v2/Users/%s", absoluteSCIMBase(c), scimUserID(user)),
		},
	}
	if email != "" {
		resp.Emails = []scimEmail{{Value: email, Type: "work", Primary: true}}
	}
	if user.SamlId != "" {
		resp.ExternalID = user.SamlId
	}
	return resp
}

func scimTime(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.Unix(ts, 0).UTC().Format(time.RFC3339)
}

func absoluteSCIMBase(c *gin.Context) string {
	if c.Request == nil {
		return ""
	}
	scheme := "https"
	if c.Request.TLS == nil && strings.HasPrefix(c.Request.Host, "127.0.0.1") {
		scheme = "http"
	}
	return scheme + "://" + c.Request.Host
}

func scimRoleValue(role int) string {
	if role >= common.RoleAdminUser {
		return "admin"
	}
	return "user"
}

func scimRoleDisplay(role int) string {
	if role >= common.RoleAdminUser {
		return "Administrator"
	}
	return "User"
}

func scimPrimaryEmail(payload scimUser) string {
	for _, email := range payload.Emails {
		if email.Primary && strings.TrimSpace(email.Value) != "" {
			return strings.TrimSpace(email.Value)
		}
	}
	for _, email := range payload.Emails {
		if strings.TrimSpace(email.Value) != "" {
			return strings.TrimSpace(email.Value)
		}
	}
	return ""
}

func scimDisplayName(payload scimUser) string {
	if strings.TrimSpace(payload.DisplayName) != "" {
		return strings.TrimSpace(payload.DisplayName)
	}
	if payload.Name != nil {
		full := strings.TrimSpace(payload.Name.Formatted)
		if full == "" {
			full = strings.TrimSpace(payload.Name.GivenName + " " + payload.Name.FamilyName)
		}
		if full != "" {
			return full
		}
	}
	userName := strings.TrimSpace(payload.UserName)
	if at := strings.Index(userName, "@"); at > 0 {
		return userName[:at]
	}
	return userName
}

// SCIMServiceProviderConfig publishes the supported subset of RFC 7643/7644.
func SCIMServiceProviderConfig(c *gin.Context) {
	c.Header("Content-Type", scimContentType)
	c.JSON(http.StatusOK, gin.H{
		"schemas":        []string{"urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"},
		"patch":          gin.H{"supported": true},
		"bulk":           gin.H{"supported": false, "maxOperations": 0, "maxPayloadSize": 0},
		"filter":         gin.H{"supported": true, "maxResults": 200},
		"changePassword": gin.H{"supported": false},
		"sort":           gin.H{"supported": false},
		"etag":           gin.H{"supported": false},
		"authenticationSchemes": []gin.H{{
			"type":        "oauthbearertoken",
			"name":        "OAuth Bearer Token",
			"description": "Authentication scheme using the OAuth Bearer Token Standard",
			"primary":     true,
		}},
		"meta": gin.H{"resourceType": "ServiceProviderConfig", "location": absoluteSCIMBase(c) + "/scim/v2/ServiceProviderConfig"},
	})
}

func parseSCIMFilter(filter string) (field, value string, ok bool) {
	parts := strings.SplitN(strings.TrimSpace(filter), " ", 3)
	if len(parts) != 3 || !strings.EqualFold(parts[1], "eq") {
		return "", "", false
	}
	field = strings.ToLower(strings.TrimSpace(parts[0]))
	value = strings.TrimSpace(parts[2])
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		value = strings.ReplaceAll(value[1:len(value)-1], `\"`, `"`)
	}
	return field, value, value != ""
}

// SCIMListUsers implements GET /scim/v2/Users with startIndex/count/filter.
func SCIMListUsers(c *gin.Context) {
	query := model.DB.Model(&model.User{})
	if filter := strings.TrimSpace(c.Query("filter")); filter != "" {
		field, value, ok := parseSCIMFilter(filter)
		if !ok {
			scimError(c, http.StatusBadRequest, "unsupported filter expression")
			return
		}
		switch field {
		case "username":
			query = query.Where("username = ?", value)
		case "emails.value", "email":
			query = query.Where("email = ?", value)
		case "externalid":
			query = query.Where("saml_id = ?", value)
		case "id":
			if id, err := strconv.Atoi(value); err == nil {
				query = query.Where("id = ?", id)
			} else {
				query = query.Where("scim_id = ?", value)
			}
		case "active":
			if strings.EqualFold(value, "true") {
				query = query.Where("status = ?", common.UserStatusEnabled)
			} else {
				query = query.Where("status <> ?", common.UserStatusEnabled)
			}
		default:
			scimError(c, http.StatusBadRequest, "unsupported filter attribute")
			return
		}
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		scimError(c, http.StatusInternalServerError, "failed to count users")
		return
	}
	startIndex := 1
	if raw := strings.TrimSpace(c.Query("startIndex")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			startIndex = parsed
		}
	}
	count := 100
	if raw := strings.TrimSpace(c.Query("count")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
			count = parsed
		}
	}
	if count > 200 {
		count = 200
	}
	var users []model.User
	if count > 0 {
		if err := query.Order("id ASC").Offset(startIndex - 1).Limit(count).Find(&users).Error; err != nil {
			scimError(c, http.StatusInternalServerError, "failed to list users")
			return
		}
	}
	resources := make([]scimUser, 0, len(users))
	for i := range users {
		resources = append(resources, scimUserResponse(c, &users[i]))
	}
	c.JSON(http.StatusOK, gin.H{
		"schemas":      []string{scimListSchema},
		"totalResults": total,
		"startIndex":   startIndex,
		"itemsPerPage": len(resources),
		"Resources":    resources,
	})
}

func findSCIMUser(id string) (*model.User, error) {
	var user model.User
	query := model.DB.Where("scim_id = ?", id)
	if numeric, err := strconv.Atoi(id); err == nil {
		query = query.Or("id = ?", numeric)
	}
	err := query.First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// SCIMGetUser implements GET /scim/v2/Users/:id.
func SCIMGetUser(c *gin.Context) {
	user, err := findSCIMUser(c.Param("id"))
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			scimError(c, http.StatusNotFound, "user not found")
			return
		}
		scimError(c, http.StatusInternalServerError, "failed to load user")
		return
	}
	c.JSON(http.StatusOK, scimUserResponse(c, user))
}

func scimConflict(query string, value string, excludeUserID int) (bool, error) {
	if strings.TrimSpace(value) == "" {
		return false, nil
	}
	var count int64
	q := model.DB.Model(&model.User{}).Where(query+" = ?", value)
	if excludeUserID > 0 {
		q = q.Where("id <> ?", excludeUserID)
	}
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func scimHasConflict(username, email, externalID string, excludeUserID int) (bool, error) {
	for _, check := range []struct {
		column string
		value  string
	}{
		{"username", username},
		{"email", email},
		{"saml_id", externalID},
	} {
		conflict, err := scimConflict(check.column, check.value, excludeUserID)
		if err != nil {
			return false, err
		}
		if conflict {
			return true, nil
		}
	}
	return false, nil
}

// scimPersistUser writes the SCIM-managed columns explicitly so that empty
// values clear fields, and bumps auth_version when status changes so existing
// browser sessions and cached authentication become invalid immediately.
func scimPersistUser(user *model.User, statusChanged bool) error {
	updates := map[string]any{
		"username":     user.Username,
		"display_name": user.DisplayName,
		"email":        user.Email,
		"saml_id":      user.SamlId,
		"status":       user.Status,
	}
	err := model.DB.Transaction(func(tx *gorm.DB) error {
		if statusChanged {
			next, err := model.IncrementUserAuthVersionWithTx(tx, user.Id)
			if err != nil {
				return err
			}
			user.AuthVersion = next
			updates["auth_version"] = next
		}
		return tx.Model(&model.User{}).Where("id = ?", user.Id).Updates(updates).Error
	})
	if err != nil {
		return err
	}
	if err := model.PublishUserAuthCache(user.Id); err != nil {
		common.SysError(common.LogText("[SCIM] refresh auth cache failed: %s", err.Error()))
	}
	if statusChanged && model.DB.Migrator().HasTable(&model.UserSession{}) {
		if _, err := model.RevokeAllUserSessions(user.Id, "scim_user_status_changed"); err != nil {
			common.SysError(common.LogText("[SCIM] revoke user sessions failed: %s", err.Error()))
		}
	}
	return nil
}

// SCIMCreateUser implements POST /scim/v2/Users.
func SCIMCreateUser(c *gin.Context) {
	var payload scimUser
	if err := c.ShouldBindJSON(&payload); err != nil {
		scimError(c, http.StatusBadRequest, "invalid SCIM user payload")
		return
	}
	username := strings.TrimSpace(payload.UserName)
	if username == "" {
		scimError(c, http.StatusBadRequest, "userName is required")
		return
	}
	email := scimPrimaryEmail(payload)
	externalID := strings.TrimSpace(payload.ExternalID)
	conflict, err := scimHasConflict(username, email, externalID, 0)
	if err != nil {
		scimError(c, http.StatusInternalServerError, "failed to validate user")
		return
	}
	if conflict {
		scimError(c, http.StatusConflict, "userName, email or externalId already exists")
		return
	}
	passwordHash, err := common.Password2Hash(common.GetUUID())
	if err != nil {
		scimError(c, http.StatusInternalServerError, "failed to initialize user")
		return
	}
	status := common.UserStatusEnabled
	if payload.Active != nil && !*payload.Active {
		status = common.UserStatusDisabled
	}
	// RFC 7643: id is assigned by the service provider and is immutable.
	scimID := common.GetUUID()
	user := &model.User{
		Username:    username,
		Password:    passwordHash,
		DisplayName: scimDisplayName(payload),
		Email:       email,
		Role:        common.RoleCommonUser,
		Status:      status,
		Group:       "default",
		AffCode:     "scim-" + common.GetUUID()[:8],
		ScimId:      scimID,
		SamlId:      externalID,
		AuthVersion: 1,
	}
	if err := model.DB.Create(user).Error; err != nil {
		scimError(c, http.StatusInternalServerError, "failed to create user")
		return
	}
	c.Header("Location", fmt.Sprintf("%s/scim/v2/Users/%s", absoluteSCIMBase(c), scimUserID(user)))
	c.JSON(http.StatusCreated, scimUserResponse(c, user))
}

func scimApplyPatch(user *model.User, op scimPatchOperation) (bool, string) {
	action := strings.ToLower(strings.TrimSpace(op.Op))
	if action == "remove" {
		action = "replace"
	}
	if action != "add" && action != "replace" {
		return false, "unsupported patch op: " + op.Op
	}
	path := strings.ToLower(strings.TrimSpace(op.Path))
	switch path {
	case "active":
		active, ok := op.Value.(bool)
		if !ok {
			return false, "active must be a boolean"
		}
		if active {
			user.Status = common.UserStatusEnabled
		} else {
			user.Status = common.UserStatusDisabled
		}
	case "displayname":
		value, ok := op.Value.(string)
		if !ok {
			return false, "displayName must be a string"
		}
		user.DisplayName = strings.TrimSpace(value)
	case "username":
		value, ok := op.Value.(string)
		if !ok || strings.TrimSpace(value) == "" {
			return false, "userName must be a non-empty string"
		}
		user.Username = strings.TrimSpace(value)
	case "externalid":
		value, ok := op.Value.(string)
		if !ok {
			return false, "externalId must be a string"
		}
		user.SamlId = strings.TrimSpace(value)
	case "name.givenname", "name.familyname":
		// Astra stores one display name; fold structured name parts into it.
		value := strings.TrimSpace(fmt.Sprint(op.Value))
		if value != "" {
			if user.DisplayName == "" {
				user.DisplayName = value
			} else if !strings.Contains(user.DisplayName, value) {
				user.DisplayName = strings.TrimSpace(value + " " + user.DisplayName)
			}
		}
	case "emails", "emails[primary eq true].value", "emails[type eq \"work\"].value":
		switch value := op.Value.(type) {
		case string:
			user.Email = strings.TrimSpace(value)
		case []any:
			emails := make([]scimEmail, 0, len(value))
			buf, _ := json.Marshal(value)
			if err := json.Unmarshal(buf, &emails); err != nil {
				return false, "invalid emails value"
			}
			user.Email = scimPrimaryEmail(scimUser{Emails: emails})
		default:
			return false, "invalid emails value"
		}
	case "":
		obj, ok := op.Value.(map[string]any)
		if !ok {
			return false, "patch value must be an object"
		}
		if active, exists := obj["active"].(bool); exists {
			if active {
				user.Status = common.UserStatusEnabled
			} else {
				user.Status = common.UserStatusDisabled
			}
		}
		if displayName, exists := obj["displayName"].(string); exists {
			user.DisplayName = displayName
		}
		if email, exists := obj["email"].(string); exists {
			user.Email = email
		}
		if userName, exists := obj["userName"].(string); exists && strings.TrimSpace(userName) != "" {
			user.Username = strings.TrimSpace(userName)
		}
	default:
		return false, "unsupported patch path: " + op.Path
	}
	return true, ""
}

// SCIMPatchUser implements PATCH /scim/v2/Users/:id.
func SCIMPatchUser(c *gin.Context) {
	user, err := findSCIMUser(c.Param("id"))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			scimError(c, http.StatusNotFound, "user not found")
			return
		}
		scimError(c, http.StatusInternalServerError, "failed to load user")
		return
	}
	if user.Role >= common.RoleRootUser {
		scimError(c, http.StatusForbidden, "root users cannot be managed through SCIM")
		return
	}
	originalStatus := user.Status
	var request scimPatchRequest
	if err := c.ShouldBindJSON(&request); err != nil || len(request.Operations) == 0 {
		scimError(c, http.StatusBadRequest, "operations are required")
		return
	}
	for _, op := range request.Operations {
		ok, detail := scimApplyPatch(user, op)
		if !ok {
			scimError(c, http.StatusBadRequest, detail)
			return
		}
	}
	if strings.TrimSpace(user.Username) == "" {
		scimError(c, http.StatusBadRequest, "userName cannot be empty")
		return
	}
	conflict, err := scimHasConflict(user.Username, user.Email, user.SamlId, user.Id)
	if err != nil {
		scimError(c, http.StatusInternalServerError, "failed to validate user")
		return
	}
	if conflict {
		scimError(c, http.StatusConflict, "userName, email or externalId already exists")
		return
	}
	if err := scimPersistUser(user, user.Status != originalStatus); err != nil {
		scimError(c, http.StatusInternalServerError, "failed to update user")
		return
	}
	c.JSON(http.StatusOK, scimUserResponse(c, user))
}

// SCIMReplaceUser implements PUT /scim/v2/Users/:id.
func SCIMReplaceUser(c *gin.Context) {
	user, err := findSCIMUser(c.Param("id"))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			scimError(c, http.StatusNotFound, "user not found")
			return
		}
		scimError(c, http.StatusInternalServerError, "failed to load user")
		return
	}
	if user.Role >= common.RoleRootUser {
		scimError(c, http.StatusForbidden, "root users cannot be managed through SCIM")
		return
	}
	originalStatus := user.Status
	var payload scimUser
	if err := c.ShouldBindJSON(&payload); err != nil {
		scimError(c, http.StatusBadRequest, "invalid SCIM user payload")
		return
	}
	username := strings.TrimSpace(payload.UserName)
	if username == "" {
		scimError(c, http.StatusBadRequest, "userName is required")
		return
	}
	email := scimPrimaryEmail(payload)
	externalID := strings.TrimSpace(payload.ExternalID)
	conflict, err := scimHasConflict(username, email, externalID, user.Id)
	if err != nil {
		scimError(c, http.StatusInternalServerError, "failed to validate user")
		return
	}
	if conflict {
		scimError(c, http.StatusConflict, "userName, email or externalId already exists")
		return
	}
	user.Username = username
	user.Email = email
	user.DisplayName = scimDisplayName(payload)
	user.SamlId = externalID
	if payload.Active != nil {
		if *payload.Active {
			user.Status = common.UserStatusEnabled
		} else {
			user.Status = common.UserStatusDisabled
		}
	}
	if err := scimPersistUser(user, user.Status != originalStatus); err != nil {
		scimError(c, http.StatusInternalServerError, "failed to update user")
		return
	}
	c.JSON(http.StatusOK, scimUserResponse(c, user))
}

// SCIMDeleteUser implements DELETE /scim/v2/Users/:id.
func SCIMDeleteUser(c *gin.Context) {
	user, err := findSCIMUser(c.Param("id"))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			scimError(c, http.StatusNotFound, "user not found")
			return
		}
		scimError(c, http.StatusInternalServerError, "failed to load user")
		return
	}
	if user.Role >= common.RoleRootUser {
		scimError(c, http.StatusForbidden, "root users cannot be managed through SCIM")
		return
	}
	if _, err := user.Delete(); err != nil {
		scimError(c, http.StatusInternalServerError, "failed to delete user")
		return
	}
	c.Status(http.StatusNoContent)
}
