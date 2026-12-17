package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/argon2"
	"gorm.io/gorm"
)

const (
	argonMemory      uint32 = 64 * 1024
	argonTime        uint32 = 2
	argonThreads     uint8  = 4
	argonKeyLen      uint32 = 32
	argonSaltLen            = 16
	minPasswordChars        = 12
)

var ErrInvalidCredentials = errors.New("invalid username or password")

// ValidatePassword enforces the minimum lightweight admin password policy.
func ValidatePassword(password string) error {
	if len([]rune(password)) < minPasswordChars {
		return fmt.Errorf("%w: password must be at least %d characters", ErrInvalid, minPasswordChars)
	}
	return nil
}

// HashPassword hashes a password using Argon2id with a random salt.
func HashPassword(password string) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash)), nil
}

// VerifyPassword checks a password against an encoded Argon2id hash.
func VerifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var memory uint32
	var iterations uint32
	var parallel uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &parallel); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, iterations, memory, parallel, uint32(len(want)))
	return len(got) == len(want) && subtle.ConstantTimeCompare(got, want) == 1
}

// CreateAdmin inserts the single super administrator. Duplicate initialization is rejected.
func (s *Store) CreateAdmin(ctx context.Context, username, password string) (User, error) {
	username = strings.TrimSpace(username)
	if username == "" || len(username) > 100 {
		return User{}, fmt.Errorf("%w: username is required", ErrInvalid)
	}
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, err
	}
	var created User
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&User{}).Where("role = ?", UserRoleSuperAdmin).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("%w: super admin already exists", ErrConflict)
		}
		now := time.Now().UTC()
		created = User{
			ID:           uuid.NewString(),
			Username:     username,
			PasswordHash: hash,
			Role:         UserRoleSuperAdmin,
			Enabled:      true,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := tx.Create(&created).Error; err != nil {
			if isUniqueErr(err) {
				return fmt.Errorf("%w: super admin already exists", ErrConflict)
			}
			return err
		}
		return nil
	})
	return created, err
}

// AuthenticateAdmin verifies credentials without leaking whether the username exists.
func (s *Store) AuthenticateAdmin(ctx context.Context, username, password string) (User, error) {
	var user User
	err := s.db.WithContext(ctx).Where("username = ? AND role = ?", strings.TrimSpace(username), UserRoleSuperAdmin).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// Burning similar Argon2id work makes unknown-user responses less distinguishable.
		_, _ = HashPassword("not-a-real-password-value")
		return User{}, ErrInvalidCredentials
	}
	if err != nil {
		return User{}, err
	}
	if !user.Enabled || !VerifyPassword(user.PasswordHash, password) {
		return User{}, ErrInvalidCredentials
	}
	now := time.Now().UTC()
	user.LastLoginAt = &now
	user.UpdatedAt = now
	if err := s.db.WithContext(ctx).Model(&User{}).Where("id = ?", user.ID).Updates(map[string]any{
		"last_login_at": now,
		"updated_at":    now,
	}).Error; err != nil {
		return User{}, err
	}
	return user, nil
}

// ResetAdminPassword updates the single admin's password and revokes all sessions.
func (s *Store) ResetAdminPassword(ctx context.Context, username, password string) (User, error) {
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, err
	}
	var user User
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := tx.Where("role = ?", UserRoleSuperAdmin)
		if strings.TrimSpace(username) != "" {
			q = q.Where("username = ?", strings.TrimSpace(username))
		}
		if err := q.First(&user).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		now := time.Now().UTC()
		if err := tx.Model(&User{}).Where("id = ?", user.ID).Updates(map[string]any{
			"password_hash":        hash,
			"must_change_password": false,
			"updated_at":           now,
		}).Error; err != nil {
			return err
		}
		return revokeAllSessionsTx(tx, user.ID, now)
	})
	if err != nil {
		return User{}, err
	}
	user.PasswordHash = hash
	user.UpdatedAt = time.Now().UTC()
	return user, nil
}

// ChangePassword verifies the current password, updates hash, and revokes all sessions.
func (s *Store) ChangePassword(ctx context.Context, userID, currentPassword, newPassword string) error {
	if err := ValidatePassword(newPassword); err != nil {
		return err
	}
	var user User
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ? AND enabled = ?", userID, true).First(&user).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if !VerifyPassword(user.PasswordHash, currentPassword) {
			return ErrInvalidCredentials
		}
		hash, err := HashPassword(newPassword)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		if err := tx.Model(&User{}).Where("id = ?", userID).Updates(map[string]any{
			"password_hash": hash,
			"updated_at":    now,
		}).Error; err != nil {
			return err
		}
		return revokeAllSessionsTx(tx, userID, now)
	})
	return err
}

// GetUserByID retrieves a user by ID.
func (s *Store) GetUserByID(ctx context.Context, id string) (User, error) {
	var user User
	err := s.db.WithContext(ctx).Where("id = ?", id).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return User{}, ErrNotFound
	}
	return user, err
}

// GenerateSessionToken returns a high-entropy opaque session token and its stored hash.
func GenerateSessionToken() (raw string, hash string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("generate session token: %w", err)
	}
	raw = "sess_" + base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(raw))
	return raw, hex.EncodeToString(sum[:]), nil
}

// CreateSession stores a hashed session token.
func (s *Store) CreateSession(ctx context.Context, userID, tokenHash string, expiresAt time.Time) (AuthSession, error) {
	now := time.Now().UTC()
	sess := AuthSession{
		ID:         uuid.NewString(),
		UserID:     userID,
		TokenHash:  tokenHash,
		ExpiresAt:  expiresAt.UTC(),
		LastSeenAt: now,
		CreatedAt:  now,
	}
	if err := s.db.WithContext(ctx).Create(&sess).Error; err != nil {
		return AuthSession{}, err
	}
	return sess, nil
}

// ValidateSession validates expiry, idle timeout, revocation and the owning user, updating last_seen_at.
func (s *Store) ValidateSession(ctx context.Context, tokenHash string, now time.Time, idleTimeout time.Duration) (AuthSession, User, error) {
	var sess AuthSession
	err := s.db.WithContext(ctx).Where("token_hash = ?", tokenHash).First(&sess).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AuthSession{}, User{}, ErrNotFound
	}
	if err != nil {
		return AuthSession{}, User{}, err
	}
	if sess.RevokedAt != nil || !now.Before(sess.ExpiresAt) {
		return AuthSession{}, User{}, ErrNotFound
	}
	if idleTimeout > 0 && now.Sub(sess.LastSeenAt) > idleTimeout {
		return AuthSession{}, User{}, ErrNotFound
	}
	var user User
	if err := s.db.WithContext(ctx).Where("id = ? AND enabled = ?", sess.UserID, true).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return AuthSession{}, User{}, ErrNotFound
		}
		return AuthSession{}, User{}, err
	}
	if user.Role != UserRoleSuperAdmin {
		return AuthSession{}, User{}, ErrNotFound
	}
	if err := s.db.WithContext(ctx).Model(&AuthSession{}).Where("id = ?", sess.ID).Update("last_seen_at", now.UTC()).Error; err != nil {
		return AuthSession{}, User{}, err
	}
	sess.LastSeenAt = now.UTC()
	return sess, user, nil
}

// RevokeSessionByTokenHash revokes one session by its token hash.
func (s *Store) RevokeSessionByTokenHash(ctx context.Context, tokenHash string) error {
	now := time.Now().UTC()
	return s.db.WithContext(ctx).Model(&AuthSession{}).
		Where("token_hash = ? AND revoked_at IS NULL", tokenHash).
		Update("revoked_at", &now).Error
}

// RevokeSessionByID revokes one owned session by ID (cross-user access rejected).
func (s *Store) RevokeSessionByID(ctx context.Context, userID, sessionID string) error {
	now := time.Now().UTC()
	res := s.db.WithContext(ctx).Model(&AuthSession{}).
		Where("id = ? AND user_id = ? AND revoked_at IS NULL", sessionID, userID).
		Update("revoked_at", &now)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// RevokeAllSessions revokes every active session for a user.
func (s *Store) RevokeAllSessions(ctx context.Context, userID string) error {
	return revokeAllSessionsTx(s.db.WithContext(ctx), userID, time.Now().UTC())
}

func revokeAllSessionsTx(tx *gorm.DB, userID string, now time.Time) error {
	return tx.Model(&AuthSession{}).
		Where("user_id = ? AND revoked_at IS NULL", userID).
		Update("revoked_at", &now).Error
}

// ListActiveSessions lists non-revoked, non-expired sessions for a user without token hashes.
func (s *Store) ListActiveSessions(ctx context.Context, userID string, now time.Time) ([]AuthSession, error) {
	var out []AuthSession
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND revoked_at IS NULL AND expires_at > ?", userID, now.UTC()).
		Order("created_at DESC").Find(&out).Error
	return out, err
}

// WorkspaceSummary combines a workspace row with selector-page resource counts.
type WorkspaceSummary struct {
	Tenant
	Counts WorkspaceCounts `json:"counts"`
}

// ListWorkspaceSummaries returns all workspaces with counts using bounded
// grouped queries instead of per-workspace count queries (avoids N+1).
func (s *Store) ListWorkspaceSummaries(ctx context.Context) ([]WorkspaceSummary, error) {
	tenants, err := s.ListTenants(ctx)
	if err != nil {
		return nil, err
	}
	counts := make(map[string]*WorkspaceCounts, len(tenants))
	for _, t := range tenants {
		counts[t.ID] = &WorkspaceCounts{}
	}
	groupedCount := func(table string, assign func(*WorkspaceCounts, int64)) error {
		type row struct {
			TenantID string
			Total    int64
		}
		var rows []row
		if err := s.db.WithContext(ctx).Table(table).
			Select("tenant_id, COUNT(*) AS total").
			Group("tenant_id").Scan(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			if c, ok := counts[r.TenantID]; ok {
				assign(c, r.Total)
			}
		}
		return nil
	}
	if err := groupedCount("sources", func(c *WorkspaceCounts, n int64) { c.Sources = n }); err != nil {
		return nil, err
	}
	if err := groupedCount("tools", func(c *WorkspaceCounts, n int64) { c.Tools = n }); err != nil {
		return nil, err
	}
	if err := groupedCount("apps", func(c *WorkspaceCounts, n int64) { c.Apps = n }); err != nil {
		return nil, err
	}
	if err := groupedCount("endpoints", func(c *WorkspaceCounts, n int64) { c.Endpoints = n }); err != nil {
		return nil, err
	}
	out := make([]WorkspaceSummary, 0, len(tenants))
	for _, t := range tenants {
		out = append(out, WorkspaceSummary{Tenant: t, Counts: *counts[t.ID]})
	}
	return out, nil
}

// ParseScopes validates and normalizes a JSON array of allowed API key scopes.
func ParseScopes(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	var scopes []string
	if err := json.Unmarshal([]byte(raw), &scopes); err != nil {
		return []string{}
	}
	return scopes
}
