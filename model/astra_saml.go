package model

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

const (
	optionSAMLSPSigningKey  = "astra.saml.sp.signing_key"
	optionSAMLSPSigningCert = "astra.saml.sp.signing_cert"
)

var samlSPKeyMu sync.Mutex

// GetOrCreateSAMLSPSigningKey 返回用于签发 SAML AuthnRequest 的 SP 密钥与自签证书 DER。
// 私钥用 Token 级 AES-GCM 加密后存入 options 表；证书明文存储供元数据与管理员下载。
func GetOrCreateSAMLSPSigningKey() (*rsa.PrivateKey, []byte, error) {
	samlSPKeyMu.Lock()
	defer samlSPKeyMu.Unlock()

	var keyOpt, certOpt Option
	keyErr := DB.First(&keyOpt, "`key` = ?", optionSAMLSPSigningKey).Error
	certErr := DB.First(&certOpt, "`key` = ?", optionSAMLSPSigningCert).Error
	if keyErr != nil && !errors.Is(keyErr, gorm.ErrRecordNotFound) {
		return nil, nil, keyErr
	}
	if certErr != nil && !errors.Is(certErr, gorm.ErrRecordNotFound) {
		return nil, nil, certErr
	}
	if keyErr == nil && certErr == nil && strings.TrimSpace(keyOpt.Value) != "" && strings.TrimSpace(certOpt.Value) != "" {
		priv, certDER, err := parseSAMLSPSigningMaterial(keyOpt.Value, certOpt.Value)
		if err == nil && samlSPKeyUsable(priv, certDER) {
			return priv, certDER, nil
		}
	}

	priv, certPEM, certDER, err := generateSAMLSPSigningMaterial()
	if err != nil {
		return nil, nil, err
	}
	encKey, err := encryptTokenKey(string(certPEM.Key))
	if err != nil {
		return nil, nil, fmt.Errorf("encrypt SAML SP key: %w", err)
	}
	err = DB.Transaction(func(tx *gorm.DB) error {
		for key, value := range map[string]string{
			optionSAMLSPSigningKey:  encKey,
			optionSAMLSPSigningCert: string(certPEM.Cert),
		} {
			var opt Option
			if err := tx.FirstOrCreate(&opt, Option{Key: key}).Error; err != nil {
				return err
			}
			opt.Value = value
			if err := tx.Save(&opt).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return priv, certDER, nil
}

// GetSAMLSPSigningCertificatePEM 返回当前 SP 签名证书 PEM（不存在时自动生成）。
func GetSAMLSPSigningCertificatePEM() (string, error) {
	_, certDER, err := GetOrCreateSAMLSPSigningKey()
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})), nil
}

func parseSAMLSPSigningMaterial(encKey, certPEMText string) (*rsa.PrivateKey, []byte, error) {
	plain, err := decryptTokenKey(strings.TrimSpace(encKey))
	if err != nil {
		return nil, nil, err
	}
	block, _ := pem.Decode([]byte(plain))
	if block == nil {
		return nil, nil, errors.New("SAML SP 私钥格式无效")
	}
	var priv *rsa.PrivateKey
	switch block.Type {
	case "RSA PRIVATE KEY":
		priv, err = x509.ParsePKCS1PrivateKey(block.Bytes)
	case "PRIVATE KEY":
		parsed, parseErr := x509.ParsePKCS8PrivateKey(block.Bytes)
		if parseErr != nil {
			return nil, nil, parseErr
		}
		rsaKey, ok := parsed.(*rsa.PrivateKey)
		if !ok {
			return nil, nil, errors.New("SAML SP 私钥不是 RSA 密钥")
		}
		priv = rsaKey
	default:
		return nil, nil, errors.New("不支持的 SAML SP 私钥类型")
	}
	if err != nil {
		return nil, nil, err
	}
	certBlock, _ := pem.Decode([]byte(certPEMText))
	if certBlock == nil || certBlock.Type != "CERTIFICATE" {
		return nil, nil, errors.New("SAML SP 证书格式无效")
	}
	return priv, certBlock.Bytes, nil
}

func samlSPKeyUsable(priv *rsa.PrivateKey, certDER []byte) bool {
	if priv == nil || len(certDER) == 0 {
		return false
	}
	cert, err := x509.ParseCertificate(certDER)
	if err != nil || cert.PublicKey == nil {
		return false
	}
	pub, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok || pub.N.Cmp(priv.N) != 0 || pub.E != priv.E {
		return false
	}
	// 剩余有效期不足 30 天时自动轮换。
	return time.Now().Add(30 * 24 * time.Hour).Before(cert.NotAfter)
}

type samlSPCertificateBundle struct {
	Key  []byte
	Cert []byte
}

func generateSAMLSPSigningMaterial() (*rsa.PrivateKey, *samlSPCertificateBundle, []byte, error) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, nil, err
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return nil, nil, nil, err
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   "Astra SAML SP",
			Organization: []string{"Astra"},
		},
		NotBefore:             now.Add(-1 * time.Hour),
		NotAfter:              now.AddDate(5, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
		BasicConstraintsValid: true,
	}
	certDER, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, nil, nil, err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)})
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	return priv, &samlSPCertificateBundle{Key: keyPEM, Cert: certPEM}, certDER, nil
}

// FillUserBySamlId 按企业 SSO 的 NameID 查找用户。
func (user *User) FillUserBySamlId() error {
	if strings.TrimSpace(user.SamlId) == "" {
		return errors.New("SAML ID is empty")
	}
	err := DB.Where("saml_id = ?", user.SamlId).First(user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return gorm.ErrRecordNotFound
	}
	return err
}

// GetUserBySamlId 返回已绑定到指定 SAML NameID 的用户；不存在时返回 gorm.ErrRecordNotFound。
func GetUserBySamlId(samlId string) (*User, error) {
	samlId = strings.TrimSpace(samlId)
	if samlId == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var user User
	if err := DB.Where("saml_id = ?", samlId).First(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

// GetUserByNormalizedEmail 精确匹配规范化后的邮箱。
func GetUserByNormalizedEmail(email string) (*User, error) {
	email = NormalizeEmail(email)
	if email == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var users []User
	if err := DB.Where("LOWER(email) = ?", strings.ToLower(email)).Limit(2).Find(&users).Error; err != nil {
		return nil, err
	}
	if len(users) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	if len(users) > 1 {
		return nil, fmt.Errorf("存在多个相同邮箱的账号，无法自动绑定企业 SSO")
	}
	return &users[0], nil
}

// BindSAMLAuthIdentity 原子绑定用户与 SAML NameID。
// 若用户已绑定其它 SAML 身份则报错；已被其他用户占用也报错。
func BindSAMLAuthIdentity(userId int, samlId string) error {
	samlId = strings.TrimSpace(samlId)
	if userId <= 0 || samlId == "" {
		return errors.New("invalid SAML binding")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var existing User
		err := tx.Where("saml_id = ?", samlId).First(&existing).Error
		if err == nil && existing.Id != userId {
			return errors.New("该企业 SSO 身份已绑定到其他账号")
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var user User
		if err := tx.First(&user, userId).Error; err != nil {
			return err
		}
		if user.SamlId != "" && user.SamlId != samlId {
			return errors.New("该账号已绑定其他企业 SSO 身份，请联系管理员解绑后再试")
		}
		if user.SamlId == samlId {
			return nil
		}
		return tx.Model(&User{}).Where("id = ?", userId).Update("saml_id", samlId).Error
	})
}
