package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

const (
	TenantStatusActive   = "active"
	TenantStatusDisabled = "disabled"

	EndpointAuthToken = "token"
	EndpointAuthNone  = "none"

	DeploymentStatusPublished  = "published"
	DeploymentStatusFailed     = "failed"
	DeploymentStatusRolledBack = "rolled_back"
)

const (
	UserRoleSuperAdmin = "super_admin"
)

// Tenant is the internal isolation model for a Workspace. The public API calls it Workspace.
type Tenant struct {
	ID          string    `gorm:"primaryKey;type:text" json:"id"`
	Slug        string    `gorm:"uniqueIndex;type:text;not null" json:"slug"`
	Name        string    `gorm:"type:text;not null" json:"name"`
	Description string    `gorm:"type:text;not null;default:''" json:"description"`
	Status      string    `gorm:"type:text;not null;default:active" json:"status"`
	CreatedBy   string    `gorm:"type:text;not null;default:''" json:"createdBy"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// User is a Studio administrator account. The first release only creates super_admin.
type User struct {
	ID                 string     `gorm:"primaryKey;type:text" json:"id"`
	Username           string     `gorm:"uniqueIndex;type:text;not null" json:"username"`
	PasswordHash       string     `gorm:"type:text;not null" json:"-"`
	Role               string     `gorm:"type:text;not null;default:super_admin" json:"role"`
	Enabled            bool       `gorm:"not null;default:true" json:"enabled"`
	MustChangePassword bool       `gorm:"not null;default:false" json:"mustChangePassword"`
	LastLoginAt        *time.Time `json:"lastLoginAt,omitempty"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
}

// AuthSession stores a server-side browser session. Only the token hash is persisted.
type AuthSession struct {
	ID         string     `gorm:"primaryKey;type:text" json:"id"`
	UserID     string     `gorm:"type:text;not null;index" json:"userId"`
	TokenHash  string     `gorm:"type:text;not null;uniqueIndex" json:"-"`
	ExpiresAt  time.Time  `gorm:"not null" json:"expiresAt"`
	LastSeenAt time.Time  `gorm:"not null" json:"lastSeenAt"`
	RevokedAt  *time.Time `json:"revokedAt,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
}

// WorkspaceAPIKey is a scoped token for Coding Agents using the REST API.
type WorkspaceAPIKey struct {
	ID          string     `gorm:"primaryKey;type:text" json:"id"`
	WorkspaceID string     `gorm:"column:workspace_id;type:text;not null;index" json:"workspaceId"`
	Name        string     `gorm:"type:text;not null" json:"name"`
	TokenPrefix string     `gorm:"type:text;not null" json:"tokenPrefix"`
	TokenHash   string     `gorm:"type:text;not null;uniqueIndex" json:"-"`
	Scopes      string     `gorm:"type:text;not null;default:'[]'" json:"scopesJson"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
	LastUsedAt  *time.Time `json:"lastUsedAt,omitempty"`
	RevokedAt   *time.Time `json:"revokedAt,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
}

// Source stores a tenant-scoped data source configuration.
type Source struct {
	ID         string    `gorm:"primaryKey;type:text" json:"id"`
	TenantID   string    `gorm:"type:text;not null;uniqueIndex:idx_source_tenant_name" json:"tenantId"`
	Name       string    `gorm:"type:text;not null;uniqueIndex:idx_source_tenant_name" json:"name"`
	Type       string    `gorm:"type:text;not null" json:"type"`
	ProductID  string    `gorm:"column:product_id;type:text;not null;default:''" json:"productId"`
	ConfigJSON string    `gorm:"type:text;not null" json:"configJson"`
	PolicyJSON string    `gorm:"column:policy_json;type:text;not null;default:'{}'" json:"policyJson"`
	Enabled    bool      `gorm:"not null;default:true" json:"enabled"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// Tool stores a tenant-scoped tool configuration.
type Tool struct {
	ID               string    `gorm:"primaryKey;type:text" json:"id"`
	TenantID         string    `gorm:"type:text;not null;uniqueIndex:idx_tool_tenant_name" json:"tenantId"`
	Name             string    `gorm:"type:text;not null;uniqueIndex:idx_tool_tenant_name" json:"name"`
	Type             string    `gorm:"type:text;not null" json:"type"`
	SourceName       string    `gorm:"type:text;not null;default:''" json:"sourceName"`
	Description      string    `gorm:"type:text;not null" json:"description"`
	ConfigJSON       string    `gorm:"type:text;not null" json:"configJson"`
	AuthRequiredJSON string    `gorm:"type:text;not null;default:'[]'" json:"authRequiredJson"`
	UIResourceName   string    `gorm:"type:text;not null;default:''" json:"uiResourceName"`
	Enabled          bool      `gorm:"not null;default:true" json:"enabled"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// App stores a tenant-scoped MCP Apps UI resource definition.
type App struct {
	ID            string    `gorm:"primaryKey;type:text" json:"id"`
	TenantID      string    `gorm:"type:text;not null;uniqueIndex:idx_app_tenant_name" json:"tenantId"`
	Name          string    `gorm:"type:text;not null;uniqueIndex:idx_app_tenant_name" json:"name"`
	URI           string    `gorm:"type:text;not null;uniqueIndex:idx_app_tenant_uri" json:"uri"`
	Type          string    `gorm:"type:text;not null;default:html" json:"type"`
	MimeType      string    `gorm:"type:text;not null;default:'text/html;profile=mcp-app'" json:"mimeType"`
	Content       string    `gorm:"type:text;not null;default:''" json:"content"`
	ConfigJSON    string    `gorm:"type:text;not null;default:'{}'" json:"configJson"`
	CSPJSON       string    `gorm:"type:text;not null;default:'{}'" json:"cspJson"`
	PrefersBorder *bool     `json:"prefersBorder,omitempty"`
	Enabled       bool      `gorm:"not null;default:true" json:"enabled"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// Endpoint maps to an upstream Toolbox Group exposed at /mcp/{tenant}/{slug}.
type Endpoint struct {
	ID                string    `gorm:"primaryKey;type:text" json:"id"`
	TenantID          string    `gorm:"type:text;not null;uniqueIndex:idx_endpoint_tenant_slug" json:"tenantId"`
	Slug              string    `gorm:"type:text;not null;uniqueIndex:idx_endpoint_tenant_slug" json:"slug"`
	Name              string    `gorm:"type:text;not null" json:"name"`
	Description       string    `gorm:"type:text;not null;default:''" json:"description"`
	ToolNamesJSON     string    `gorm:"type:text;not null;default:'[]'" json:"toolNamesJson"`
	PrebuiltToolsJSON string    `gorm:"type:text;not null;default:'[]'" json:"prebuiltToolsJson"`
	AppNamesJSON      string    `gorm:"type:text;not null;default:'[]'" json:"appNamesJson"`
	AuthMode          string    `gorm:"type:text;not null;default:token" json:"authMode"`
	Enabled           bool      `gorm:"not null;default:true" json:"enabled"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

// EndpointToken stores hashed credentials scoped to a single Endpoint.
type EndpointToken struct {
	ID          string     `gorm:"primaryKey;type:text" json:"id"`
	TenantID    string     `gorm:"type:text;not null" json:"tenantId"`
	EndpointID  string     `gorm:"type:text;not null;index" json:"endpointId"`
	Name        string     `gorm:"type:text;not null" json:"name"`
	TokenHash   string     `gorm:"type:text;not null;uniqueIndex" json:"-"`
	TokenPrefix string     `gorm:"type:text;not null" json:"tokenPrefix"`
	RevokedAt   *time.Time `json:"revokedAt,omitempty"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
	LastUsedAt  *time.Time `json:"lastUsedAt,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
}

// Deployment stores an immutable published configuration snapshot for a Tenant.
type Deployment struct {
	ID           string    `gorm:"primaryKey;type:text" json:"id"`
	TenantID     string    `gorm:"type:text;not null;uniqueIndex:idx_deploy_tenant_version" json:"tenantId"`
	Version      int       `gorm:"not null;uniqueIndex:idx_deploy_tenant_version" json:"version"`
	Status       string    `gorm:"type:text;not null" json:"status"`
	SnapshotJSON string    `gorm:"type:text;not null" json:"snapshotJson"`
	Message      string    `gorm:"type:text;not null;default:''" json:"message"`
	CreatedBy    string    `gorm:"type:text;not null;default:system" json:"createdBy"`
	CreatedAt    time.Time `json:"createdAt"`
}

// AuditLog records control-plane and MCP runtime operations.
type AuditLog struct {
	ID           string    `gorm:"primaryKey;type:text" json:"id"`
	TenantID     string    `gorm:"type:text;not null;default:'';index:idx_audit_logs_tenant_created" json:"tenantId"`
	EndpointSlug string    `gorm:"type:text;not null;default:''" json:"endpointSlug"`
	Actor        string    `gorm:"type:text;not null;default:''" json:"actor"`
	ActorUserID  string    `gorm:"type:text;not null;default:''" json:"actorUserId"`
	RequestIP    string    `gorm:"type:text;not null;default:''" json:"requestIp"`
	UserAgent    string    `gorm:"type:text;not null;default:''" json:"userAgent"`
	Action       string    `gorm:"type:text;not null" json:"action"`
	TargetType   string    `gorm:"type:text;not null;default:''" json:"targetType"`
	TargetID     string    `gorm:"type:text;not null;default:''" json:"targetId"`
	Status       string    `gorm:"type:text;not null;default:ok" json:"status"`
	DurationMs   int64     `gorm:"not null;default:0" json:"durationMs"`
	DetailJSON   string    `gorm:"type:text;not null;default:'{}'" json:"detailJson"`
	CreatedAt    time.Time `gorm:"index:idx_audit_logs_tenant_created" json:"createdAt"`
}

// TenantSnapshot captures all tenant runtime configuration at publish time.
type TenantSnapshot struct {
	Tenant    Tenant     `json:"tenant"`
	Sources   []Source   `json:"sources"`
	Tools     []Tool     `json:"tools"`
	Apps      []App      `json:"apps"`
	Endpoints []Endpoint `json:"endpoints"`
}

// HashToken returns the SHA-256 hex digest of a raw bearer token.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// GenerateAgentKeyToken creates a new opaque Management MCP agent key token.
// It uses a distinct agk_ prefix so agent keys can never be confused with
// workspace REST API keys (wak_) or published Endpoint tokens (tbs_).
func GenerateAgentKeyToken() (raw string, digest string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("generate agent key: %w", err)
	}
	raw = "agk_" + hex.EncodeToString(buf)
	return raw, HashToken(raw), nil
}

// GenerateToken creates a new opaque Endpoint API token and its stored hash.
func GenerateToken() (raw string, prefix string, hash string, err error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", "", "", fmt.Errorf("generate random token: %w", err)
	}
	raw = "tbs_" + hex.EncodeToString(buf)
	prefix = raw[:12]
	hash = HashToken(raw)
	return raw, prefix, hash, nil
}
