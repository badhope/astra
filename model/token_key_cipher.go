package model

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"gorm.io/gorm"
)

const (
	tokenKeyEncPrefix   = "enc:v1:"
	defaultTokenKeyFile = "/etc/astra-token.key"
)

var (
	tokenKeyMu   sync.Mutex
	tokenKeyPath string
	tokenKeyAEAD cipher.AEAD
	tokenKeyErr  error
)

// TokenKeyHash 返回 API Key 明文对应的 SHA-256 十六进制摘要，用于数据库索引查询。
func TokenKeyHash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func loadTokenKeyAEAD() (cipher.AEAD, error) {
	path := os.Getenv("ASTRA_TOKEN_KEY_FILE")
	if path == "" {
		path = defaultTokenKeyFile
	}
	tokenKeyMu.Lock()
	defer tokenKeyMu.Unlock()
	if tokenKeyPath == path && (tokenKeyAEAD != nil || tokenKeyErr != nil) {
		return tokenKeyAEAD, tokenKeyErr
	}
	tokenKeyPath = path
	tokenKeyAEAD = nil
	tokenKeyErr = nil
	raw, err := os.ReadFile(path)
	if err != nil {
		tokenKeyErr = fmt.Errorf("read token encryption key: %w", err)
		return nil, tokenKeyErr
	}
	text := strings.TrimSpace(string(raw))
	key, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		key, err = base64.RawStdEncoding.DecodeString(text)
	}
	if err != nil {
		key, err = base64.RawURLEncoding.DecodeString(text)
	}
	if err != nil || len(key) != 32 {
		if hexKey, hexErr := hex.DecodeString(text); hexErr == nil && len(hexKey) == 32 {
			key = hexKey
		} else {
			tokenKeyErr = errors.New("token encryption key must be 32-byte base64 or hex")
			return nil, tokenKeyErr
		}
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		tokenKeyErr = fmt.Errorf("create token cipher: %w", err)
		return nil, tokenKeyErr
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		tokenKeyErr = fmt.Errorf("create token gcm: %w", err)
		return nil, tokenKeyErr
	}
	tokenKeyAEAD = aead
	return tokenKeyAEAD, nil
}

func encryptTokenKey(plain string) (string, error) {
	aead, err := loadTokenKeyAEAD()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ciphertext := aead.Seal(nonce, nonce, []byte(plain), nil)
	return tokenKeyEncPrefix + base64.RawURLEncoding.EncodeToString(ciphertext), nil
}

func decryptTokenKey(stored string) (string, error) {
	if !strings.HasPrefix(stored, tokenKeyEncPrefix) {
		return stored, nil
	}
	aead, err := loadTokenKeyAEAD()
	if err != nil {
		return "", err
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(stored, tokenKeyEncPrefix))
	if err != nil {
		return "", fmt.Errorf("decode encrypted token key: %w", err)
	}
	nonceSize := aead.NonceSize()
	if len(payload) <= nonceSize {
		return "", errors.New("encrypted token key payload is too short")
	}
	nonce, ciphertext := payload[:nonceSize], payload[nonceSize:]
	plain, err := aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt token key: %w", err)
	}
	return string(plain), nil
}

func (token *Token) BeforeCreate(tx *gorm.DB) error {
	if token.Key == "" || strings.HasPrefix(token.Key, tokenKeyEncPrefix) {
		return nil
	}
	if token.KeyHash == "" {
		token.KeyHash = TokenKeyHash(token.Key)
	}
	enc, err := encryptTokenKey(token.Key)
	if err != nil {
		return err
	}
	token.plainKey = token.Key
	token.Key = enc
	return nil
}

func (token *Token) AfterCreate(tx *gorm.DB) error {
	if token.plainKey != "" {
		token.Key = token.plainKey
		token.plainKey = ""
	}
	return nil
}

func (token *Token) AfterFind(tx *gorm.DB) error {
	if token.Key == "" {
		return nil
	}
	if !strings.HasPrefix(token.Key, tokenKeyEncPrefix) {
		if token.KeyHash == "" {
			token.KeyHash = TokenKeyHash(token.Key)
		}
		return nil
	}
	plain, err := decryptTokenKey(token.Key)
	if err != nil {
		return err
	}
	token.Key = plain
	if token.KeyHash == "" {
		token.KeyHash = TokenKeyHash(plain)
	}
	return nil
}
