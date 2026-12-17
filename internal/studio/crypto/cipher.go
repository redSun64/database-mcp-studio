package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

const encPrefix = "enc:v1:"
const maskValue = "********"

// sensitiveKeys uses normalized names (lowercase letters and digits only), so
// "X-API-Key", "x_api_key" and "xApiKey" are treated identically.
var sensitiveKeys = map[string]struct{}{
	"authorization":      {},
	"proxyauthorization": {},
	"cookie":             {},
	"setcookie":          {},
	"xapikey":            {},
	"apikey":             {},
	"password":           {},
	"passwd":             {},
	"pwd":                {},
	"accesstoken":        {},
	"refreshtoken":       {},
	"idtoken":            {},
	"clientcertpassword": {},
	"clientkeypassword":  {},
	"clientkey":          {},
	"privatekey":         {},
	"secret":             {},
	"clientsecret":       {},
	"token":              {},
	"dsn":                {},
	"uri":                {},
	"connectionstring":   {},
	"credentials":        {},
	"sslcert":            {},
	"sslkey":             {},
	"tlscert":            {},
	"tlskey":             {},
}

// Cipher provides authenticated AES-256-GCM encryption for stored secrets.
// It supports a primary key plus optional previous keys for rotation: new
// values are encrypted with the primary key, while old ciphertext remains
// decryptable until it is re-encrypted on the next save.
type Cipher struct {
	aeads []cipher.AEAD
}

// NewCipher creates a Cipher from a raw key string. Any non-empty key is hashed
// with SHA-256 to derive a 32-byte AES-256 key.
func NewCipher(masterKey string) (*Cipher, error) {
	return NewCipherWithPrevious(masterKey, nil)
}

// NewCipherWithPrevious creates a Cipher with a primary key and optional
// previous keys retained for decrypting historical ciphertext.
func NewCipherWithPrevious(masterKey string, previous []string) (*Cipher, error) {
	if strings.TrimSpace(masterKey) == "" {
		return nil, errors.New("master key must not be empty")
	}
	keys := append([]string{masterKey}, previous...)
	aeads := make([]cipher.AEAD, 0, len(keys))
	for i, key := range keys {
		if strings.TrimSpace(key) == "" {
			continue
		}
		aead, err := newAEAD(key)
		if err != nil {
			return nil, fmt.Errorf("master key %d: %w", i, err)
		}
		aeads = append(aeads, aead)
	}
	if len(aeads) == 0 {
		return nil, errors.New("master key must not be empty")
	}
	return &Cipher{aeads: aeads}, nil
}

func newAEAD(key string) (cipher.AEAD, error) {
	sum := sha256.Sum256([]byte(key))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}
	return aead, nil
}

// EncryptString encrypts plaintext and returns an "enc:v1:" prefixed token.
// Already-encrypted values are returned as-is.
func (c *Cipher) EncryptString(plaintext string) (string, error) {
	if plaintext == "" || strings.HasPrefix(plaintext, encPrefix) {
		return plaintext, nil
	}
	if c == nil || len(c.aeads) == 0 {
		return "", errors.New("cipher is not initialized")
	}
	aead := c.aeads[0]
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return encPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptString decrypts an "enc:v1:" value. Plaintext values without the
// prefix are returned unchanged for backward compatibility. Previous keys are
// tried in order to support key rotation.
func (c *Cipher) DecryptString(value string) (string, error) {
	if value == "" || !strings.HasPrefix(value, encPrefix) {
		return value, nil
	}
	if c == nil || len(c.aeads) == 0 {
		return "", errors.New("cipher is not initialized")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, encPrefix))
	if err != nil {
		return "", fmt.Errorf("decode encrypted secret: %w", err)
	}
	nonceSize := c.aeads[0].NonceSize()
	if len(raw) < nonceSize {
		return "", errors.New("encrypted secret is too short")
	}
	nonce, ciphertext := raw[:nonceSize], raw[nonceSize:]
	for _, aead := range c.aeads {
		plain, err := aead.Open(nil, nonce, ciphertext, nil)
		if err == nil {
			return string(plain), nil
		}
	}
	return "", errors.New("decrypt secret: no configured master key could decrypt value")
}

func normalizeKey(key string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(key)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// IsSensitiveKey reports whether a config field name holds secret material.
func IsSensitiveKey(key string) bool {
	n := normalizeKey(key)
	if n == "" {
		return false
	}
	if _, ok := sensitiveKeys[n]; ok {
		return true
	}
	// Catch provider-specific names such as db_password, authToken or
	// proxy_authorization while avoiding common non-secret fields.
	for _, suffix := range []string{"password", "passwd", "secret", "token", "apikey", "privatekey", "clientkey", "authorization"} {
		if strings.HasSuffix(n, suffix) {
			return true
		}
	}
	if strings.HasPrefix(n, "x") && strings.HasSuffix(n, "apikey") {
		return true
	}
	return false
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
			if isNonEmptyValue(v) {
				out[k] = maskValue
			} else {
				out[k] = v
			}
			continue
		}
		out[k] = redactValue(v)
	}
	return out
}

func redactValue(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		return RedactSensitiveMap(typed)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = redactValue(item)
		}
		return out
	default:
		return v
	}
}

func isNonEmptyValue(v any) bool {
	switch typed := v.(type) {
	case nil:
		return false
	case string:
		return typed != ""
	default:
		return true
	}
}

// RedactJSON parses a JSON object/array and replaces sensitive values with a
// fixed mask. Invalid JSON is returned unchanged so callers never expose a
// half-processed payload.
func RedactJSON(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return raw
	}
	var doc any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return raw
	}
	clean := redactValue(doc)
	b, err := json.Marshal(clean)
	if err != nil {
		return raw
	}
	return string(b)
}

// RestoreMasked walks a proposed value and replaces mask placeholders with the
// corresponding prior value. A mask with no prior value is rejected so clients
// cannot accidentally persist a literal mask as a credential.
func RestoreMasked(next, old any) (any, error) {
	switch v := next.(type) {
	case map[string]any:
		prior, _ := old.(map[string]any)
		out := make(map[string]any, len(v))
		for k, item := range v {
			var before any
			if prior != nil {
				before = prior[k]
			}
			resolved, err := RestoreMasked(item, before)
			if err != nil {
				return nil, fmt.Errorf("field %q: %w", k, err)
			}
			out[k] = resolved
		}
		return out, nil
	case []any:
		prior, _ := old.([]any)
		out := make([]any, len(v))
		for i, item := range v {
			var before any
			if i < len(prior) {
				before = prior[i]
			}
			resolved, err := RestoreMasked(item, before)
			if err != nil {
				return nil, fmt.Errorf("index %d: %w", i, err)
			}
			out[i] = resolved
		}
		return out, nil
	case string:
		if v == maskValue {
			if old == nil {
				return nil, errors.New("missing original credential")
			}
			if oldStr, ok := old.(string); ok && oldStr == "" {
				return nil, errors.New("missing original credential")
			}
			return old, nil
		}
		return v, nil
	default:
		return next, nil
	}
}

func (c *Cipher) transformMap(in map[string]any, encrypt bool) (map[string]any, error) {
	if in == nil {
		return nil, nil
	}
	return c.transformMapWithForce(in, encrypt, false)
}

func (c *Cipher) transformMapWithForce(in map[string]any, encrypt, force bool) (map[string]any, error) {
	out := make(map[string]any, len(in))
	for k, v := range in {
		fieldForce := force || IsSensitiveKey(k)
		transformed, err := c.transformValue(v, encrypt, fieldForce)
		if err != nil {
			return nil, fmt.Errorf("field %q: %w", k, err)
		}
		out[k] = transformed
	}
	return out, nil
}

func (c *Cipher) transformValue(v any, encrypt, force bool) (any, error) {
	switch typed := v.(type) {
	case string:
		if force {
			if encrypt {
				return c.EncryptString(typed)
			}
			return c.DecryptString(typed)
		}
		return typed, nil
	case map[string]any:
		return c.transformMapWithForce(typed, encrypt, force)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			transformed, err := c.transformValue(item, encrypt, force)
			if err != nil {
				return nil, fmt.Errorf("index %d: %w", i, err)
			}
			out[i] = transformed
		}
		return out, nil
	default:
		return v, nil
	}
}
