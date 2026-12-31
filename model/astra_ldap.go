package model

import (
	"errors"
	"strings"

	"gorm.io/gorm"
)

// GetUserByLdapId 返回已绑定到指定 LDAP 条目 DN 的用户。
func GetUserByLdapId(ldapId string) (*User, error) {
	ldapId = strings.TrimSpace(ldapId)
	if ldapId == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var user User
	if err := DB.Where("ldap_id = ?", ldapId).First(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

// BindLDAPAuthIdentity 原子绑定用户与 LDAP 条目 DN；不会覆盖已绑定的其他目录身份。
func BindLDAPAuthIdentity(userId int, ldapId string) error {
	ldapId = strings.TrimSpace(ldapId)
	if userId <= 0 || ldapId == "" {
		return errors.New("invalid LDAP binding")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var existing User
		err := tx.Where("ldap_id = ?", ldapId).First(&existing).Error
		if err == nil && existing.Id != userId {
			return errors.New("该 LDAP 身份已绑定到其他账号")
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var user User
		if err := tx.First(&user, userId).Error; err != nil {
			return err
		}
		if user.LdapId != "" && user.LdapId != ldapId {
			return errors.New("该账号已绑定其他 LDAP 身份，请联系管理员解绑后再试")
		}
		if user.LdapId == ldapId {
			return nil
		}
		return tx.Model(&User{}).Where("id = ?", userId).Update("ldap_id", ldapId).Error
	})
}
