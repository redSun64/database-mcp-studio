// Package jdbc exposes the optional JDBC bridge as Studio data sources.
// Generic JDBC is kept for legacy configurations; specific preset-backed
// products (Dameng, Kingbase, DB2) are registered independently and only
// become installed when the deployment package provides an admin preset.
package jdbc

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/googleapis/mcp-toolbox/internal/sources"
	bridge "github.com/googleapis/mcp-toolbox/internal/studio/jdbc"
	"github.com/googleapis/mcp-toolbox/internal/util/orderedmap"
	"go.opentelemetry.io/otel/trace"
)

const SourceType string = "jdbc"

var _ sources.SourceConfig = Config{}
var _ sources.SourceConfig = PresetConfig{}

// JDBCTable is the product-neutral schema representation returned by the bridge.
type JDBCTable struct {
	Name    string            `json:"name"`
	Type    string            `json:"type"`
	Columns []JDBCTableColumn `json:"columns"`
}

// JDBCTableColumn describes one JDBC column.
type JDBCTableColumn struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Nullable bool   `json:"nullable"`
	Primary  bool   `json:"primary"`
}

type presetSpec struct {
	protocol   string
	driverName string
	defaultPort string
}

var presetSpecs = map[string]presetSpec{
	"dameng":   {protocol: "dm", driverName: "jdbc:dm", defaultPort: "5236"},
	"kingbase": {protocol: "kingbase8", driverName: "jdbc:kingbase8", defaultPort: "54321"},
	"db2":      {protocol: "db2", driverName: "jdbc:db2", defaultPort: "50000"},
}

func init() {
	if !sources.Register(SourceType, newConfig) {
		panic(fmt.Sprintf("source type %q already registered", SourceType))
	}
	for product := range presetSpecs {
		id := product
		if !sources.Register(id, newPresetConfig(id)) {
			panic(fmt.Sprintf("source type %q already registered", id))
		}
	}
}

func newConfig(ctx context.Context, name string, decoder *yaml.Decoder) (sources.SourceConfig, error) {
	actual := Config{Name: name}
	if err := decoder.DecodeContext(ctx, &actual); err != nil {
		return nil, err
	}
	return actual, nil
}

func newPresetConfig(product string) sources.SourceConfigFactory {
	return func(ctx context.Context, name string, decoder *yaml.Decoder) (sources.SourceConfig, error) {
		actual := PresetConfig{Name: name, product: product}
		if err := decoder.DecodeContext(ctx, &actual); err != nil {
			return nil, err
		}
		if actual.Type != "" && actual.Type != product {
			return nil, fmt.Errorf("source type %q does not match product %q", actual.Type, product)
		}
		return actual, nil
	}
}

// Config is the generic JDBC source configuration retained for legacy sources.
// Launch program, bridge classpath, driver directory, driver jars and
// allowlists are administrator-managed and cannot be overridden here.
type Config struct {
	Name                string `yaml:"name" validate:"required"`
	Type                string `yaml:"type" validate:"required"`
	URL                 string `yaml:"url" validate:"required"`
	DriverClass         string `yaml:"driverClass" validate:"required"`
	User                string `yaml:"user"`
	Password            string `yaml:"password"`
	MaxRows             int    `yaml:"maxRows"`
	ReadOnly            bool   `yaml:"readOnly"`
	LoginTimeoutSeconds int    `yaml:"loginTimeoutSeconds"`
	QueryTimeout        string `yaml:"queryTimeout"`
}

func (r Config) SourceConfigType() string { return SourceType }

func (r Config) Initialize(ctx context.Context, tracer trace.Tracer) (sources.Source, error) {
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.URL)), "jdbc:") {
		return nil, fmt.Errorf("JDBC url must start with jdbc:")
	}
	if strings.TrimSpace(r.DriverClass) == "" {
		return nil, fmt.Errorf("JDBC 数据源必须指定管理员允许的驱动类")
	}
	timeout, err := parseQueryTimeout(r.QueryTimeout)
	if err != nil {
		return nil, err
	}
	client := bridge.New(bridge.Options{
		DriverClass:         strings.TrimSpace(r.DriverClass),
		URL:                 strings.TrimSpace(r.URL),
		User:                r.User,
		Password:            r.Password,
		MaxRows:             r.MaxRows,
		ReadOnly:            r.ReadOnly,
		LoginTimeoutSeconds: r.LoginTimeoutSeconds,
		QueryTimeout:        timeout,
	})
	openCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := client.Open(openCtx); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("unable to connect JDBC source: %w", err)
	}
	return &Source{config: r, sourceType: SourceType, readOnly: r.ReadOnly, client: client, queryTimeout: timeout}, nil
}

// PresetConfig configures a specific product backed by an administrator-
// installed JDBC preset. Users only provide the network endpoint and
// credentials; driver class/jar and target allowlists are deployment-managed.
type PresetConfig struct {
	Name                string `yaml:"name" validate:"required"`
	Type                string `yaml:"type" validate:"required"`
	Host                string `yaml:"host" validate:"required"`
	Port                string `yaml:"port"`
	Database            string `yaml:"database" validate:"required"`
	User                string `yaml:"user"`
	Password            string `yaml:"password"`
	MaxRows             int    `yaml:"maxRows"`
	ReadOnly            bool   `yaml:"readOnly"`
	LoginTimeoutSeconds int    `yaml:"loginTimeoutSeconds"`
	QueryTimeout        string `yaml:"queryTimeout"`

	product string
}

func (r PresetConfig) SourceConfigType() string {
	if r.product != "" {
		return r.product
	}
	return r.Type
}

func validateDatabaseName(db string) error {
	db = strings.TrimSpace(db)
	if db == "" || strings.ContainsAny(db, "/?;# \t\r\n\\") || strings.Contains(db, "..") {
		return fmt.Errorf("JDBC 数据库名称无效")
	}
	return nil
}

func buildPresetURL(product string, host, port, database string) (string, string, error) {
	spec, ok := presetSpecs[product]
	if !ok {
		return "", "", fmt.Errorf("unsupported JDBC preset product %q", product)
	}
	host = strings.TrimSpace(host)
	if host == "" || strings.ContainsAny(host, " /?#;@\\\t\r\n") {
		return "", "", fmt.Errorf("JDBC 主机地址无效")
	}
	port = strings.TrimSpace(port)
	if port == "" {
		port = spec.defaultPort
	}
	for _, r := range port {
		if r < '0' || r > '9' {
			return "", "", fmt.Errorf("JDBC 端口无效")
		}
	}
	if err := validateDatabaseName(database); err != nil {
		return "", "", err
	}
	addr := net.JoinHostPort(host, port)
	return fmt.Sprintf("%s://%s/%s", spec.driverName, addr, strings.TrimSpace(database)), port, nil
}

func (r PresetConfig) Initialize(ctx context.Context, tracer trace.Tracer) (sources.Source, error) {
	product := r.product
	if product == "" {
		product = r.Type
	}
	driverClass, err := bridge.DriverClassForPreset(product)
	if err != nil {
		return nil, err
	}
	url, port, err := buildPresetURL(product, r.Host, r.Port, r.Database)
	if err != nil {
		return nil, err
	}
	timeout, err := parseQueryTimeout(r.QueryTimeout)
	if err != nil {
		return nil, err
	}
	cfg := r
	cfg.product = product
	cfg.Type = product
	cfg.Port = port
	client := bridge.New(bridge.Options{
		DriverClass:         driverClass,
		URL:                 url,
		User:                r.User,
		Password:            r.Password,
		MaxRows:             r.MaxRows,
		ReadOnly:            r.ReadOnly,
		LoginTimeoutSeconds: r.LoginTimeoutSeconds,
		QueryTimeout:        timeout,
	})
	openCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := client.Open(openCtx); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("unable to connect JDBC source: %w", err)
	}
	return &Source{config: cfg, sourceType: product, readOnly: r.ReadOnly, client: client, queryTimeout: timeout}, nil
}

func parseQueryTimeout(raw string) (time.Duration, error) {
	timeout := 15 * time.Second
	if strings.TrimSpace(raw) != "" {
		parsed, err := time.ParseDuration(strings.TrimSpace(raw))
		if err != nil || parsed <= 0 {
			return 0, fmt.Errorf("invalid queryTimeout %q: expected duration such as 15s", raw)
		}
		timeout = parsed
	}
	return timeout, nil
}

var _ sources.Source = &Source{}

type Source struct {
	config       sources.SourceConfig
	sourceType   string
	readOnly     bool
	client       *bridge.Client
	queryTimeout time.Duration
}

func (s *Source) IsReadOnly() bool { return s.readOnly }

func (s *Source) SourceType() string { return s.sourceType }

func (s *Source) ToConfig() sources.SourceConfig { return s.config }

// RunSQL executes a parameterized JDBC query and converts rows to ordered maps.
func (s *Source) RunSQL(ctx context.Context, statement string, params []any) (any, error) {
	queryCtx := ctx
	var cancel context.CancelFunc
	if _, ok := ctx.Deadline(); !ok && s.queryTimeout > 0 {
		queryCtx, cancel = context.WithTimeout(ctx, s.queryTimeout)
		defer cancel()
	}
	result, err := s.client.Query(queryCtx, statement, params)
	if err != nil {
		return nil, fmt.Errorf("unable to execute JDBC query: %w", err)
	}
	out := make([]any, 0, len(result.Rows))
	for _, raw := range result.Rows {
		row := orderedmap.Row{}
		for i, col := range result.Columns {
			if i < len(raw) {
				row.Add(col, raw[i])
			} else {
				row.Add(col, nil)
			}
		}
		out = append(out, row)
	}
	return out, nil
}

// JDBCTables returns table and column metadata for the unified schema browser.
func (s *Source) JDBCTables(ctx context.Context) ([]JDBCTable, error) {
	tables, err := s.client.Schema(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]JDBCTable, 0, len(tables))
	for _, t := range tables {
		item := JDBCTable{Name: t.Name, Type: strings.ToLower(t.Type)}
		for _, c := range t.Columns {
			item.Columns = append(item.Columns, JDBCTableColumn{
				Name: c.Name, Type: c.Type, Nullable: c.Nullable, Primary: c.Primary,
			})
		}
		out = append(out, item)
	}
	return out, nil
}

// Close terminates the bridge process and releases the JDBC connection.
func (s *Source) Close() error {
	if s.client == nil {
		return nil
	}
	return s.client.Close()
}
