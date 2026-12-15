package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

const encPrefix = "enc:v1:"

var sensitiveKeys = map[string]struct{}{
	"password":           {},
	"accesstoken":        {},
	"clientcertpassword": {},
	"clientkeypassword":  {},
	"clientkey":          {},
	"secret":             {},
	"token":              {},
	"apikey":             {},
	"api_key":            {},
	"dsn":                {},
	"uri":                {},
	"connectionstring":   {},
	"connection_string":  {},
	"credentials":        {},
	"privatekey":         {},
	"private_key":        {},
	"clientsecret":       {},
	"client_secret":      {},
}

// Cipher provides authenticated AES-256-GCM encryption for stored secrets.
type Cipher struct {
	aead cipher.AEAD
}

// NewCipher creates a Cipher from a raw key string. Any non-empty key is hashed
// with SHA-256 to derive a 32-byte AES-256 key.
func NewCipher(masterKey string) (*Cipher, error) {
	if strings.TrimSpace(masterKey) == "" {
		return nil, errors.New("master key must not be empty")
	}
	sum := sha256.Sum256([]byte(masterKey))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return &Cipher{aead: aead}, nil
}

// EncryptString encrypts plaintext and returns an "enc:v1:" prefixed token.
// Already-encrypted values are returned as-is.
func (c *Cipher) EncryptString(plaintext string) (string, error) {
	if plaintext == "" || strings.HasPrefix(plaintext, encPrefix) {
		return plaintext, nil
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return encPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptString decrypts an "enc:v1:" value. Plaintext values without the
// prefix are returned unchanged for backward compatibility.
func (c *Cipher) DecryptString(value string) (string, error) {
	if value == "" || !strings.HasPrefix(value, encPrefix) {
		return value, nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, encPrefix))
	if err != nil {
		return "", fmt.Errorf("decode encrypted secret: %w", err)
	}
	nonceSize := c.aead.NonceSize()
	if len(raw) < nonceSize {
		return "", errors.New("encrypted secret is too short")
	}
	nonce, ciphertext := raw[:nonceSize], raw[nonceSize:]
	plain, err := c.aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt secret: %w", err)
	}
	return string(plain), nil
}

// IsSensitiveKey reports whether a config field name holds secret material.
func IsSensitiveKey(key string) bool {
	_, ok := sensitiveKeys[strings.ToLower(strings.TrimSpace(key))]
	return ok
}

// EncryptSensitiveMap returns a deep-cloned map with sensitive string fields encrypted.
func (c *Cipher) EncryptSensitiveMap(in map[string]any) (map[string]any, error) {
	return c.transformMap(in, true)
}

// DecryptSensitiveMap returns a deep-cloned map with sensitive string fields decrypted.
func (c *Cipher) DecryptSensitiveMap(in map[string]any) (map[string]any, error) {
	return c.transformMap(in, false)
}

// RedactSensitiveMap returns a deep-cloned map with sensitive fields masked for API responses.
func RedactSensitiveMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		if IsSensitiveKey(k) {
			if str, ok := v.(string); ok && str != "" {
				out[k] = "********"
				continue
			}
		}
		switch typed := v.(type) {
		case map[string]any:
			out[k] = RedactSensitiveMap(typed)
		default:
			out[k] = v
		}
	}
	return out
}

func (c *Cipher) transformMap(in map[string]any, encrypt bool) (map[string]any, error) {
	if in == nil {
		return nil, nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		switch typed := v.(type) {
		case string:
			if IsSensitiveKey(k) {
				var res string
				var err error
				if encrypt {
					res, err = c.EncryptString(typed)
				} else {
					res, err = c.DecryptString(typed)
				}
				if err != nil {
					return nil, fmt.Errorf("field %q: %w", k, err)
				}
				out[k] = res
			} else {
				out[k] = typed
			}
		case map[string]any:
			nested, err := c.transformMap(typed, encrypt)
			if err != nil {
				return nil, err
			}
			out[k] = nested
		default:
			out[k] = v
		}
	}
	return out, nil
}
