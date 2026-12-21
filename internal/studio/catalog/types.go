// Package catalog defines Database MCP Studio's product catalog, capability
// model, source policy and operation authorization rules. Products are the
// stable user-facing identity selected in the UI; protocol drivers and tool
// adapters are reused across products without editing generic routes or pages.
package catalog

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/googleapis/mcp-toolbox/internal/sources"
	jdbcctl "github.com/googleapis/mcp-toolbox/internal/studio/jdbc"
)

// Capability identifies a class of operation a product can support.
type Capability string

const (
	CapProbe   Capability = "probe"   // connection test / ping
	CapSchema  Capability = "schema"  // structure browsing (tables, collections, keys, indexes)
	CapQuery   Capability = "query"   // parameterized or safe read query
	CapExecute Capability = "execute" // arbitrary SQL / query execution
	CapOperate Capability = "operate" // non-SQL mutation / command
	CapUnknown Capability = "unknown" // unclassified tool type; never allowed
)

// AllCapabilities is the canonical ordering used in API responses.
var AllCapabilities = []Capability{CapProbe, CapSchema, CapQuery, CapExecute, CapOperate}

// ReadOnlyGuarantee describes whether a tool type can prove read-only
// semantics under a restricted execution context.
type ReadOnlyGuarantee string

const (
	ReadOnlyGuaranteed     ReadOnlyGuarantee = "guaranteed"
	ReadOnlySQLVerified    ReadOnlyGuarantee = "sql-verified"
	ReadOnlyConfigEnforced ReadOnlyGuarantee = "config-enforced"
	ReadOnlyUnverified     ReadOnlyGuarantee = "unverified"
)

// ToolSemantics separates the declared operation capability from read-only
// proof semantics for one tool type.
type ToolSemantics struct {
	ToolType  string
	Operation Capability
	ReadOnly  ReadOnlyGuarantee
	Known     bool
}

// Field describes one connection configuration field rendered by the Studio form.
type Field struct {
	Name        string   `json:"name"`
	Title       string   `json:"title"`
	Type        string   `json:"type"` // string, integer, boolean, text, array, json
	Required    bool     `json:"required"`
	Secret      bool     `json:"secret,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Default     any      `json:"default,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Description string   `json:"description,omitempty"`
}

// Category is a picker category with its visible product count.
type Category struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

// Product is the catalog entry for one selectable data source product.
type Product struct {
	ID                        string       `json:"id"`
	Type                      string       `json:"type"` // legacy source type identifier; equals ID for current products
	SourceType                string       `json:"sourceType,omitempty"`
	Label                     string       `json:"label"`
	Aliases                   []string     `json:"aliases,omitempty"`
	Description               string       `json:"description"`
	Category                  string       `json:"category"` // legacy single category for API compatibility
	CategoryLabel             string       `json:"categoryLabel"`
	Categories                []string     `json:"categories"` // picker category memberships
	Protocol                  string       `json:"protocol"`   // mysql | postgres | sqlite | clickhouse | mongodb | redis | jdbc | native | http
	Dialect                   string       `json:"dialect"`
	Driver                    string       `json:"driver"`
	Model                     string       `json:"model"` // sql | document | keyvalue | graph | search | http | custom
	DefaultPort               string       `json:"defaultPort,omitempty"`
	Fields                    []Field      `json:"fields"`
	Capabilities              []Capability `json:"capabilities"`
	ToolTypes                 []string     `json:"toolTypes,omitempty"`
	PrebuiltToolKeys          []string     `json:"prebuiltToolKeys,omitempty"`
	ReadOnlyVerification      bool         `json:"readOnlyVerification"`
	OptionalComponent         string       `json:"optionalComponent,omitempty"`
	InstallVersion            string       `json:"installVersion,omitempty"`
	Installed                 bool         `json:"installed"`
	Available                 bool         `json:"available"`
	UnavailableReason         string       `json:"unavailableReason,omitempty"`
	Selectable                bool         `json:"selectable"`
	Legacy                    bool         `json:"legacy,omitempty"`
	RequiresReadOnlyExecution bool         `json:"requiresReadOnlyExecution,omitempty"`

	// presetProduct marks products backed by administrator JDBC presets. Their
	// installed/available state comes from preset manifest + driver jar + env.
	presetProduct bool
}

// DefaultBundledProducts is the recommended default distribution driver list.
var DefaultBundledProducts = []string{
	"mysql", "postgres", "sqlite", "mssql", "oracle", "mariadb", "redis", "mongodb",
	"elasticsearch", "clickhouse", "tidb", "oceanbase", "starrocks", "doris",
}

// CategoryLabel returns the localized display label for a category.
func CategoryLabel(category string) string {
	switch category {
	case "common":
		return "常用"
	case "relational":
		return "关系型数据库"
	case "analytics":
		return "数仓分析"
	case "domestic":
		return "国产数据库"
	case "lightweight":
		return "轻量数据库"
	case "document":
		return "文档/缓存/检索"
	case "graph":
		return "图谱/向量"
	case "timeseries":
		return "时序数据库"
	case "mq":
		return "消息队列"
	case "registry_config":
		return "注册与配置"
	case "other":
		return "其他"
	case "all":
		return "全部"
	default:
		// legacy labels
		switch category {
		case "keyvalue":
			return "键值与宽列"
		case "api":
			return "接口"
		}
		return category
	}
}

var categoryOrder = []string{"common", "relational", "analytics", "domestic", "lightweight", "document", "graph", "timeseries", "mq", "registry_config", "other", "all"}

// OperationFromString validates a policy operation string.
func OperationFromString(raw string) (Capability, error) {
	c := Capability(strings.ToLower(strings.TrimSpace(raw)))
	for _, allowed := range AllCapabilities {
		if c == allowed {
			return c, nil
		}
	}
	return "", fmt.Errorf("unknown operation %q", raw)
}

// Policy is the per-source operation policy. The empty policy allows every
// operation a product supports (legacy behavior); ReadOnly restricts the
// source to read-only verified probe/schema/query operations.
type Policy struct {
	ReadOnly          bool     `json:"readOnly"`
	AllowedOperations []string `json:"allowedOperations,omitempty"`
	DeniedOperations  []string `json:"deniedOperations,omitempty"`
}

// ParsePolicy parses a stored PolicyJSON value. Empty/invalid JSON yields the
// permissive legacy default so existing rows keep working after upgrade.
func ParsePolicy(raw string) Policy {
	var p Policy
	if strings.TrimSpace(raw) == "" {
		return p
	}
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return Policy{}
	}
	return p.Normalize()
}

// Normalize trims and validates operation names; unknown entries are ignored
// so stale policies cannot block every operation unexpectedly.
func (p Policy) Normalize() Policy {
	var out Policy
	out.ReadOnly = p.ReadOnly
	for _, s := range p.AllowedOperations {
		if c, err := OperationFromString(s); err == nil {
			out.AllowedOperations = append(out.AllowedOperations, string(c))
		}
	}
	for _, s := range p.DeniedOperations {
		if c, err := OperationFromString(s); err == nil {
			out.DeniedOperations = append(out.DeniedOperations, string(c))
		}
	}
	out.AllowedOperations = dedupeStrings(out.AllowedOperations)
	out.DeniedOperations = dedupeStrings(out.DeniedOperations)
	return out
}

// Validate checks that policy operation names are known and consistent.
func (p Policy) Validate() error {
	if p.ReadOnly && len(p.AllowedOperations) > 0 {
		for _, raw := range p.AllowedOperations {
			c, err := OperationFromString(raw)
			if err != nil {
				return err
			}
			if c != CapProbe && c != CapSchema && c != CapQuery {
				return fmt.Errorf("readOnly source policy cannot allow operation %q", c)
			}
		}
	}
	for _, raw := range p.AllowedOperations {
		if _, err := OperationFromString(raw); err != nil {
			return err
		}
	}
	for _, raw := range p.DeniedOperations {
		if _, err := OperationFromString(raw); err != nil {
			return err
		}
	}
	return nil
}

// JSON returns the canonical JSON encoding of the policy.
func (p Policy) JSON() string {
	b, _ := json.Marshal(p.Normalize())
	return string(b)
}

// Permissions captures the caller-specific restrictions enforced by every
// entry point (Studio API, management agent tools and published MCP runtime).
type Permissions struct {
	Kind      string   // admin | legacy_admin | workspace_key | agent | endpoint
	Scopes    []string // workspace API key scopes
	ReadOnly  bool     // execution must be read-only (debug/test/agent)
	Admin     bool     // privileged Studio administrator
	Endpoint  string   // endpoint slug for MCP runtime
	AllowExec bool     // internal runtime execution after publish validation
}

// AdminPermissions returns unrestricted permissions.
func AdminPermissions(kind string) Permissions {
	if kind == "" {
		kind = "admin"
	}
	return Permissions{Kind: kind, Admin: true}
}

// RestrictedPermissions returns permissions for workspace key / management agent callers.
func RestrictedPermissions(kind string, scopes []string) Permissions {
	return Permissions{Kind: kind, Scopes: slices.Clone(scopes), ReadOnly: true}
}

// RequiresReadOnly reports whether an execution context is restricted to
// provably read-only operations.
func RequiresReadOnly(policy Policy, perms Permissions) bool {
	if policy.ReadOnly {
		return true
	}
	return !perms.Admin && perms.ReadOnly
}

// AllowedOperations computes the effective capability intersection of product,
// source policy and caller permissions.
func AllowedOperations(p Product, policy Policy, perms Permissions) []Capability {
	if !p.Installed || !p.Available {
		return []Capability{}
	}
	var out []Capability
	for _, cap := range p.Capabilities {
		if !productAllows(p, policy, cap) {
			continue
		}
		if callerAllows(p, policy, perms, cap) {
			out = append(out, cap)
		}
	}
	return out
}

func productAllows(p Product, policy Policy, cap Capability) bool {
	if !p.Installed || !p.Available {
		return false
	}
	if cap == CapUnknown || !slices.Contains(p.Capabilities, cap) {
		return false
	}
	if policy.ReadOnly && (cap == CapExecute || cap == CapOperate) {
		return false
	}
	if len(policy.AllowedOperations) > 0 && !slices.Contains(policy.AllowedOperations, string(cap)) {
		return false
	}
	if slices.Contains(policy.DeniedOperations, string(cap)) {
		return false
	}
	return true
}

func callerAllows(p Product, policy Policy, perms Permissions, cap Capability) bool {
	if cap == CapUnknown {
		return false
	}
	if perms.Admin {
		return true
	}
	if perms.Kind == "" || perms.Kind == "workspace_key" || perms.Kind == "agent" {
		switch cap {
		case CapProbe, CapSchema:
			return true
		case CapQuery:
			return true
		case CapExecute:
			return p.ReadOnlyVerification && !perms.ReadOnly
		case CapOperate:
			return false
		}
	}
	if perms.ReadOnly {
		if cap == CapExecute || cap == CapOperate {
			if cap == CapExecute && p.ReadOnlyVerification {
				return true
			}
			return false
		}
	}
	return true
}

// Authorize verifies a single operation against product, policy and caller.
func Authorize(p Product, policy Policy, perms Permissions, op Capability) error {
	if !p.Installed {
		return fmt.Errorf("%s", jdbcctl.UninstalledMessage)
	}
	if !p.Available {
		reason := p.UnavailableReason
		if reason == "" {
			reason = "product is unavailable in this deployment"
		}
		return fmt.Errorf("product %q is not available: %s", p.ID, reason)
	}
	if op == CapUnknown || !slices.Contains(p.Capabilities, op) {
		return fmt.Errorf("product %q does not support operation %q", p.ID, op)
	}
	if !productAllows(p, policy, op) {
		return fmt.Errorf("source policy does not allow operation %q on product %q", op, p.ID)
	}
	if !callerAllows(p, policy, perms, op) {
		return fmt.Errorf("caller is not permitted to perform operation %q on product %q", op, p.ID)
	}
	return nil
}

// AuthorizeTool verifies a tool execution including read-only proof semantics.
// readOnlySatisfied must be true when the caller has verified an SQL statement
// or enforced Mongo aggregate read-only configuration.
func AuthorizeTool(p Product, policy Policy, perms Permissions, semantics ToolSemantics, readOnlySatisfied bool) error {
	if !semantics.Known || semantics.Operation == CapUnknown {
		return fmt.Errorf("unknown tool operation for %q", semantics.ToolType)
	}
	if err := Authorize(p, policy, perms, semantics.Operation); err != nil {
		return err
	}
	if semantics.Operation == CapQuery && RequiresReadOnly(policy, perms) {
		switch semantics.ReadOnly {
		case ReadOnlyGuaranteed:
			return nil
		case ReadOnlySQLVerified:
			if !p.ReadOnlyVerification {
				return fmt.Errorf("product %q cannot prove read-only SQL semantics", p.ID)
			}
			if !readOnlySatisfied {
				return fmt.Errorf("tool %q requires read-only SQL verification in restricted execution", semantics.ToolType)
			}
		case ReadOnlyConfigEnforced:
			if !readOnlySatisfied {
				return fmt.Errorf("tool %q requires source-level read-only enforcement", semantics.ToolType)
			}
		default:
			return fmt.Errorf("tool %q cannot prove read-only semantics and is denied in restricted execution", semantics.ToolType)
		}
	}
	return nil
}

func unknownSemantics(toolType string) ToolSemantics {
	return ToolSemantics{ToolType: toolType, Operation: CapUnknown, ReadOnly: ReadOnlyUnverified, Known: false}
}

// ToolPolicy returns explicit operation and read-only semantics for a tool
// type. Unknown tool types are denied, never defaulted to query.
func ToolPolicy(toolType string) ToolSemantics {
	t := strings.ToLower(strings.TrimSpace(toolType))
	sem := ToolSemantics{ToolType: t, Known: true}
	switch t {
	case "mongodb-find", "mongodb-find-one":
		sem.Operation, sem.ReadOnly = CapQuery, ReadOnlyGuaranteed
	case "mongodb-aggregate":
		sem.Operation, sem.ReadOnly = CapQuery, ReadOnlyConfigEnforced
	case "mongodb-insert-one", "mongodb-insert-many", "mongodb-update-one", "mongodb-update-many",
		"mongodb-delete-one", "mongodb-delete-many", "redis", "valkey", "http":
		sem.Operation, sem.ReadOnly = CapOperate, ReadOnlyUnverified
	case "neo4j-cypher", "falkordb-cypher", "dgraph-dql", "cassandra-cql", "scylladb-cql",
		"couchbase-sql", "elasticsearch-esql":
		sem.Operation, sem.ReadOnly = CapQuery, ReadOnlyUnverified
	default:
		switch {
		case strings.Contains(t, "execute"):
			sem.Operation, sem.ReadOnly = CapExecute, ReadOnlyUnverified
		case strings.HasSuffix(t, "-sql"):
			sem.Operation, sem.ReadOnly = CapQuery, ReadOnlySQLVerified
		default:
			return unknownSemantics(t)
		}
	}
	return sem
}

// OperationForToolType returns the declared operation for known tool types and
// CapUnknown for unclassified types.
func OperationForToolType(toolType string) Capability {
	sem := ToolPolicy(toolType)
	if !sem.Known {
		return CapUnknown
	}
	return sem.Operation
}

var prebuiltSchemaTools = map[string]bool{
	"list_tables": true, "list_views": true, "list_databases": true,
}

var prebuiltReadOnlyTools = map[string]bool{
	"get_query_plan": true, "list_active_queries": true, "list_locks": true, "list_all_locks": true,
	"long_running_transactions": true, "replication_stats": true, "list_table_stats": true,
	"list_tables_missing_unique_indexes": true, "list_table_fragmentation": true, "show_query_stats": true,
	"list_available_extensions": true, "list_installed_extensions": true,
	"list_autovacuum_configurations": true, "list_memory_configurations": true,
	"list_top_bloated_tables": true, "list_replication_slots": true, "get_database_object_source_code": true,
	"list_schemas": true, "list_sequences": true, "list_stored_procedure": true, "list_triggers": true,
	"list_roles": true, "list_indexes": true, "list_tablespaces": true, "list_publication_tables": true,
	"list_pg_settings": true, "list_query_stats": true, "list_database_stats": true,
	"list_invalid_indexes": true, "database_overview": true, "get_column_cardinality": true,
}

// PrebuiltToolPolicy classifies upstream prebuilt tool bindings explicitly.
func PrebuiltToolPolicy(toolName, toolType string) ToolSemantics {
	name := strings.ToLower(strings.TrimSpace(toolName))
	raw := strings.ToLower(strings.TrimSpace(toolType))
	base := ToolSemantics{ToolType: raw, Known: true}
	if name == "" {
		name = raw
	}
	if name == "render_sql_chart" {
		base.Operation, base.ReadOnly = CapQuery, ReadOnlySQLVerified
		return base
	}
	if name == "execute_sql" || strings.Contains(raw, "execute-sql") {
		base.Operation, base.ReadOnly = CapExecute, ReadOnlyUnverified
		return base
	}
	if prebuiltSchemaTools[name] {
		base.Operation, base.ReadOnly = CapSchema, ReadOnlyGuaranteed
		return base
	}
	if prebuiltReadOnlyTools[name] {
		base.Operation, base.ReadOnly = CapQuery, ReadOnlyGuaranteed
		return base
	}
	return unknownSemantics(raw)
}

// OperationForPrebuiltTool returns the declared operation or CapUnknown.
func OperationForPrebuiltTool(toolName, toolType string) Capability {
	sem := PrebuiltToolPolicy(toolName, toolType)
	if !sem.Known {
		return CapUnknown
	}
	return sem.Operation
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// JDBCAvailability reports whether the generic JDBC adapter can run under the
// current administrator configuration (Java, bridge, driver dir, allowlists).
func JDBCAvailability() (bool, string) {
	return jdbcctl.DeploymentStatus()
}

// refreshProductStatus resolves distribution installation and runtime
// dependency status dynamically so adding/removing a driver package enables or
// disables the product without frontend changes.
func refreshProductStatus(p Product) Product {
	if p.SourceType == "" {
		p.SourceType = p.ID
	}
	switch {
	case p.ID == "jdbc":
		p.Selectable = false
		p.Legacy = true
		p.Installed = sources.IsRegistered(SourceTypeOf(p))
		p.Available, p.UnavailableReason = jdbcctl.DeploymentStatus()
		if !p.Installed {
			p.Available = false
			p.UnavailableReason = jdbcctl.UninstalledMessage
		}
	case p.presetProduct:
		installed, available, reason := jdbcctl.PresetStatus(p.ID)
		p.InstallVersion = jdbcctl.InstallVersion(p.ID)
		p.Installed = installed
		p.Available = installed && available
		p.UnavailableReason = reason
		if !installed {
			p.UnavailableReason = jdbcctl.UninstalledMessage
		}
		p.Selectable = true
	default:
		p.Installed = sources.IsRegistered(p.SourceType)
		p.Selectable = true
		if !p.Installed {
			p.Available = false
			p.UnavailableReason = jdbcctl.UninstalledMessage
		} else {
			p.Available = true
			p.UnavailableReason = ""
		}
	}
	if p.SourceType == "" {
		p.SourceType = p.ID
	}
	return p
}

// SourceTypeOf returns the source implementation type for a product.
func SourceTypeOf(p Product) string {
	if p.SourceType != "" {
		return p.SourceType
	}
	return p.ID
}
