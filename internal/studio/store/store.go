package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var slugPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9_-]{0,61}[a-z0-9])?$`)

var (
	ErrNotFound = errors.New("record not found")
	ErrConflict = errors.New("record already exists")
	ErrInvalid  = errors.New("invalid input")
)

// Store provides persistent CRUD and deployment operations for Studio metadata.
type Store struct {
	db *gorm.DB
}

// New creates a Store backed by the given GORM DB.
func New(db *gorm.DB) *Store {
	return &Store{db: db}
}

// Transaction runs a batch of draft operations against the same database transaction.
func (s *Store) Transaction(ctx context.Context, fn func(*Store) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(New(tx))
	})
}

// Close closes the underlying database connection pool.
func (s *Store) Close() error {
	sqlDB, err := s.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

// ValidateSlug checks that a tenant or endpoint slug is URL-safe.
func ValidateSlug(slug string) error {
	if !slugPattern.MatchString(slug) {
		return fmt.Errorf("%w: slug %q must match ^[a-z0-9]([a-z0-9_-]{0,61}[a-z0-9])?$", ErrInvalid, slug)
	}
	return nil
}

// CreateTenant is the compatibility wrapper for creating a workspace.
func (s *Store) CreateTenant(ctx context.Context, slug, name string) (Tenant, error) {
	return s.CreateWorkspace(ctx, slug, name, "", "")
}

// ListTenants returns all tenants ordered by creation time.
func (s *Store) ListTenants(ctx context.Context) ([]Tenant, error) {
	var out []Tenant
	if err := s.db.WithContext(ctx).Order("created_at ASC").Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

// GetTenantBySlug retrieves a tenant by its unique slug.
func (s *Store) GetTenantBySlug(ctx context.Context, slug string) (Tenant, error) {
	var t Tenant
	err := s.db.WithContext(ctx).Where("slug = ?", slug).First(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Tenant{}, ErrNotFound
	}
	return t, err
}

// UpsertSource creates or updates a tenant's source configuration.
func (s *Store) UpsertSource(ctx context.Context, tenantID string, src Source) (Source, error) {
	src.Name = strings.TrimSpace(src.Name)
	src.Type = strings.TrimSpace(src.Type)
	src.ProductID = strings.TrimSpace(src.ProductID)
	if src.ProductID == "" {
		src.ProductID = src.Type
	}
	src.PolicyJSON = strings.TrimSpace(src.PolicyJSON)
	if src.PolicyJSON == "" {
		src.PolicyJSON = "{}"
	}
	if src.Name == "" || src.Type == "" {
		return Source{}, fmt.Errorf("%w: source name and type are required", ErrInvalid)
	}
	if src.ConfigJSON == "" {
		src.ConfigJSON = "{}"
	}
	now := time.Now().UTC()
	var existing Source
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND name = ?", tenantID, src.Name).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		src.ID = uuid.NewString()
		src.TenantID = tenantID
		src.CreatedAt = now
		src.UpdatedAt = now
		if err := s.db.WithContext(ctx).Create(&src).Error; err != nil {
			return Source{}, err
		}
		return src, nil
	}
	if err != nil {
		return Source{}, err
	}
	existing.Type = src.Type
	existing.ProductID = src.ProductID
	existing.ConfigJSON = src.ConfigJSON
	existing.PolicyJSON = src.PolicyJSON
	existing.Enabled = src.Enabled
	existing.UpdatedAt = now
	if err := s.db.WithContext(ctx).Save(&existing).Error; err != nil {
		return Source{}, err
	}
	return existing, nil
}

// ListSources returns all sources belonging to a tenant.
func (s *Store) ListSources(ctx context.Context, tenantID string) ([]Source, error) {
	var out []Source
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("name ASC").Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

// GetSource retrieves a source by tenant and name.
func (s *Store) GetSource(ctx context.Context, tenantID, name string) (Source, error) {
	var src Source
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND name = ?", tenantID, name).First(&src).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Source{}, ErrNotFound
	}
	return src, err
}

// DeleteSource deletes a source by tenant and name.
func (s *Store) DeleteSource(ctx context.Context, tenantID, name string) error {
	res := s.db.WithContext(ctx).Where("tenant_id = ? AND name = ?", tenantID, name).Delete(&Source{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateToolDraft inserts a new tool and its audit entry atomically. The tenant/name
// unique index also prevents concurrent management requests from overwriting a draft.
func (s *Store) CreateToolDraft(ctx context.Context, tenantID string, tool Tool) error {
	tool.ID = uuid.NewString()
	tool.TenantID = tenantID
	tool.AuthRequiredJSON = "[]"
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&tool).Error; err != nil {
			return err
		}
		return New(tx).AppendAuditLog(ctx, AuditLog{
			TenantID: tenantID, Actor: "management-mcp", Action: "tool.create_draft",
			TargetType: "tool", TargetID: tool.Name, Status: "ok",
		})
	})
}

// UpsertTool creates or updates a tenant's tool configuration.
func (s *Store) UpsertTool(ctx context.Context, tenantID string, tool Tool) (Tool, error) {
	tool.Name = strings.TrimSpace(tool.Name)
	tool.Type = strings.TrimSpace(tool.Type)
	if tool.Name == "" || tool.Type == "" {
		return Tool{}, fmt.Errorf("%w: tool name and type are required", ErrInvalid)
	}
	if tool.ConfigJSON == "" {
		tool.ConfigJSON = "{}"
	}
	if tool.AuthRequiredJSON == "" {
		tool.AuthRequiredJSON = "[]"
	}
	now := time.Now().UTC()
	var existing Tool
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND name = ?", tenantID, tool.Name).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		tool.ID = uuid.NewString()
		tool.TenantID = tenantID
		tool.CreatedAt = now
		tool.UpdatedAt = now
		if err := s.db.WithContext(ctx).Create(&tool).Error; err != nil {
			return Tool{}, err
		}
		return tool, nil
	}
	if err != nil {
		return Tool{}, err
	}
	existing.Type = tool.Type
	existing.SourceName = tool.SourceName
	existing.Description = tool.Description
	existing.ConfigJSON = tool.ConfigJSON
	existing.AuthRequiredJSON = tool.AuthRequiredJSON
	existing.UIResourceName = tool.UIResourceName
	existing.Enabled = tool.Enabled
	existing.UpdatedAt = now
	if err := s.db.WithContext(ctx).Save(&existing).Error; err != nil {
		return Tool{}, err
	}
	return existing, nil
}

// GetTool retrieves a tool by tenant and name.
func (s *Store) GetTool(ctx context.Context, tenantID, name string) (Tool, error) {
	var tool Tool
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND name = ?", tenantID, name).First(&tool).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Tool{}, ErrNotFound
	}
	return tool, err
}

// ListTools returns all tools belonging to a tenant.
func (s *Store) ListTools(ctx context.Context, tenantID string) ([]Tool, error) {
	var out []Tool
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("name ASC").Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

// DeleteTool deletes a tool by tenant and name.
func (s *Store) DeleteTool(ctx context.Context, tenantID, name string) error {
	res := s.db.WithContext(ctx).Where("tenant_id = ? AND name = ?", tenantID, name).Delete(&Tool{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// UpsertApp creates or updates a tenant's MCP App UI resource.
func (s *Store) UpsertApp(ctx context.Context, tenantID string, app App) (App, error) {
	app.Name = strings.TrimSpace(app.Name)
	app.URI = strings.TrimSpace(app.URI)
	if app.Name == "" {
		return App{}, fmt.Errorf("%w: app name is required", ErrInvalid)
	}
	if app.URI == "" {
		app.URI = "ui://" + app.Name
	}
	if app.Type == "" {
		app.Type = "html"
	}
	if app.MimeType == "" {
		app.MimeType = "text/html;profile=mcp-app"
	}
	if app.ConfigJSON == "" {
		app.ConfigJSON = "{}"
	}
	if app.CSPJSON == "" {
		app.CSPJSON = "{}"
	}
	now := time.Now().UTC()
	var existing App
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND name = ?", tenantID, app.Name).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		app.ID = uuid.NewString()
		app.TenantID = tenantID
		app.CreatedAt = now
		app.UpdatedAt = now
		if err := s.db.WithContext(ctx).Create(&app).Error; err != nil {
			if isUniqueErr(err) {
				return App{}, fmt.Errorf("%w: app name or uri already exists", ErrConflict)
			}
			return App{}, err
		}
		return app, nil
	}
	if err != nil {
		return App{}, err
	}
	existing.URI = app.URI
	existing.Type = app.Type
	existing.MimeType = app.MimeType
	existing.Content = app.Content
	existing.ConfigJSON = app.ConfigJSON
	existing.CSPJSON = app.CSPJSON
	existing.PrefersBorder = app.PrefersBorder
	existing.Enabled = app.Enabled
	existing.UpdatedAt = now
	if err := s.db.WithContext(ctx).Save(&existing).Error; err != nil {
		if isUniqueErr(err) {
			return App{}, fmt.Errorf("%w: app uri already exists", ErrConflict)
		}
		return App{}, err
	}
	return existing, nil
}

// ListApps returns all MCP Apps belonging to a tenant.
func (s *Store) ListApps(ctx context.Context, tenantID string) ([]App, error) {
	var out []App
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("name ASC").Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

// DeleteApp deletes an app by tenant and name.
func (s *Store) DeleteApp(ctx context.Context, tenantID, name string) error {
	res := s.db.WithContext(ctx).Where("tenant_id = ? AND name = ?", tenantID, name).Delete(&App{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// UpsertEndpoint creates or updates an endpoint (MCP group) for a tenant.
func (s *Store) UpsertEndpoint(ctx context.Context, tenantID string, ep Endpoint) (Endpoint, error) {
	ep.Slug = strings.TrimSpace(ep.Slug)
	if err := ValidateSlug(ep.Slug); err != nil {
		return Endpoint{}, err
	}
	if strings.TrimSpace(ep.Name) == "" {
		ep.Name = ep.Slug
	}
	if ep.ToolNamesJSON == "" {
		ep.ToolNamesJSON = "[]"
	}
	if ep.PrebuiltToolsJSON == "" {
		ep.PrebuiltToolsJSON = "[]"
	}
	if ep.AppNamesJSON == "" {
		ep.AppNamesJSON = "[]"
	}
	if ep.AuthMode == "" {
		ep.AuthMode = EndpointAuthToken
	}
	if ep.AuthMode != EndpointAuthToken && ep.AuthMode != EndpointAuthNone {
		return Endpoint{}, fmt.Errorf("%w: authMode must be 'token' or 'none'", ErrInvalid)
	}
	now := time.Now().UTC()
	var existing Endpoint
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND slug = ?", tenantID, ep.Slug).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		ep.ID = uuid.NewString()
		ep.TenantID = tenantID
		ep.CreatedAt = now
		ep.UpdatedAt = now
		if err := s.db.WithContext(ctx).Create(&ep).Error; err != nil {
			return Endpoint{}, err
		}
		return ep, nil
	}
	if err != nil {
		return Endpoint{}, err
	}
	existing.Name = ep.Name
	existing.Description = ep.Description
	existing.ToolNamesJSON = ep.ToolNamesJSON
	existing.PrebuiltToolsJSON = ep.PrebuiltToolsJSON
	existing.AppNamesJSON = ep.AppNamesJSON
	existing.AuthMode = ep.AuthMode
	existing.Enabled = ep.Enabled
	existing.UpdatedAt = now
	if err := s.db.WithContext(ctx).Save(&existing).Error; err != nil {
		return Endpoint{}, err
	}
	return existing, nil
}

// ListEndpoints returns all endpoints belonging to a tenant.
func (s *Store) ListEndpoints(ctx context.Context, tenantID string) ([]Endpoint, error) {
	var out []Endpoint
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("slug ASC").Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

// GetEndpointBySlug retrieves an endpoint by tenant and slug.
func (s *Store) GetEndpointBySlug(ctx context.Context, tenantID, slug string) (Endpoint, error) {
	var ep Endpoint
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND slug = ?", tenantID, slug).First(&ep).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Endpoint{}, ErrNotFound
	}
	return ep, err
}

// DeleteEndpoint deletes an endpoint by tenant and slug.
func (s *Store) DeleteEndpoint(ctx context.Context, tenantID, slug string) error {
	res := s.db.WithContext(ctx).Where("tenant_id = ? AND slug = ?", tenantID, slug).Delete(&Endpoint{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateEndpointToken creates a new API token bound strictly to a single endpoint.
func (s *Store) CreateEndpointToken(ctx context.Context, tenantID, endpointID, name string, expiresAt *time.Time) (EndpointToken, string, error) {
	if strings.TrimSpace(name) == "" {
		name = "default"
	}
	raw, prefix, hash, err := GenerateToken()
	if err != nil {
		return EndpointToken{}, "", err
	}
	tok := EndpointToken{
		ID:          uuid.NewString(),
		TenantID:    tenantID,
		EndpointID:  endpointID,
		Name:        name,
		TokenHash:   hash,
		TokenPrefix: prefix,
		ExpiresAt:   expiresAt,
		CreatedAt:   time.Now().UTC(),
	}
	if err := s.db.WithContext(ctx).Create(&tok).Error; err != nil {
		return EndpointToken{}, "", err
	}
	return tok, raw, nil
}

// ListEndpointTokens lists tokens metadata (without hashes) for an endpoint.
func (s *Store) ListEndpointTokens(ctx context.Context, tenantID, endpointID string) ([]EndpointToken, error) {
	var out []EndpointToken
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND endpoint_id = ?", tenantID, endpointID).
		Order("created_at DESC").
		Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

// RevokeEndpointToken marks an endpoint token as revoked.
func (s *Store) RevokeEndpointToken(ctx context.Context, tenantID, endpointID, tokenID string) error {
	now := time.Now().UTC()
	res := s.db.WithContext(ctx).Model(&EndpointToken{}).
		Where("id = ? AND tenant_id = ? AND endpoint_id = ? AND revoked_at IS NULL", tokenID, tenantID, endpointID).
		Update("revoked_at", &now)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ValidateEndpointToken verifies a bearer token belongs to the specified tenant and endpoint.
func (s *Store) ValidateEndpointToken(ctx context.Context, tenantID, endpointID, rawToken string) (EndpointToken, bool, error) {
	if strings.TrimSpace(rawToken) == "" {
		return EndpointToken{}, false, nil
	}
	hash := HashToken(rawToken)
	var tok EndpointToken
	err := s.db.WithContext(ctx).
		Where("token_hash = ? AND tenant_id = ? AND endpoint_id = ?", hash, tenantID, endpointID).
		First(&tok).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return EndpointToken{}, false, nil
	}
	if err != nil {
		return EndpointToken{}, false, err
	}
	if tok.RevokedAt != nil {
		return EndpointToken{}, false, nil
	}
	if tok.ExpiresAt != nil && tok.ExpiresAt.Before(time.Now().UTC()) {
		return EndpointToken{}, false, nil
	}
	now := time.Now().UTC()
	_ = s.db.WithContext(ctx).Model(&EndpointToken{}).Where("id = ?", tok.ID).Update("last_used_at", &now).Error
	return tok, true, nil
}

// BuildTenantSnapshot reads the current draft configuration for a tenant.
func (s *Store) BuildTenantSnapshot(ctx context.Context, tenantID string) (TenantSnapshot, error) {
	var tenant Tenant
	if err := s.db.WithContext(ctx).Where("id = ?", tenantID).First(&tenant).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return TenantSnapshot{}, ErrNotFound
		}
		return TenantSnapshot{}, err
	}
	sources, err := s.ListSources(ctx, tenantID)
	if err != nil {
		return TenantSnapshot{}, err
	}
	tools, err := s.ListTools(ctx, tenantID)
	if err != nil {
		return TenantSnapshot{}, err
	}
	apps, err := s.ListApps(ctx, tenantID)
	if err != nil {
		return TenantSnapshot{}, err
	}
	endpoints, err := s.ListEndpoints(ctx, tenantID)
	if err != nil {
		return TenantSnapshot{}, err
	}
	return TenantSnapshot{
		Tenant:    tenant,
		Sources:   sources,
		Tools:     tools,
		Apps:      apps,
		Endpoints: endpoints,
	}, nil
}

// RecordDeployment persists a new deployment version in a transaction.
func (s *Store) RecordDeployment(ctx context.Context, tenantID string, snap TenantSnapshot, status, message, createdBy string) (Deployment, error) {
	payload, err := json.Marshal(snap)
	if err != nil {
		return Deployment{}, fmt.Errorf("marshal snapshot: %w", err)
	}
	if createdBy == "" {
		createdBy = "system"
	}
	var dep Deployment
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var maxVersion int
		if err := tx.Model(&Deployment{}).
			Where("tenant_id = ?", tenantID).
			Select("COALESCE(MAX(version), 0)").
			Scan(&maxVersion).Error; err != nil {
			return err
		}
		dep = Deployment{
			ID:           uuid.NewString(),
			TenantID:     tenantID,
			Version:      maxVersion + 1,
			Status:       status,
			SnapshotJSON: string(payload),
			Message:      message,
			CreatedBy:    createdBy,
			CreatedAt:    time.Now().UTC(),
		}
		return tx.Create(&dep).Error
	})
	return dep, err
}

// ListDeployments lists deployment versions for a tenant newest first.
func (s *Store) ListDeployments(ctx context.Context, tenantID string) ([]Deployment, error) {
	var out []Deployment
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ?", tenantID).
		Order("version DESC").
		Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

// GetDeployment retrieves a specific deployment version for a tenant.
func (s *Store) GetDeployment(ctx context.Context, tenantID string, version int) (Deployment, error) {
	var dep Deployment
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND version = ?", tenantID, version).
		First(&dep).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Deployment{}, ErrNotFound
	}
	return dep, err
}

// ListLatestPublishedDeployments returns the most recent published deployment per active tenant.
func (s *Store) ListLatestPublishedDeployments(ctx context.Context) ([]Deployment, error) {
	var tenants []Tenant
	if err := s.db.WithContext(ctx).Where("status = ?", TenantStatusActive).Find(&tenants).Error; err != nil {
		return nil, err
	}
	out := make([]Deployment, 0, len(tenants))
	for _, t := range tenants {
		var dep Deployment
		err := s.db.WithContext(ctx).
			Where("tenant_id = ? AND status = ?", t.ID, DeploymentStatusPublished).
			Order("version DESC").
			First(&dep).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, dep)
	}
	return out, nil
}

// AppendAuditLog writes an audit entry asynchronously/synchronously without failing callers on nil.
func (s *Store) AppendAuditLog(ctx context.Context, entry AuditLog) error {
	if entry.ID == "" {
		entry.ID = uuid.NewString()
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	if entry.DetailJSON == "" {
		entry.DetailJSON = "{}"
	}
	if entry.Status == "" {
		entry.Status = "ok"
	}
	return s.db.WithContext(ctx).Create(&entry).Error
}

// ListAuditLogs lists recent audit log entries, optionally filtered by tenantID.
func (s *Store) ListAuditLogs(ctx context.Context, tenantID string, limit int) ([]AuditLog, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := s.db.WithContext(ctx).Order("created_at DESC").Limit(limit)
	if tenantID != "" {
		q = q.Where("tenant_id = ?", tenantID)
	}
	var out []AuditLog
	if err := q.Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func isUniqueErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate key")
}
