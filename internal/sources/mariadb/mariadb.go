// Package mariadb exposes MariaDB as an independent Studio product reusing
// the MySQL protocol driver with MariaDB-specific identity and defaults.
package mariadb

import (
	"context"
	"fmt"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/googleapis/mcp-toolbox/internal/sources"
	"github.com/googleapis/mcp-toolbox/internal/sources/mysql"
	"go.opentelemetry.io/otel/trace"
)

const SourceType string = "mariadb"

var _ sources.SourceConfig = Config{}

func init() {
	if !sources.Register(SourceType, newConfig) {
		panic(fmt.Sprintf("source type %q already registered", SourceType))
	}
}

func newConfig(ctx context.Context, name string, decoder *yaml.Decoder) (sources.SourceConfig, error) {
	actual := Config{Name: name}
	if err := decoder.DecodeContext(ctx, &actual); err != nil {
		return nil, err
	}
	return actual, nil
}

type Config struct {
	Name               string            `yaml:"name" validate:"required"`
	Type               string            `yaml:"type" validate:"required"`
	Host               string            `yaml:"host" validate:"required"`
	Port               string            `yaml:"port"`
	User               string            `yaml:"user"`
	Password           string            `yaml:"password"`
	Database           string            `yaml:"database" validate:"required"`
	QueryTimeout       string            `yaml:"queryTimeout"`
	MaxOpenConns       *int              `yaml:"maxOpenConns,omitempty" validate:"omitempty,gte=1,lte=2147483647"`
	MaxIdleConns       *int              `yaml:"maxIdleConns,omitempty" validate:"omitempty,gte=0,lte=2147483647"`
	MaxLifetimeSeconds *int              `yaml:"maxLifetimeSeconds,omitempty" validate:"omitempty,gte=1,lte=2147483647"`
	MaxIdleSeconds     *int              `yaml:"maxIdleSeconds,omitempty" validate:"omitempty,gte=1,lte=2147483647"`
	QueryParams        map[string]string `yaml:"queryParams"`
	SQLCommenter       *bool             `yaml:"sqlCommenter"`
}

func (r Config) SourceConfigType() string { return SourceType }

func (r Config) Initialize(ctx context.Context, tracer trace.Tracer) (sources.Source, error) {
	port := strings.TrimSpace(r.Port)
	if port == "" {
		port = "3306"
	}
	mysqlCfg := mysql.Config{
		Name:               r.Name,
		Type:               mysql.SourceType,
		Host:               r.Host,
		Port:               port,
		User:               r.User,
		Password:           r.Password,
		Database:           r.Database,
		QueryTimeout:       r.QueryTimeout,
		MaxOpenConns:       r.MaxOpenConns,
		MaxIdleConns:       r.MaxIdleConns,
		MaxLifetimeSeconds: r.MaxLifetimeSeconds,
		MaxIdleSeconds:     r.MaxIdleSeconds,
		QueryParams:        r.QueryParams,
		SQLCommenter:       r.SQLCommenter,
	}
	base, err := mysqlCfg.Initialize(ctx, tracer)
	if err != nil {
		return nil, fmt.Errorf("unable to initialize MariaDB connection (MySQL protocol): %w", err)
	}
	mysqlSrc, ok := base.(*mysql.Source)
	if !ok {
		return nil, fmt.Errorf("unexpected MySQL protocol source type")
	}
	cfg := r
	cfg.Port = port
	return &Source{Source: mysqlSrc, Config: cfg}, nil
}

var _ sources.Source = &Source{}

// Source wraps the MySQL protocol source and overrides product identity.
type Source struct {
	*mysql.Source
	Config Config
}

func (s *Source) SourceType() string { return SourceType }

func (s *Source) ToConfig() sources.SourceConfig { return s.Config }
