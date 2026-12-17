package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// WorkspaceCounts holds lightweight per-workspace resource counts for the selector UI.
type WorkspaceCounts struct {
	Sources   int64 `json:"sources"`
	Tools     int64 `json:"tools"`
	Apps      int64 `json:"apps"`
	Endpoints int64 `json:"endpoints"`
}

// CreateWorkspace inserts a new isolated workspace (internally stored as a Tenant row).
func (s *Store) CreateWorkspace(ctx context.Context, slug, name, description, createdBy string) (Tenant, error) {
	slug = strings.TrimSpace(slug)
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	if err := ValidateSlug(slug); err != nil {
		return Tenant{}, err
	}
	if name == "" {
		name = slug
	}
	now := time.Now().UTC()
	t := Tenant{
		ID:          uuid.NewString(),
		Slug:        slug,
		Name:        name,
		Description: description,
		Status:      TenantStatusActive,
		CreatedBy:   strings.TrimSpace(createdBy),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.db.WithContext(ctx).Create(&t).Error; err != nil {
		if isUniqueErr(err) {
			return Tenant{}, ErrConflict
		}
		return Tenant{}, err
	}
	return t, nil
}

// UpdateWorkspace changes display metadata without touching related data.
func (s *Store) UpdateWorkspace(ctx context.Context, id, name, description string) (Tenant, error) {
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	var t Tenant
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&t).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Tenant{}, ErrNotFound
		}
		return Tenant{}, err
	}
	if name != "" {
		t.Name = name
	}
	t.Description = description
	t.UpdatedAt = time.Now().UTC()
	if err := s.db.WithContext(ctx).Save(&t).Error; err != nil {
		return Tenant{}, err
	}
	return t, nil
}

// SetWorkspaceStatus sets active/disabled without deleting data or deployment history.
func (s *Store) SetWorkspaceStatus(ctx context.Context, id, status string) (Tenant, error) {
	if status != TenantStatusActive && status != TenantStatusDisabled {
		return Tenant{}, ErrInvalid
	}
	now := time.Now().UTC()
	res := s.db.WithContext(ctx).Model(&Tenant{}).Where("id = ?", id).Updates(map[string]any{
		"status":     status,
		"updated_at": now,
	})
	if res.Error != nil {
		return Tenant{}, res.Error
	}
	if res.RowsAffected == 0 {
		return Tenant{}, ErrNotFound
	}
	var t Tenant
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&t).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Tenant{}, ErrNotFound
		}
		return Tenant{}, err
	}
	return t, nil
}

// WorkspaceCounts returns resource counts scoped strictly to one workspace.
func (s *Store) WorkspaceCounts(ctx context.Context, id string) (WorkspaceCounts, error) {
	var out WorkspaceCounts
	db := s.db.WithContext(ctx)
	if err := db.Model(&Source{}).Where("tenant_id = ?", id).Count(&out.Sources).Error; err != nil {
		return out, err
	}
	if err := db.Model(&Tool{}).Where("tenant_id = ?", id).Count(&out.Tools).Error; err != nil {
		return out, err
	}
	if err := db.Model(&App{}).Where("tenant_id = ?", id).Count(&out.Apps).Error; err != nil {
		return out, err
	}
	if err := db.Model(&Endpoint{}).Where("tenant_id = ?", id).Count(&out.Endpoints).Error; err != nil {
		return out, err
	}
	return out, nil
}

// GetTenantByID retrieves a workspace by its internal ID.
func (s *Store) GetTenantByID(ctx context.Context, id string) (Tenant, error) {
	var t Tenant
	err := s.db.WithContext(ctx).Where("id = ?", id).First(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Tenant{}, ErrNotFound
	}
	return t, err
}

// GetLatestPublishedDeployment returns the newest published snapshot for one workspace.
func (s *Store) GetLatestPublishedDeployment(ctx context.Context, tenantID string) (Deployment, error) {
	var dep Deployment
	err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND status = ?", tenantID, DeploymentStatusPublished).
		Order("version DESC").
		First(&dep).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Deployment{}, ErrNotFound
	}
	return dep, err
}

// CountUsers returns the number of Studio users, used to refuse duplicate bootstrap.
func (s *Store) CountSuperAdmins(ctx context.Context) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&User{}).Where("role = ?", UserRoleSuperAdmin).Count(&count).Error
	return count, err
}
