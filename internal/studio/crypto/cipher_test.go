package crypto

import (
	"strings"
	"testing"
)

func TestCipherRoundTripAndMapRedaction(t *testing.T) {
	c, err := NewCipher("super-secret-studio-key")
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}

	enc, err := c.EncryptString("pg-pass-123")
	if err != nil {
		t.Fatalf("EncryptString: %v", err)
	}
	if !strings.HasPrefix(enc, "enc:v1:") || enc == "pg-pass-123" {
		t.Fatalf("expected enc:v1: ciphertext, got %q", enc)
	}

	// Encrypting an already encrypted value is idempotent.
	enc2, err := c.EncryptString(enc)
	if err != nil || enc2 != enc {
		t.Fatalf("expected idempotent encrypt, got %q, err=%v", enc2, err)
	}

	dec, err := c.DecryptString(enc)
	if err != nil {
		t.Fatalf("DecryptString: %v", err)
	}
	if dec != "pg-pass-123" {
		t.Fatalf("got %q, want %q", dec, "pg-pass-123")
	}

	raw := map[string]any{
		"host":     "127.0.0.1",
		"password": "db-password",
		"nested": map[string]any{
			"apiKey": "secret-api-key",
			"mode":   "ssl",
		},
	}
	encMap, err := c.EncryptSensitiveMap(raw)
	if err != nil {
		t.Fatalf("EncryptSensitiveMap: %v", err)
	}
	if encMap["host"] != "127.0.0.1" {
		t.Fatalf("non-sensitive field modified: %v", encMap["host"])
	}
	if encMap["password"] == "db-password" {
		t.Fatalf("password was not encrypted")
	}

	decMap, err := c.DecryptSensitiveMap(encMap)
	if err != nil {
		t.Fatalf("DecryptSensitiveMap: %v", err)
	}
	if decMap["password"] != "db-password" {
		t.Fatalf("decrypted password mismatch: %v", decMap["password"])
	}
	if decMap["nested"].(map[string]any)["apiKey"] != "secret-api-key" {
		t.Fatalf("decrypted nested apiKey mismatch")
	}

	redacted := RedactSensitiveMap(encMap)
	if redacted["password"] != "********" {
		t.Fatalf("expected masked password, got %v", redacted["password"])
	}
	if redacted["nested"].(map[string]any)["apiKey"] != "********" {
		t.Fatalf("expected masked nested apiKey")
	}
}
