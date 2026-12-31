package model

import (
	"errors"
	"fmt"
	"strings"

	"github.com/badhope/astra/common"
	"gorm.io/gorm"
)

// MergeUserAccounts transfers account assets from source into target and soft-deletes source.
// It refuses merges that could silently drop a security credential or privileged role.
func MergeUserAccounts(sourceID, targetID int, actorID int) error {
	if sourceID <= 0 || targetID <= 0 || sourceID == targetID {
		return errors.New("source and target users must be distinct")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var source, target User
		if err := tx.First(&source, sourceID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("source user not found")
			}
			return err
		}
		if err := tx.First(&target, targetID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("target user not found")
			}
			return err
		}
		if source.Role >= common.RoleRootUser || target.Role >= common.RoleRootUser {
			return errors.New("root users cannot be merged")
		}
		if target.Status != common.UserStatusEnabled {
			return errors.New("target account is disabled")
		}
		if sourceID == actorID {
			return errors.New("cannot merge the acting account into another account")
		}

		// Security credentials: never silently discard an existing credential.
		if source.LdapId != "" && target.LdapId != "" && source.LdapId != target.LdapId {
			return errors.New("both accounts are bound to different LDAP identities")
		}
		if source.SamlId != "" && target.SamlId != "" && source.SamlId != target.SamlId {
			return errors.New("both accounts are bound to different SAML identities")
		}
		if source.ScimId != "" && target.ScimId != "" && source.ScimId != target.ScimId {
			return errors.New("both accounts are bound to different SCIM identities")
		}
		var sourcePasskeys, targetPasskeys int64
		if err := tx.Model(&PasskeyCredential{}).Where("user_id = ?", sourceID).Count(&sourcePasskeys).Error; err != nil {
			return err
		}
		if err := tx.Model(&PasskeyCredential{}).Where("user_id = ?", targetID).Count(&targetPasskeys).Error; err != nil {
			return err
		}
		if sourcePasskeys > 0 && targetPasskeys > 0 {
			return errors.New("both accounts have passkeys; remove one before merging")
		}
		var sourceTwoFA, targetTwoFA int64
		if err := tx.Model(&TwoFA{}).Where("user_id = ?", sourceID).Count(&sourceTwoFA).Error; err != nil {
			return err
		}
		if err := tx.Model(&TwoFA{}).Where("user_id = ?", targetID).Count(&targetTwoFA).Error; err != nil {
			return err
		}
		if sourceTwoFA > 0 && targetTwoFA > 0 {
			return errors.New("both accounts have two-factor authentication; disable one before merging")
		}

		// OAuth bindings: merge only when provider sets do not conflict.
		var sourceBindings, targetBindings []UserOAuthBinding
		if err := tx.Where("user_id = ?", sourceID).Find(&sourceBindings).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", targetID).Find(&targetBindings).Error; err != nil {
			return err
		}
		targetProviders := map[int]bool{}
		for _, binding := range targetBindings {
			targetProviders[binding.ProviderId] = true
		}
		for _, binding := range sourceBindings {
			if targetProviders[binding.ProviderId] {
				return fmt.Errorf("both accounts are bound to OAuth provider %d", binding.ProviderId)
			}
		}
		if len(sourceBindings) > 0 {
			if err := tx.Model(&UserOAuthBinding{}).Where("user_id = ?", sourceID).Update("user_id", targetID).Error; err != nil {
				return err
			}
		}

		// Identity fields not present on target.
		updates := map[string]any{}
		if target.LdapId == "" && source.LdapId != "" {
			updates["ldap_id"] = source.LdapId
		}
		if target.SamlId == "" && source.SamlId != "" {
			updates["saml_id"] = source.SamlId
		}
		if target.ScimId == "" && source.ScimId != "" {
			updates["scim_id"] = source.ScimId
		}
		if source.Role > target.Role {
			updates["role"] = source.Role
		}
		if target.Email == "" && source.Email != "" {
			updates["email"] = source.Email
		}
		// Source balances are summed into target so purchased quota is not lost.
		if source.Quota != 0 || source.UsedQuota != 0 {
			if err := tx.Model(&User{}).Where("id = ?", targetID).UpdateColumns(map[string]any{
				"quota":      gorm.Expr("quota + ?", source.Quota),
				"used_quota": gorm.Expr("used_quota + ?", source.UsedQuota),
			}).Error; err != nil {
				return err
			}
		}
		if len(updates) > 0 {
			if err := tx.Model(&User{}).Where("id = ?", targetID).Updates(updates).Error; err != nil {
				return err
			}
		}

		// Asset tables owned by the user.
		for _, table := range []string{"tokens", "user_access_tokens"} {
			if tx.Migrator().HasTable(table) && tx.Migrator().HasColumn(table, "user_id") {
				if err := tx.Table(table).Where("user_id = ?", sourceID).Update("user_id", targetID).Error; err != nil {
					return err
				}
			}
		}
		if sourcePasskeys > 0 {
			if err := tx.Model(&PasskeyCredential{}).Where("user_id = ?", sourceID).Update("user_id", targetID).Error; err != nil {
				return err
			}
		}
		if sourceTwoFA > 0 {
			if err := tx.Model(&TwoFA{}).Where("user_id = ?", sourceID).Update("user_id", targetID).Error; err != nil {
				return err
			}
			if tx.Migrator().HasTable("two_fa_backup_codes") {
				if err := tx.Table("two_fa_backup_codes").Where("user_id = ?", sourceID).Update("user_id", targetID).Error; err != nil {
					return err
				}
			}
		}
		// Organization memberships: combine when both are members, otherwise transfer.
		if tx.Migrator().HasTable("organization_members") {
			var memberships []OrganizationMember
			if err := tx.Where("user_id = ?", sourceID).Find(&memberships).Error; err != nil {
				return err
			}
			for _, membership := range memberships {
				var existing OrganizationMember
				err := tx.Where("organization_id = ? AND user_id = ?", membership.OrganizationId, targetID).First(&existing).Error
				if err == nil {
					if OrganizationRoleRank(membership.Role) > OrganizationRoleRank(existing.Role) {
						if err := tx.Model(&OrganizationMember{}).Where("id = ?", existing.Id).Update("role", membership.Role).Error; err != nil {
							return err
						}
					}
					if err := tx.Delete(&OrganizationMember{}, membership.Id).Error; err != nil {
						return err
					}
				} else if errors.Is(err, gorm.ErrRecordNotFound) {
					if err := tx.Model(&OrganizationMember{}).Where("id = ?", membership.Id).Update("user_id", targetID).Error; err != nil {
						return err
					}
				} else {
					return err
				}
			}
		}
		// Sessions of the merged source are revoked; target keeps its own sessions.
		if tx.Migrator().HasTable("user_sessions") {
			if err := tx.Where("user_id = ?", sourceID).Delete(&UserSession{}).Error; err != nil {
				return err
			}
		}
		// External identity claims attached to source.
		if tx.Migrator().HasTable("external_identity_claims") {
			var claims []ExternalIdentityClaim
			if err := tx.Where("user_id = ?", sourceID).Find(&claims).Error; err != nil {
				return err
			}
			for _, claim := range claims {
				var existing ExternalIdentityClaim
				err := tx.Where("user_id = ? AND provider = ?", targetID, claim.Provider).First(&existing).Error
				if err == nil {
					return fmt.Errorf("both accounts have external identity claims for provider %s", claim.Provider)
				} else if !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
				if err := tx.Model(&ExternalIdentityClaim{}).Where("id = ?", claim.Id).Update("user_id", targetID).Error; err != nil {
					return err
				}
			}
		}
		if err := tx.Delete(&User{}, sourceID).Error; err != nil {
			return err
		}
		return nil
	})
}

// MergeUserAccountsForUsername is a convenience wrapper for callers that have usernames.
func FindUserIDByUsernameOrEmail(identity string) (int, error) {
	identity = strings.TrimSpace(identity)
	if identity == "" {
		return 0, errors.New("user identity is required")
	}
	var user User
	err := DB.Where("username = ? OR LOWER(email) = ?", identity, strings.ToLower(identity)).First(&user).Error
	if err != nil {
		return 0, err
	}
	return user.Id, nil
}
