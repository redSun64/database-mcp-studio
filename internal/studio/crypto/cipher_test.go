package crypto

import (
	"encoding/json"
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

func TestCipherRecursesArraysAndProtectsAuthHeaders(t *testing.T) {
	c, err := NewCipher("master-key-1")
	if err != nil {
		t.Fatal(err)
	}
	raw := map[string]any{
		"baseUrl": "https://api.example.com",
		"headers": map[string]any{
			"Authorization":       "Bearer auth-secret",
			"X-API-Key":           "x-api-secret",
			"Cookie":              "session=cookie-secret",
			"Proxy-Authorization": "Basic proxy-secret",
			"X-Trace":             "trace-plain",
		},
		"replicas": []any{
			map[string]any{"password": "replica-pass", "host": "db1"},
			map[string]any{"api_key": "replica-key"},
		},
	}
	enc, err := c.EncryptSensitiveMap(raw)
	if err != nil {
		t.Fatal(err)
	}
	marshal := func(v any) string {
		b, _ := json.Marshal(v)
		return string(b)
	}
	encJSON := marshal(enc)
	for _, secret := range []string{"auth-secret", "x-api-secret", "cookie-secret", "proxy-secret", "replica-pass", "replica-key"} {
		if strings.Contains(encJSON, secret) {
			t.Fatalf("encrypted JSON leaked %q: %s", secret, encJSON)
		}
	}
	if strings.Contains(encJSON, "enc:v1:") == false {
		t.Fatalf("expected ciphertext prefix: %s", encJSON)
	}
	dec, err := c.DecryptSensitiveMap(enc)
	if err != nil {
		t.Fatal(err)
	}
	headers := dec["headers"].(map[string]any)
	if headers["Authorization"] != "Bearer auth-secret" || headers["X-API-Key"] != "x-api-secret" || headers["Cookie"] != "session=cookie-secret" || headers["Proxy-Authorization"] != "Basic proxy-secret" {
		t.Fatalf("headers did not round-trip: %v", headers)
	}
	if headers["X-Trace"] != "trace-plain" {
		t.Fatalf("non-sensitive header changed: %v", headers["X-Trace"])
	}
	replicas := dec["replicas"].([]any)
	if replicas[0].(map[string]any)["password"] != "replica-pass" || replicas[1].(map[string]any)["api_key"] != "replica-key" {
		t.Fatalf("array secrets did not round-trip: %v", replicas)
	}
	redactedJSON := marshal(RedactSensitiveMap(raw))
	for _, secret := range []string{"auth-secret", "x-api-secret", "cookie-secret", "proxy-secret", "replica-pass", "replica-key"} {
		if strings.Contains(redactedJSON, secret) {
			t.Fatalf("redaction leaked %q: %s", secret, redactedJSON)
		}
	}
	for _, key := range []string{"Authorization", "X-API-Key", "Cookie", "Proxy-Authorization", "password", "api_key"} {
		if !IsSensitiveKey(key) {
			t.Fatalf("expected sensitive key %q", key)
		}
	}
	if IsSensitiveKey("timeout") || IsSensitiveKey("description") {
		t.Fatal("non-sensitive key misclassified")
	}
}

func TestCipherKeyRotationAndMaskRestore(t *testing.T) {
	oldCipher, err := NewCipher("old-master-key")
	if err != nil {
		t.Fatal(err)
	}
	ciphertext, err := oldCipher.EncryptString("historical-secret")
	if err != nil {
		t.Fatal(err)
	}
	newCipher, err := NewCipherWithPrevious("new-master-key", []string{"old-master-key"})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := newCipher.DecryptString(ciphertext)
	if err != nil || plain != "historical-secret" {
		t.Fatalf("rotation decrypt failed: %q %v", plain, err)
	}
	rotated, err := newCipher.EncryptString("new-secret")
	if err != nil {
		t.Fatal(err)
	}
	onlyNew, _ := NewCipher("new-master-key")
	if got, err := onlyNew.DecryptString(rotated); err != nil || got != "new-secret" {
		t.Fatalf("new cipher cannot decrypt new value: %q %v", got, err)
	}
	if _, err := onlyNew.DecryptString(ciphertext); err == nil {
		t.Fatal("cipher without previous key should fail historical ciphertext")
	}

	old := map[string]any{
		"headers":  map[string]any{"Authorization": "Bearer real-secret"},
		"replicas": []any{map[string]any{"password": "p1"}},
	}
	next := map[string]any{
		"headers":  map[string]any{"Authorization": "********"},
		"replicas": []any{map[string]any{"password": "********"}},
		"timeout":  "10s",
	}
	restored, err := RestoreMasked(next, old)
	if err != nil {
		t.Fatal(err)
	}
	out := restored.(map[string]any)
	if out["headers"].(map[string]any)["Authorization"] != "Bearer real-secret" {
		t.Fatalf("mask not restored: %v", out)
	}
	if out["replicas"].([]any)[0].(map[string]any)["password"] != "p1" {
		t.Fatalf("array mask not restored: %v", out)
	}
	if _, err := RestoreMasked(map[string]any{"X-API-Key": "********"}, old); err == nil {
		t.Fatal("new masked credential without prior value should be rejected")
	}
	if _, err := RestoreMasked(next, nil); err == nil {
		t.Fatal("mask without old config should be rejected")
	}
}
