package model

import (
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/badhope/astra/common"
	"gorm.io/gorm"
)

const (
	OrganizationStatusEnabled  = 1
	OrganizationStatusDisabled = 2

	OrganizationRoleOwner  = "owner"
	OrganizationRoleAdmin  = "admin"
	OrganizationRoleMember = "member"
)

// Organization is a tenant boundary for multi-organization RBAC.
type Organization struct {
	Id          int    `json:"id" gorm:"primaryKey"`
	Name        string `json:"name" gorm:"size:128;not null"`
	Slug        string `json:"slug" gorm:"size:64;uniqueIndex;not null"`
	Description string `json:"description" gorm:"type:text"`
	Status      int    `json:"status" gorm:"default:1"`
	CreatedBy   int    `json:"created_by" gorm:"index"`
	CreatedTime int64  `json:"created_time"`
	UpdatedTime int64  `json:"updated_time"`
}

func (Organization) TableName() string { return "organizations" }

// OrganizationMember binds a user to an organization with owner/admin/member role.
type OrganizationMember struct {
	Id             int    `json:"id" gorm:"primaryKey"`
	OrganizationId int    `json:"organization_id" gorm:"not null;uniqueIndex:idx_org_member_user;index"`
	UserId         int    `json:"user_id" gorm:"not null;uniqueIndex:idx_org_member_user;index"`
	Role           string `json:"role" gorm:"size:16;not null;default:member"`
	CreatedTime    int64  `json:"created_time"`
	UpdatedTime    int64  `json:"updated_time"`
}

func (OrganizationMember) TableName() string { return "organization_members" }

var organizationSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$`)

func ValidOrganizationRole(role string) bool {
	switch role {
	case OrganizationRoleOwner, OrganizationRoleAdmin, OrganizationRoleMember:
		return true
	default:
		return false
	}
}

func OrganizationRoleRank(role string) int {
	switch role {
	case OrganizationRoleOwner:
		return 3
	case OrganizationRoleAdmin:
		return 2
	case OrganizationRoleMember:
		return 1
	default:
		return 0
	}
}

func NormalizeOrganizationSlug(slug string) string {
	return strings.ToLower(strings.Trim(strings.TrimSpace(slug), "-"))
}

func ValidateOrganizationInput(name, slug string) error {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 128 {
		return errors.New("organization name is required and must be at most 128 characters")
	}
	slug = NormalizeOrganizationSlug(slug)
	if !organizationSlugPattern.MatchString(slug) {
		return errors.New("organization slug must be 3-64 lowercase letters, digits or hyphens")
	}
	return nil
}

func CreateOrganization(tx *gorm.DB, org *Organization, ownerID int) error {
	if tx == nil {
		tx = DB
	}
	if err := ValidateOrganizationInput(org.Name, org.Slug); err != nil {
		return err
	}
	org.Id = 0
	org.Name = strings.TrimSpace(org.Name)
	org.Slug = NormalizeOrganizationSlug(org.Slug)
	org.Status = OrganizationStatusEnabled
	org.CreatedBy = ownerID
	now := time.Now().Unix()
	org.CreatedTime, org.UpdatedTime = now, now
	return tx.Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&Organization{}).Where("slug = ?", org.Slug).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return errors.New("organization slug already exists")
		}
		if err := tx.Create(org).Error; err != nil {
			return err
		}
		member := &OrganizationMember{
			OrganizationId: org.Id,
			UserId:         ownerID,
			Role:           OrganizationRoleOwner,
			CreatedTime:    now,
			UpdatedTime:    now,
		}
		return tx.Create(member).Error
	})
}

func GetOrganizationMembership(orgID, userID int) (*OrganizationMember, error) {
	var member OrganizationMember
	if err := DB.Where("organization_id = ? AND user_id = ?", orgID, userID).First(&member).Error; err != nil {
		return nil, err
	}
	return &member, nil
}

func CountOrganizationOwners(tx *gorm.DB, orgID int) (int64, error) {
	var count int64
	err := tx.Model(&OrganizationMember{}).Where("organization_id = ? AND role = ?", orgID, OrganizationRoleOwner).Count(&count).Error
	return count, err
}

func IsRootUser(userID int) bool {
	if userID <= 0 {
		return false
	}
	var user User
	if err := DB.Select("id", "role").First(&user, userID).Error; err != nil {
		return false
	}
	return user.Role >= common.RoleRootUser
}
