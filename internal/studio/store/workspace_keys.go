package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	ScopeWorkspaceRead = "workspace:read"
	ScopeSchemaRead    = "schema:read"
	ScopeDraftRead     = "draft:read"
	ScopeDraftPreview  = "draft:preview"
	ScopeDraftWrite    = "draft:write"
	ScopeToolDebug     = "tool:debug"
)

var AllowedWorkspaceAPIScopes = []string{
	ScopeWorkspaceRead,
	ScopeSchemaRead,
	ScopeDraftRead,
	ScopeDraftPreview,
	ScopeDraftWrite,
	ScopeToolDebug,
}

// ValidateScopes checks that scopes only contain the initial restricted allowlist.
func ValidateScopes(scopes []string) ([]string, error) {
	allowed := make(map[string]bool, len(AllowedWorkspaceAPIScopes))
	for _, s := range AllowedWorkspaceAPIScopes {
		allowed[s] = true
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(scopes))
	for _, raw := range scopes {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if !allowed[s] {
			return nil, fmt.Errorf("%w: unsupported API key scope %q", ErrInvalid, s)
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out, nil
}

// GenerateWorkspaceAPIKeyToken returns an opaque workspace API token and its SHA-256 hash.
func GenerateWorkspaceAPIKeyToken() (raw, prefix, hash string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", "", err
	}
	raw = "wak_" + hex.EncodeToString(buf)
	prefix = raw[:12]
	return raw, prefix, HashToken(raw), nil
}

// CreateWorkspaceAPIKey issues a scoped REST API key bound to one workspace.
func (s *Store) CreateWorkspaceAPIKey(ctx context.Context, workspaceID, name string, scopes []string, expiresAt *time.Time) (WorkspaceAPIKey, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return WorkspaceAPIKey{}, "", fmt.Errorf("%w: name is required", ErrInvalid)
	}
	var workspace Tenant
	if err := s.db.WithContext(ctx).Where("id = ?", workspaceID).First(&workspace).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return WorkspaceAPIKey{}, "", ErrNotFound
		}
		return WorkspaceAPIKey{}, "", err
	}
	normalized, err := ValidateScopes(scopes)
	if err != nil {
		return WorkspaceAPIKey{}, "", err
	}
	if len(normalized) == 0 {
		// Least privilege: an API key created without explicit scopes can only
		// read workspace metadata. draft:write and tool:debug must be granted.
		normalized = []string{ScopeWorkspaceRead}
	}
	raw, prefix, hash, err := GenerateWorkspaceAPIKeyToken()
	if err != nil {
		return WorkspaceAPIKey{}, "", err
	}
	scopesJSON, _ := json.Marshal(normalized)
	key := WorkspaceAPIKey{
		ID:          uuid.NewString(),
		WorkspaceID: workspaceID,
		Name:        name,
		TokenPrefix: prefix,
		TokenHash:   hash,
		Scopes:      string(scopesJSON),
		ExpiresAt:   expiresAt,
		CreatedAt:   time.Now().UTC(),
	}
	if err := s.db.WithContext(ctx).Create(&key).Error; err != nil {
		return WorkspaceAPIKey{}, "", err
	}
	return key, raw, nil
}

// ListWorkspaceAPIKeys lists key metadata scoped to one workspace (hashes omitted by JSON).
func (s *Store) ListWorkspaceAPIKeys(ctx context.Context, workspaceID string) ([]WorkspaceAPIKey, error) {
	out := []WorkspaceAPIKey{}
	err := s.db.WithContext(ctx).Where("workspace_id = ?", workspaceID).Order("created_at DESC").Find(&out).Error
	return out, err
}

// RevokeWorkspaceAPIKey revokes an API key only within its owning workspace.
func (s *Store) RevokeWorkspaceAPIKey(ctx context.Context, workspaceID, keyID string) error {
	now := time.Now().UTC()
	res := s.db.WithContext(ctx).Model(&WorkspaceAPIKey{}).
		Where("id = ? AND workspace_id = ? AND revoked_at IS NULL", keyID, workspaceID).
		Update("revoked_at", &now)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// AuthenticateWorkspaceAPIKey resolves a raw API key, rejecting revoked or expired keys.
func (s *Store) AuthenticateWorkspaceAPIKey(ctx context.Context, raw string) (WorkspaceAPIKey, error) {
	if strings.TrimSpace(raw) == "" {
		return WorkspaceAPIKey{}, ErrNotFound
	}
	var key WorkspaceAPIKey
	err := s.db.WithContext(ctx).Where("token_hash = ?", HashToken(raw)).First(&key).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return WorkspaceAPIKey{}, ErrNotFound
	}
	if err != nil {
		return WorkspaceAPIKey{}, err
	}
	now := time.Now().UTC()
	if key.RevokedAt != nil || (key.ExpiresAt != nil && !now.Before(*key.ExpiresAt)) {
		return WorkspaceAPIKey{}, ErrNotFound
	}
	_ = s.db.WithContext(ctx).Model(&WorkspaceAPIKey{}).Where("id = ?", key.ID).Update("last_used_at", &now).Error
	key.LastUsedAt = &now
	return key, nil
}

// HasScope reports whether an API key includes the requested scope.
func (k WorkspaceAPIKey) HasScope(scope string) bool {
	for _, s := range ParseScopes(k.Scopes) {
		if s == scope {
			return true
		}
	}
	return false
}
