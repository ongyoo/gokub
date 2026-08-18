package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql/driver"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
)

// EnvKey holds a base64-encoded 32-byte AES key used to encrypt values at rest.
const EnvKey = "APP_ENCRYPTION_KEY"

var (
	loadOnce sync.Once
	aead     cipher.AEAD
	loadErr  error
)

func cipherAEAD() (cipher.AEAD, error) {
	loadOnce.Do(func() {
		raw := os.Getenv(EnvKey)
		if raw == "" {
			loadErr = fmt.Errorf("%s is not set", EnvKey)
			return
		}
		key, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			loadErr = fmt.Errorf("decode %s: %w", EnvKey, err)
			return
		}
		if len(key) != 32 {
			loadErr = fmt.Errorf("%s must decode to 32 bytes, got %d", EnvKey, len(key))
			return
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			loadErr = err
			return
		}
		aead, loadErr = cipher.NewGCM(block)
	})
	return aead, loadErr
}

// Encrypt returns a base64 AES-256-GCM ciphertext for plaintext.
func Encrypt(plaintext string) (string, error) {
	gcm, err := cipherAEAD()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt reverses Encrypt.
func Decrypt(ciphertext string) (string, error) {
	gcm, err := cipherAEAD()
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("ciphertext too short")
	}
	nonce, body := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, body, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// GenerateKey returns a base64-encoded random 32-byte key for `APP_ENCRYPTION_KEY`.
func GenerateKey() (string, error) {
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(key), nil
}

// Secret is a string that is transparently encrypted at rest. Use it as a gorm
// column type for sensitive values (tokens, API keys, personal data):
//
//	type Account struct {
//	    APIKey crypto.Secret `gorm:"type:text"`
//	}
type Secret string

// Value encrypts the secret for storage (database/sql/driver.Valuer).
func (s Secret) Value() (driver.Value, error) {
	if s == "" {
		return "", nil
	}
	return Encrypt(string(s))
}

// Scan decrypts a stored secret (sql.Scanner).
func (s *Secret) Scan(value any) error {
	if value == nil {
		*s = ""
		return nil
	}
	var enc string
	switch v := value.(type) {
	case string:
		enc = v
	case []byte:
		enc = string(v)
	default:
		return fmt.Errorf("unsupported Secret source %T", value)
	}
	if enc == "" {
		*s = ""
		return nil
	}
	plain, err := Decrypt(enc)
	if err != nil {
		return err
	}
	*s = Secret(plain)
	return nil
}

// String returns the plaintext value.
func (s Secret) String() string { return string(s) }
