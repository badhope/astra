package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type organizationRequest struct {
	Name        string  `json:"name"`
	Slug        string  `json:"slug"`
	Description *string `json:"description"`
}

type organizationMemberRequest struct {
	UserId   int    `json:"user_id"`
	Identity string `json:"identity"`
	Role     string `json:"role"`
}

type organizationMemberUpdateRequest struct {
	Role string `json:"role"`
}

func orgError(c *gin.Context, status int, msg string) {
	c.JSON(status, gin.H{"success": false, "message": msg})
}

func orgCaller(c *gin.Context) (int, int) {
	return c.GetInt("id"), c.GetInt("role")
}

func orgOrgID(c *gin.Context) (int, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		orgError(c, http.StatusBadRequest, "invalid organization id")
		return 0, false
	}
	return id, true
}

// orgRequireAccess returns the caller's membership and enforces a minimum org role.
// Root users bypass membership requirements. Returns false after writing an error response.
func orgRequireAccess(c *gin.Context, orgID int, minRole string) (*model.OrganizationMember, bool) {
	userID, role := orgCaller(c)
	if userID <= 0 {
		orgError(c, http.StatusUnauthorized, "login required")
		return nil, false
	}
	if role >= common.RoleRootUser {
		return &model.OrganizationMember{OrganizationId: orgID, UserId: userID, Role: model.OrganizationRoleOwner}, true
	}
	member, err := model.GetOrganizationMembership(orgID, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			orgError(c, http.StatusForbidden, "not a member of this organization")
		} else {
			orgError(c, http.StatusInternalServerError, "failed to load organization membership")
		}
		return nil, false
	}
	if model.OrganizationRoleRank(member.Role) < model.OrganizationRoleRank(minRole) {
		orgError(c, http.StatusForbidden, "insufficient organization permissions")
		return nil, false
	}
	return member, true
}

func orgLoad(c *gin.Context, orgID int) (*model.Organization, bool) {
	var org model.Organization
	if err := model.DB.First(&org, orgID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			orgError(c, http.StatusNotFound, "organization not found")
		} else {
			orgError(c, http.StatusInternalServerError, "failed to load organization")
		}
		return nil, false
	}
	return &org, true
}

// ListOrganizations returns organizations the current user belongs to (root sees all).
func ListOrganizations(c *gin.Context) {
	userID, role := orgCaller(c)
	if userID <= 0 {
		orgError(c, http.StatusUnauthorized, "login required")
		return
	}
	var orgs []model.Organization
	query := model.DB.Model(&model.Organization{})
	if role < common.RoleRootUser {
		query = query.Joins("JOIN organization_members ON organization_members.organization_id = organizations.id AND organization_members.user_id = ?", userID)
	}
	if err := query.Order("organizations.id ASC").Find(&orgs).Error; err != nil {
		orgError(c, http.StatusInternalServerError, "failed to list organizations")
		return
	}
	common.ApiSuccess(c, gin.H{"organizations": orgs})
}

// CreateOrganization creates an organization and adds the caller as its first owner.
func CreateOrganization(c *gin.Context) {
	userID, _ := orgCaller(c)
	if userID <= 0 {
		orgError(c, http.StatusUnauthorized, "login required")
		return
	}
	var req organizationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		orgError(c, http.StatusBadRequest, "invalid request")
		return
	}
	description := ""
	if req.Description != nil {
		description = strings.TrimSpace(*req.Description)
	}
	org := &model.Organization{Name: req.Name, Slug: req.Slug, Description: description}
	if err := model.CreateOrganization(model.DB, org, userID); err != nil {
		if strings.Contains(err.Error(), "already exists") {
			orgError(c, http.StatusConflict, err.Error())
			return
		}
		orgError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": org})
}

// GetOrganization returns organization detail with member list.
func GetOrganization(c *gin.Context) {
	orgID, ok := orgOrgID(c)
	if !ok {
		return
	}
	if _, ok := orgRequireAccess(c, orgID, model.OrganizationRoleMember); !ok {
		return
	}
	org, ok := orgLoad(c, orgID)
	if !ok {
		return
	}
	var members []model.OrganizationMember
	if err := model.DB.Where("organization_id = ?", orgID).Order("id ASC").Find(&members).Error; err != nil {
		orgError(c, http.StatusInternalServerError, "failed to load members")
		return
	}
	common.ApiSuccess(c, gin.H{"organization": org, "members": members})
}

// UpdateOrganization updates name/description (admin or owner).
func UpdateOrganization(c *gin.Context) {
	orgID, ok := orgOrgID(c)
	if !ok {
		return
	}
	if _, ok := orgRequireAccess(c, orgID, model.OrganizationRoleAdmin); !ok {
		return
	}
	org, ok := orgLoad(c, orgID)
	if !ok {
		return
	}
	var req organizationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		orgError(c, http.StatusBadRequest, "invalid request")
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		if len([]rune(strings.TrimSpace(req.Name))) > 128 {
			orgError(c, http.StatusBadRequest, "organization name is too long")
			return
		}
		org.Name = strings.TrimSpace(req.Name)
	}
	if req.Description != nil {
		org.Description = strings.TrimSpace(*req.Description)
	}
	if req.Slug != "" {
		slug := model.NormalizeOrganizationSlug(req.Slug)
		if err := model.ValidateOrganizationInput(org.Name, slug); err != nil {
			orgError(c, http.StatusBadRequest, err.Error())
			return
		}
		var count int64
		if err := model.DB.Model(&model.Organization{}).Where("slug = ? AND id <> ?", slug, orgID).Count(&count).Error; err != nil {
			orgError(c, http.StatusInternalServerError, "failed to validate organization slug")
			return
		}
		if count > 0 {
			orgError(c, http.StatusConflict, "organization slug already exists")
			return
		}
		org.Slug = slug
	}
	org.UpdatedTime = common.GetTimestamp()
	if err := model.DB.Save(org).Error; err != nil {
		orgError(c, http.StatusInternalServerError, "failed to update organization")
		return
	}
	common.ApiSuccess(c, org)
}

// DeleteOrganization deletes an organization when no other owners remain? Only owner can delete.
func DeleteOrganization(c *gin.Context) {
	orgID, ok := orgOrgID(c)
	if !ok {
		return
	}
	if _, ok := orgRequireAccess(c, orgID, model.OrganizationRoleOwner); !ok {
		return
	}
	if _, ok := orgLoad(c, orgID); !ok {
		return
	}
	if err := model.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("organization_id = ?", orgID).Delete(&model.OrganizationMember{}).Error; err != nil {
			return err
		}
		return tx.Delete(&model.Organization{}, orgID).Error
	}); err != nil {
		orgError(c, http.StatusInternalServerError, "failed to delete organization")
		return
	}
	c.Status(http.StatusNoContent)
}

// ListOrganizationMembers lists members (member or higher).
func ListOrganizationMembers(c *gin.Context) {
	orgID, ok := orgOrgID(c)
	if !ok {
		return
	}
	if _, ok := orgRequireAccess(c, orgID, model.OrganizationRoleMember); !ok {
		return
	}
	if _, ok := orgLoad(c, orgID); !ok {
		return
	}
	var members []model.OrganizationMember
	if err := model.DB.Where("organization_id = ?", orgID).Order("id ASC").Find(&members).Error; err != nil {
		orgError(c, http.StatusInternalServerError, "failed to load members")
		return
	}
	common.ApiSuccess(c, gin.H{"members": members})
}

// AddOrganizationMember adds a user by id or username/email (admin or owner).
func AddOrganizationMember(c *gin.Context) {
	orgID, ok := orgOrgID(c)
	if !ok {
		return
	}
	caller, ok := orgRequireAccess(c, orgID, model.OrganizationRoleAdmin)
	if !ok {
		return
	}
	if _, ok := orgLoad(c, orgID); !ok {
		return
	}
	var req organizationMemberRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		orgError(c, http.StatusBadRequest, "invalid request")
		return
	}
	userID := req.UserId
	if userID <= 0 && strings.TrimSpace(req.Identity) != "" {
		resolved, err := model.FindUserIDByUsernameOrEmail(req.Identity)
		if err != nil {
			orgError(c, http.StatusNotFound, "user not found")
			return
		}
		userID = resolved
	}
	if userID <= 0 {
		orgError(c, http.StatusBadRequest, "user_id or identity is required")
		return
	}
	role := strings.TrimSpace(req.Role)
	if role == "" {
		role = model.OrganizationRoleMember
	}
	if !model.ValidOrganizationRole(role) || role == model.OrganizationRoleOwner {
		orgError(c, http.StatusBadRequest, "role must be admin or member")
		return
	}
	if caller.Role != model.OrganizationRoleOwner && role != model.OrganizationRoleMember {
		orgError(c, http.StatusForbidden, "only an owner can add admins")
		return
	}
	var user model.User
	if err := model.DB.Select("id").First(&user, userID).Error; err != nil {
		orgError(c, http.StatusNotFound, "user not found")
		return
	}
	var existing model.OrganizationMember
	if err := model.DB.Where("organization_id = ? AND user_id = ?", orgID, userID).First(&existing).Error; err == nil {
		orgError(c, http.StatusConflict, "user is already a member")
		return
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		orgError(c, http.StatusInternalServerError, "failed to check membership")
		return
	}
	now := common.GetTimestamp()
	member := &model.OrganizationMember{OrganizationId: orgID, UserId: userID, Role: role, CreatedTime: now, UpdatedTime: now}
	if err := model.DB.Create(member).Error; err != nil {
		orgError(c, http.StatusInternalServerError, "failed to add member")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": member})
}

// UpdateOrganizationMemberRole changes a member role; only owners can grant/revoke owner.
func UpdateOrganizationMemberRole(c *gin.Context) {
	orgID, ok := orgOrgID(c)
	if !ok {
		return
	}
	caller, ok := orgRequireAccess(c, orgID, model.OrganizationRoleAdmin)
	if !ok {
		return
	}
	targetID, err := strconv.Atoi(c.Param("user_id"))
	if err != nil || targetID <= 0 {
		orgError(c, http.StatusBadRequest, "invalid user id")
		return
	}
	var req organizationMemberUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil || !model.ValidOrganizationRole(strings.TrimSpace(req.Role)) {
		orgError(c, http.StatusBadRequest, "role must be owner, admin or member")
		return
	}
	role := strings.TrimSpace(req.Role)
	var target model.OrganizationMember
	if err := model.DB.Where("organization_id = ? AND user_id = ?", orgID, targetID).First(&target).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			orgError(c, http.StatusNotFound, "member not found")
		} else {
			orgError(c, http.StatusInternalServerError, "failed to load member")
		}
		return
	}
	if caller.Role != model.OrganizationRoleOwner {
		if role == model.OrganizationRoleOwner || role == model.OrganizationRoleAdmin || target.Role == model.OrganizationRoleOwner || target.Role == model.OrganizationRoleAdmin {
			orgError(c, http.StatusForbidden, "only an owner can manage owners/admins")
			return
		}
	}
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		if target.Role == model.OrganizationRoleOwner && role != model.OrganizationRoleOwner {
			owners, err := model.CountOrganizationOwners(tx, orgID)
			if err != nil {
				return err
			}
			if owners <= 1 {
				return errors.New("organization must keep at least one owner")
			}
		}
		return tx.Model(&model.OrganizationMember{}).Where("id = ?", target.Id).Updates(map[string]any{"role": role, "updated_time": common.GetTimestamp()}).Error
	})
	if err != nil {
		if strings.Contains(err.Error(), "at least one owner") {
			orgError(c, http.StatusConflict, err.Error())
			return
		}
		orgError(c, http.StatusInternalServerError, "failed to update member role")
		return
	}
	target.Role = role
	common.ApiSuccess(c, target)
}

// RemoveOrganizationMember removes a member; last owner cannot be removed.
func RemoveOrganizationMember(c *gin.Context) {
	orgID, ok := orgOrgID(c)
	if !ok {
		return
	}
	caller, ok := orgRequireAccess(c, orgID, model.OrganizationRoleMember)
	if !ok {
		return
	}
	targetID, err := strconv.Atoi(c.Param("user_id"))
	if err != nil || targetID <= 0 {
		orgError(c, http.StatusBadRequest, "invalid user id")
		return
	}
	var target model.OrganizationMember
	if err := model.DB.Where("organization_id = ? AND user_id = ?", orgID, targetID).First(&target).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			orgError(c, http.StatusNotFound, "member not found")
		} else {
			orgError(c, http.StatusInternalServerError, "failed to load member")
		}
		return
	}
	if caller.Role != model.OrganizationRoleOwner && caller.Role != model.OrganizationRoleAdmin {
		if caller.UserId != targetID || target.Role == model.OrganizationRoleOwner {
			orgError(c, http.StatusForbidden, "only owners/admins can remove members")
			return
		}
	} else if caller.Role == model.OrganizationRoleAdmin && (target.Role == model.OrganizationRoleOwner || target.Role == model.OrganizationRoleAdmin) && caller.UserId != targetID {
		orgError(c, http.StatusForbidden, "admins cannot remove owners or other admins")
		return
	}
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		if target.Role == model.OrganizationRoleOwner {
			owners, err := model.CountOrganizationOwners(tx, orgID)
			if err != nil {
				return err
			}
			if owners <= 1 {
				return errors.New("organization must keep at least one owner")
			}
		}
		return tx.Delete(&model.OrganizationMember{}, target.Id).Error
	})
	if err != nil {
		if strings.Contains(err.Error(), "at least one owner") {
			orgError(c, http.StatusConflict, err.Error())
			return
		}
		orgError(c, http.StatusInternalServerError, "failed to remove member")
		return
	}
	c.Status(http.StatusNoContent)
}

// AdminMergeUser merges one account into another (root only, intended for resolving duplicates).
func AdminMergeUser(c *gin.Context) {
	sourceID, err := strconv.Atoi(c.Param("id"))
	if err != nil || sourceID <= 0 {
		orgError(c, http.StatusBadRequest, "invalid source user id")
		return
	}
	var req struct {
		TargetUserId int    `json:"target_user_id"`
		Target       string `json:"target"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		orgError(c, http.StatusBadRequest, "invalid request")
		return
	}
	targetID := req.TargetUserId
	if targetID <= 0 && strings.TrimSpace(req.Target) != "" {
		resolved, err := model.FindUserIDByUsernameOrEmail(req.Target)
		if err != nil {
			orgError(c, http.StatusNotFound, "target user not found")
			return
		}
		targetID = resolved
	}
	if targetID <= 0 {
		orgError(c, http.StatusBadRequest, "target_user_id or target is required")
		return
	}
	actorID, _ := orgCaller(c)
	if err := model.MergeUserAccounts(sourceID, targetID, actorID); err != nil {
		if strings.Contains(err.Error(), "not found") {
			orgError(c, http.StatusNotFound, err.Error())
			return
		}
		if strings.Contains(err.Error(), "cannot") || strings.Contains(err.Error(), "both accounts") || strings.Contains(err.Error(), "must be distinct") {
			orgError(c, http.StatusConflict, err.Error())
			return
		}
		orgError(c, http.StatusBadRequest, err.Error())
		return
	}
	common.ApiSuccess(c, gin.H{"source_user_id": sourceID, "target_user_id": targetID, "merged": true})
}
