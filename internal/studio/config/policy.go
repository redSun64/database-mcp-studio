package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/googleapis/mcp-toolbox/internal/studio/catalog"
	jdbcctl "github.com/googleapis/mcp-toolbox/internal/studio/jdbc"
	"github.com/googleapis/mcp-toolbox/internal/studio/sqlguard"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
)

// LegacyJDBCMigrationMessage is returned while a stored JDBC source still
// contains launch parameters that are now managed by deployment admins.
const LegacyJDBCMigrationMessage = "该 JDBC 数据源包含旧版启动参数（java/bridgeClasspath/driverDir/driverJar），已改由部署管理员控制；请管理员确认迁移旧配置后再保存、测试或发布。"

var legacyJDBCFieldNames = []string{"java", "bridgeClasspath", "driverDir", "driverJar"}

// LegacyJDBCFields returns which forbidden legacy launch keys are present.
// Keys are checked directly and are never silently stripped.
func LegacyJDBCFields(raw map[string]any) []string {
	var found []string
	for _, key := range legacyJDBCFieldNames {
		if _, exists := raw[key]; exists {
			found = append(found, key)
		}
	}
	return found
}

// HasLegacyJDBCConfig reports whether a raw source config contains legacy
// JDBC launch parameters.
func HasLegacyJDBCConfig(raw map[string]any) bool {
	return len(LegacyJDBCFields(raw)) > 0
}

// SourceLegacyJDBCFields inspects a stored source's JSON keys without needing
// decryption (field names remain visible in encrypted configs).
func SourceLegacyJDBCFields(src store.Source) []string {
	if src.Type != "jdbc" && src.ProductID != "jdbc" {
		return nil
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(src.ConfigJSON), &raw); err != nil {
		return nil
	}
	return LegacyJDBCFields(raw)
}

// SourceProductStatus returns the product/policy and migration state for a
// stored source for listing/status purposes.
func SourceProductStatus(src store.Source) (catalog.Product, catalog.Policy, bool, string) {
	productID := strings.TrimSpace(src.ProductID)
	if productID == "" {
		productID = src.Type
	}
	p, ok := catalog.Get(productID)
	policy := catalog.ParsePolicy(src.PolicyJSON)
	migrationReason := ""
	if ok && (src.Type == "jdbc" || productID == "jdbc") && len(SourceLegacyJDBCFields(src)) > 0 {
		migrationReason = LegacyJDBCMigrationMessage
	}
	if !ok {
		return catalog.Product{}, policy, migrationReason != "", migrationReason
	}
	return p, policy, migrationReason != "", migrationReason
}

func sourceProductAndPolicy(src store.Source) (catalog.Product, catalog.Policy, bool) {
	productID := strings.TrimSpace(src.ProductID)
	if productID == "" {
		productID = src.Type
	}
	p, ok := catalog.Get(productID)
	policy := catalog.ParsePolicy(src.PolicyJSON)
	if !ok && productID != src.Type {
		p, ok = catalog.Get(src.Type)
	}
	return p, policy, ok
}

// ValidateProductMapping checks that the catalog product exists and owns the
// declared underlying source implementation type. Legitimate protocol reuse is
// expressed by the product's SourceType field, not arbitrary mismatches.
func ValidateProductMapping(productID, sourceType string) (catalog.Product, error) {
	productID = strings.TrimSpace(productID)
	sourceType = strings.TrimSpace(sourceType)
	if productID == "" {
		productID = sourceType
	}
	if sourceType == "" {
		sourceType = productID
	}
	p, ok := catalog.Get(productID)
	if !ok {
		return catalog.Product{}, fmt.Errorf("unknown data source product %q", productID)
	}
	if p.SourceType != "" && p.SourceType != sourceType {
		return catalog.Product{}, fmt.Errorf("product %q is not compatible with source type %q", productID, sourceType)
	}
	return p, nil
}

// ValidateProductForCreate enforces catalog install/availability rules on new
// sources/imports/draft tests. Generic JDBC is legacy-only and not selectable.
func ValidateProductForCreate(productID, sourceType string) (catalog.Product, error) {
	p, err := ValidateProductMapping(productID, sourceType)
	if err != nil {
		return p, err
	}
	if !p.Selectable || p.Legacy {
		return p, fmt.Errorf("product %q 不可作为新建数据源类型，请选择具体数据库产品或管理员预设驱动", p.ID)
	}
	if !p.Installed {
		return p, errors.New(jdbcctl.UninstalledMessage)
	}
	if !p.Available {
		reason := p.UnavailableReason
		if reason == "" {
			reason = "product is unavailable"
		}
		return p, errors.New(reason)
	}
	return p, nil
}

// ValidateProductForUse enforces install/availability on existing sources for
// test, import update, publish and invocation paths.
func ValidateProductForUse(productID, sourceType string) (catalog.Product, error) {
	p, err := ValidateProductMapping(productID, sourceType)
	if err != nil {
		return p, err
	}
	if !p.Installed {
		return p, errors.New(jdbcctl.UninstalledMessage)
	}
	if !p.Available {
		reason := p.UnavailableReason
		if reason == "" {
			reason = "product is unavailable"
		}
		return p, errors.New(reason)
	}
	return p, nil
}

// ValidateStoredSourceConfig validates a source's product mapping, policy,
// installation/dependency status, and legacy JDBC migration state using its
// decrypted configuration map.
func ValidateStoredSourceConfig(src store.Source, raw map[string]any, forPublish bool) error {
	productID := strings.TrimSpace(src.ProductID)
	if productID == "" {
		productID = src.Type
	}
	p, policy, ok := sourceProductAndPolicy(src)
	if !ok {
		return fmt.Errorf("source %q references unknown data source product %q", src.Name, productID)
	}
	if p.SourceType != "" && p.SourceType != src.Type {
		return fmt.Errorf("source %q product %q is not compatible with source type %q", src.Name, p.ID, src.Type)
	}
	if err := policy.Validate(); err != nil {
		return fmt.Errorf("source %q policy: %w", src.Name, err)
	}
	if (src.Type == "jdbc" || productID == "jdbc") && HasLegacyJDBCConfig(raw) {
		return fmt.Errorf("source %q: %s", src.Name, LegacyJDBCMigrationMessage)
	}
	if !p.Installed {
		return fmt.Errorf("source %q product %q: %s", src.Name, p.ID, jdbcctl.UninstalledMessage)
	}
	if !p.Available {
		reason := p.UnavailableReason
		if reason == "" {
			reason = "product is unavailable"
		}
		return fmt.Errorf("source %q product %q is unavailable: %s", src.Name, p.ID, reason)
	}
	if forPublish {
		// publish/build uses the same rules as use; kept explicit for clarity.
		if p.SourceType != "" && p.SourceType != src.Type {
			return fmt.Errorf("source %q product mapping mismatch", src.Name)
		}
	}
	return nil
}

func validateSourceProduct(src store.Source) error {
	productID := strings.TrimSpace(src.ProductID)
	if productID == "" {
		productID = src.Type
	}
	p, ok := catalog.Get(productID)
	if !ok {
		return nil // Unknown legacy type handled by source decoder; catalog rejects API writes.
	}
	policy := catalog.ParsePolicy(src.PolicyJSON)
	if err := policy.Validate(); err != nil {
		return fmt.Errorf("source %q policy: %w", src.Name, err)
	}
	if p.SourceType != "" && p.SourceType != src.Type {
		return fmt.Errorf("source %q product %q is not compatible with source type %q", src.Name, p.ID, src.Type)
	}
	if !p.Installed {
		return fmt.Errorf("source %q product %q: %s", src.Name, p.ID, jdbcctl.UninstalledMessage)
	}
	if !p.Available {
		reason := p.UnavailableReason
		if reason == "" {
			reason = "product is unavailable"
		}
		return fmt.Errorf("source %q product %q is unavailable: %s", src.Name, p.ID, reason)
	}
	return nil
}

var sqlTemplatePattern = regexp.MustCompile(`\{\{[^{}]*\}\}`)

var mongoWriteStageKey = regexp.MustCompile(`["']\$(out|merge)["']\s*:`)

func mongoPipelineHasWriteStage(payload string) bool {
	var stages []map[string]json.RawMessage
	if err := json.Unmarshal([]byte(payload), &stages); err != nil {
		// The driver rechecks rendered stages after template substitution.
		return mongoWriteStageKey.MatchString(payload)
	}
	for _, stage := range stages {
		for key := range stage {
			if key == "$out" || key == "$merge" {
				return true
			}
		}
	}
	return false
}

// EnforceReadOnlyToolConfig applies static source-level read-only enforcement
// for tools that support it (currently MongoDB aggregate).
func EnforceReadOnlyToolConfig(toolType string, raw map[string]any) error {
	if !strings.EqualFold(strings.TrimSpace(toolType), "mongodb-aggregate") {
		return nil
	}
	if raw == nil {
		return errors.New("missing MongoDB aggregate configuration")
	}
	if payload, _ := raw["pipelinePayload"].(string); mongoPipelineHasWriteStage(payload) {
		return fmt.Errorf("MongoDB aggregate pipeline contains $out/$merge and is not allowed in read-only execution")
	}
	raw["readOnly"] = true
	return nil
}

func sqlDialectForTool(toolType string) string {
	return sqlguard.DialectForToolType(toolType)
}

// validateSQLToolReadOnly validates the configured statement and template
// parameter whitelist for read-only SQL tools.
func validateSQLToolReadOnly(toolType, toolName string, rawConfig map[string]any) error {
	dialect := sqlDialectForTool(toolType)
	if rawTemplate, exists := rawConfig["templateParameters"]; exists {
		if err := sqlguard.ValidateReadOnlyTemplateParameters(rawTemplate, dialect); err != nil {
			return fmt.Errorf("tool %q violates read-only rules: %w", toolName, err)
		}
	}
	stmt, _ := rawConfig["statement"].(string)
	if strings.TrimSpace(stmt) != "" {
		sanitized := sqlTemplatePattern.ReplaceAllString(stmt, "1")
		if err := sqlguard.ValidateReadOnlySQL(dialect, sanitized); err != nil {
			return fmt.Errorf("tool %q violates read-only rules: %w", toolName, err)
		}
	}
	return nil
}

// prepareToolForPolicy mutates rawConfig in memory only when source-level
// read-only enforcement is required (MongoDB aggregate), validates semantics
// and returns whether read-only proof was satisfied.
func prepareToolForPolicy(src store.Source, toolType, toolName string, rawConfig map[string]any, perms catalog.Permissions, prebuilt bool) (catalog.ToolSemantics, bool, error) {
	if len(SourceLegacyJDBCFields(src)) > 0 {
		return catalog.ToolSemantics{}, false, fmt.Errorf("source %q: %s", src.Name, LegacyJDBCMigrationMessage)
	}
	p, policy, ok := sourceProductAndPolicy(src)
	if !ok {
		return catalog.ToolSemantics{}, false, fmt.Errorf("source %q references unknown data source product", src.Name)
	}
	if _, err := ValidateProductForUse(sourceProductIDForConfig(src), src.Type); err != nil {
		return catalog.ToolSemantics{}, false, err
	}
	if err := policy.Validate(); err != nil {
		return catalog.ToolSemantics{}, false, fmt.Errorf("source %q policy: %w", src.Name, err)
	}
	var sem catalog.ToolSemantics
	if prebuilt {
		sem = catalog.PrebuiltToolPolicy(toolName, toolType)
	} else {
		sem = catalog.ToolPolicy(toolType)
	}
	if !sem.Known {
		return sem, false, fmt.Errorf("unknown tool operation for tool type %q", toolType)
	}
	restricted := catalog.RequiresReadOnly(policy, perms)
	readOnlySatisfied := false
	if sem.Operation == catalog.CapQuery && restricted {
		switch sem.ReadOnly {
		case catalog.ReadOnlyGuaranteed:
			readOnlySatisfied = true
		case catalog.ReadOnlySQLVerified:
			if !p.ReadOnlyVerification {
				return sem, false, fmt.Errorf("product %q cannot prove read-only SQL semantics", p.ID)
			}
			if prebuilt && strings.EqualFold(strings.TrimSpace(toolName), RenderSQLChartToolName) {
				// render_sql_chart has no static statement: SQL is supplied at runtime and guarded
				// by sqlguard.ValidateReadOnlySQL in Invoke(). Require explicit readOnly: true.
				if ro, _ := rawConfig["readOnly"].(bool); !ro {
					return sem, false, fmt.Errorf("tool %q requires readOnly: true in read-only execution", toolName)
				}
				readOnlySatisfied = true
				break
			}
			if strings.HasSuffix(toolType, "-sql") {
				if err := validateSQLToolReadOnly(toolType, toolName, rawConfig); err != nil {
					return sem, false, err
				}
			}
			readOnlySatisfied = true
		case catalog.ReadOnlyConfigEnforced:
			if err := EnforceReadOnlyToolConfig(toolType, rawConfig); err != nil {
				return sem, false, fmt.Errorf("tool %q: %w", toolName, err)
			}
			readOnlySatisfied = true
		default:
			return sem, false, fmt.Errorf("tool %q cannot prove read-only semantics and is denied in restricted execution", toolType)
		}
	} else if sem.Operation == catalog.CapQuery && sem.ReadOnly == catalog.ReadOnlySQLVerified && strings.HasSuffix(toolType, "-sql") {
		// Products without free-execute capability enforce read-only statements
		// on parameterized query tools even under the default policy.
		if !slices.Contains(p.Capabilities, catalog.CapExecute) {
			if err := validateSQLToolReadOnly(toolType, toolName, rawConfig); err != nil {
				return sem, false, err
			}
			readOnlySatisfied = true
		}
	}
	if err := catalog.AuthorizeTool(p, policy, perms, sem, readOnlySatisfied); err != nil {
		return sem, readOnlySatisfied, fmt.Errorf("tool %q: %w", toolName, err)
	}
	return sem, readOnlySatisfied, nil
}

// validateToolOperation enforces product capability + source policy for a tool
// config at publish/build time. The same catalog rules are used by API debug.
func validateToolOperation(src store.Source, toolType, toolName string, rawConfig map[string]any, prebuilt bool) error {
	_, _, err := prepareToolForPolicy(src, toolType, toolName, rawConfig, catalog.AdminPermissions("publish"), prebuilt)
	return err
}

// ValidateToolPolicy exposes the unified tool/product/policy check to API
// write paths so saving a tool rejects configurations that publishing would
// refuse, keeping every entry point on the same rules.
func ValidateToolPolicy(src store.Source, toolType, toolName string, rawConfig map[string]any) error {
	return validateToolOperation(src, toolType, toolName, rawConfig, false)
}

// ValidateToolPolicyForCaller applies the same checks using the caller's
// permissions instead of publish-level admin permissions.
func ValidateToolPolicyForCaller(src store.Source, toolType, toolName string, rawConfig map[string]any, perms catalog.Permissions) error {
	_, _, err := prepareToolForPolicy(src, toolType, toolName, rawConfig, perms, false)
	return err
}

func sourceProductIDForConfig(src store.Source) string {
	if id := strings.TrimSpace(src.ProductID); id != "" {
		return id
	}
	return strings.TrimSpace(src.Type)
}

// PrepareToolConfigForExecution checks a tool execution request against the
// stored source's product/policy and caller permissions. It mutates rawConfig
// in memory when read-only enforcement requires it (MongoDB aggregate).
func PrepareToolConfigForExecution(src store.Source, toolType string, perms catalog.Permissions, rawConfig map[string]any) (catalog.ToolSemantics, bool, error) {
	return prepareToolForPolicy(src, toolType, "execution", rawConfig, perms, false)
}

// ValidateToolSemantics checks an execution with no stored source (for example
// legacy callers that only pass a tool config) using the metrics of the tool.
func ValidateToolSemantics(p catalog.Product, policy catalog.Policy, perms catalog.Permissions, toolType string, rawConfig map[string]any) (catalog.ToolSemantics, bool, error) {
	sem := catalog.ToolPolicy(toolType)
	if !sem.Known {
		return sem, false, fmt.Errorf("unknown tool operation for tool type %q", toolType)
	}
	restricted := catalog.RequiresReadOnly(policy, perms)
	readOnlySatisfied := false
	if sem.Operation == catalog.CapQuery && restricted {
		switch sem.ReadOnly {
		case catalog.ReadOnlyGuaranteed:
			readOnlySatisfied = true
		case catalog.ReadOnlySQLVerified:
			if !p.ReadOnlyVerification {
				return sem, false, fmt.Errorf("product %q cannot prove read-only SQL semantics", p.ID)
			}
			if strings.HasSuffix(toolType, "-sql") {
				if err := validateSQLToolReadOnly(toolType, "execution", rawConfig); err != nil {
					return sem, false, err
				}
			}
			readOnlySatisfied = true
		case catalog.ReadOnlyConfigEnforced:
			if err := EnforceReadOnlyToolConfig(toolType, rawConfig); err != nil {
				return sem, false, err
			}
			readOnlySatisfied = true
		default:
			return sem, false, fmt.Errorf("tool %q cannot prove read-only semantics and is denied in restricted execution", toolType)
		}
	}
	if err := catalog.AuthorizeTool(p, policy, perms, sem, readOnlySatisfied); err != nil {
		return sem, readOnlySatisfied, err
	}
	return sem, readOnlySatisfied, nil
}

// applyReadOnlySourceConfig pushes a read-only source policy down into driver
// settings where supported, so published MCP runtime connections enforce the
// same restriction as debug/test connections.
func applyReadOnlySourceConfig(src store.Source, raw map[string]any) {
	policy := catalog.ParsePolicy(src.PolicyJSON)
	if !policy.ReadOnly {
		return
	}
	switch src.Type {
	case "postgres":
		params, _ := raw["queryParams"].(map[string]any)
		if params == nil {
			params = map[string]any{}
		}
		params["default_transaction_read_only"] = "on"
		raw["queryParams"] = params
	case "mysql", "mariadb":
		params, _ := raw["queryParams"].(map[string]any)
		if params == nil {
			params = map[string]any{}
		}
		params["transaction_read_only"] = "1"
		raw["queryParams"] = params
	case "jdbc":
		raw["readOnly"] = true
	}
}

func sourceByID(snap store.TenantSnapshot, tenantID, name string) (store.Source, bool) {
	for _, s := range snap.Sources {
		if s.Name == name {
			return s, true
		}
	}
	return store.Source{}, false
}
