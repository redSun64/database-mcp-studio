package store

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm/clause"
)

type AgentKey struct {
	ID         string    `json:"id"`
	TenantID   string    `json:"-"`
	Name       string    `json:"name"`
	Digest     string    `json:"-"`
	TestSource string    `json:"testSource"`
	CreatedAt  time.Time `json:"createdAt"`
}

func (s *Store) AgentKeys(ctx context.Context, id string) ([]AgentKey, error) {
	rows := []AgentKey{}
	err := s.db.WithContext(ctx).Where("tenant_id = ?", id).Order("created_at DESC").Find(&rows).Error
	return rows, err
}
func (s *Store) IssueAgentKey(ctx context.Context, id, name, source string) (string, error) {
	raw, digest, err := GenerateAgentKeyToken()
	if err != nil {
		return "", err
	}
	key := AgentKey{ID: uuid.NewString(), TenantID: id, Name: name, Digest: digest, TestSource: source}
	return raw, s.db.WithContext(ctx).Create(&key).Error
}
func (s *Store) RevokeAgentKey(ctx context.Context, id, key string) error {
	res := s.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", id, key).Delete(&AgentKey{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
func (s *Store) AuthenticateAgent(ctx context.Context, id, raw string) (AgentKey, error) {
	var key AgentKey
	err := s.db.WithContext(ctx).Where("tenant_id = ? AND digest = ?", id, HashToken(raw)).First(&key).Error
	return key, err
}

// SQLite serializes transactions on the single Studio connection.
func (s *Store) LockWorkspace(ctx context.Context, id string) error {
	if s.db.Dialector.Name() != "postgres" {
		return nil
	}
	return s.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&Tenant{}).Error
}

func (s *Store) RowVersion(ctx context.Context, id, kind, name string) (*time.Time, error) {
	var row struct{ UpdatedAt time.Time }
	db := s.db.WithContext(ctx).Where("tenant_id = ?", id)
	switch kind {
	case "tool":
		db = db.Model(&Tool{}).Where("name = ?", name)
	case "source":
		db = db.Model(&Source{}).Where("name = ?", name)
	case "endpoint":
		db = db.Model(&Endpoint{}).Where("slug = ?", name)
	default:
		return nil, ErrInvalid
	}
	q := db.Select("updated_at").Limit(1).Find(&row)
	if q.Error != nil || q.RowsAffected == 0 {
		return nil, q.Error
	}
	return &row.UpdatedAt, nil
}
