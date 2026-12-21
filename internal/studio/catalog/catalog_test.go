package catalog_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/googleapis/mcp-toolbox/internal/studio/catalog"
)

func TestCatalogContainsLegacyAndNewProducts(t *testing.T) {
	ids := []string{
		"mysql", "mariadb", "postgres", "sqlite", "clickhouse", "mongodb", "redis", "mssql",
		"starrocks", "doris", "jdbc", "dameng", "kingbase", "db2",
	}
	for _, id := range ids {
		p, ok := catalog.Get(id)
		if !ok {
			t.Fatalf("missing product %q", id)
		}
		if p.Type != id || p.Protocol == "" || p.Dialect == "" || p.Model == "" {
			t.Fatalf("incomplete product definition for %q: %+v", id, p)
		}
		if len(p.Fields) == 0 {
			t.Fatalf("product %q has no config fields", id)
		}
	}
	// New products reuse protocols without inheriting free execute permissions.
	if p, _ := catalog.Get("starrocks"); p.Protocol != "mysql" || slices.Contains(p.Capabilities, catalog.CapExecute) {
		t.Fatalf("unexpected starrocks definition: %+v", p)
	}
	if p, _ := catalog.Get("doris"); p.Protocol != "mysql" || slices.Contains(p.Capabilities, catalog.CapExecute) {
		t.Fatalf("unexpected doris definition: %+v", p)
	}
	if p, _ := catalog.Get("jdbc"); p.Protocol != "jdbc" || slices.Contains(p.Capabilities, catalog.CapExecute) {
		t.Fatalf("unexpected jdbc definition: %+v", p)
	}
	if p, _ := catalog.Get("cockroachdb"); p.Protocol != "postgres" || !slices.Contains(p.Capabilities, catalog.CapExecute) {
		t.Fatalf("postgres protocol reuse should preserve legacy cockroachdb capabilities: %+v", p)
	}
	if p, _ := catalog.Get("mariadb"); p.Protocol != "mysql" || p.DefaultPort != "3306" || !p.Installed {
		t.Fatalf("unexpected mariadb definition: %+v", p)
	}
	for _, id := range []string{"dameng", "kingbase", "db2"} {
		p, ok := catalog.Get(id)
		if !ok {
			t.Fatalf("missing planned product %q", id)
		}
		t.Setenv("TOOLBOX_JDBC_PRESETS", "")
		p, _ = catalog.Get(id)
		if p.Installed || p.Available {
			t.Fatalf("planned product %q should be uninstalled by default: %+v", id, p)
		}
		if p.UnavailableReason == "" {
			t.Fatalf("uninstalled product %q must expose an unavailable reason", id)
		}
	}
	for _, p := range catalog.Search("", "", "") {
		if p.Legacy || p.ID == "jdbc" {
			t.Fatalf("legacy generic JDBC must not appear as a selectable product: %+v", p)
		}
	}
}

func TestPolicyAndCallerIntersection(t *testing.T) {
	mysql, _ := catalog.Get("mysql")
	admin := catalog.AdminPermissions("admin")
	restricted := catalog.RestrictedPermissions("workspace_key", []string{"tool:debug"})

	if ops := catalog.AllowedOperations(mysql, catalog.Policy{}, admin); !slices.Contains(ops, catalog.CapExecute) {
		t.Fatalf("default policy should allow product capabilities, got %v", ops)
	}
	readOnly := catalog.Policy{ReadOnly: true}
	ops := catalog.AllowedOperations(mysql, readOnly, admin)
	for _, forbidden := range []catalog.Capability{catalog.CapExecute, catalog.CapOperate} {
		if slices.Contains(ops, forbidden) {
			t.Fatalf("read-only policy allowed %q: %v", forbidden, ops)
		}
	}
	for _, allowed := range []catalog.Capability{catalog.CapProbe, catalog.CapSchema, catalog.CapQuery} {
		if !slices.Contains(ops, allowed) {
			t.Fatalf("read-only policy should keep %q: %v", allowed, ops)
		}
	}
	if err := catalog.Authorize(mysql, readOnly, admin, catalog.CapExecute); err == nil {
		t.Fatal("read-only policy must deny execute")
	}
	if err := catalog.Authorize(mysql, catalog.Policy{}, restricted, catalog.CapExecute); err == nil {
		t.Fatal("restricted caller must not get free execute")
	}
	if err := catalog.Authorize(mysql, catalog.Policy{}, restricted, catalog.CapQuery); err != nil {
		t.Fatalf("restricted caller should be able to run parameterized query: %v", err)
	}
	// Denied list and allowed intersection.
	policy := catalog.Policy{AllowedOperations: []string{"probe", "schema", "query"}, DeniedOperations: []string{"query"}}
	ops = catalog.AllowedOperations(mysql, policy, admin)
	if slices.Contains(ops, catalog.CapQuery) || slices.Contains(ops, catalog.CapExecute) {
		t.Fatalf("policy intersection failed: %v", ops)
	}
	if err := policy.Validate(); err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
}

func TestProductsReusingProtocolDoNotInheritExecute(t *testing.T) {
	// Make the optional JDBC component resolve in this unit test.
	tmp := t.TempDir()
	javaPath := filepath.Join(tmp, "java")
	jarPath := filepath.Join(tmp, "jdbc-bridge.jar")
	driverDir := filepath.Join(tmp, "drivers")
	if err := os.MkdirAll(driverDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(javaPath, []byte("java"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jarPath, []byte("jar"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TOOLBOX_JDBC_JAVA", javaPath)
	t.Setenv("TOOLBOX_JDBC_BRIDGE_CLASSPATH", "")
	t.Setenv("TOOLBOX_JDBC_BRIDGE_JAR", jarPath)
	t.Setenv("TOOLBOX_JDBC_DRIVER_DIR", driverDir)
	t.Setenv("TOOLBOX_JDBC_ALLOWED_DRIVERS", "org.h2.Driver")
	t.Setenv("TOOLBOX_JDBC_ALLOWED_URL_PREFIXES", "jdbc:h2:mem:")
	t.Setenv("TOOLBOX_JDBC_ALLOWED_URL_OPTIONS", "")
	t.Setenv("TOOLBOX_JDBC_PRESETS", "")
	for _, id := range []string{"starrocks", "doris", "mariadb", "jdbc"} {
		p, _ := catalog.Get(id)
		if slices.Contains(p.Capabilities, catalog.CapExecute) || slices.Contains(p.Capabilities, catalog.CapOperate) {
			t.Fatalf("%s must not declare execute/operate: %v", id, p.Capabilities)
		}
		if err := catalog.Authorize(p, catalog.Policy{}, catalog.AdminPermissions("admin"), catalog.CapQuery); err != nil {
			t.Fatalf("%s should allow query: %v", id, err)
		}
		if catalog.OperationForToolType(id+"-sql") != catalog.CapQuery {
			t.Fatalf("%s-sql must map to query", id)
		}
	}
	// Preset-backed products become installed/available only with an admin preset.
	t.Setenv("TOOLBOX_JDBC_PRESETS", `{"db2":{"driverClass":"org.h2.Driver","driverJar":"h2-test.jar"}}`)
	if err := os.WriteFile(filepath.Join(driverDir, "h2-test.jar"), []byte("jar"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, _ := catalog.Get("db2"); !p.Installed || !p.Available {
		t.Fatalf("db2 should be installed and available with preset: %+v", p)
	}
}

func TestToolSemanticsReadOnlyAndUnknown(t *testing.T) {
	if sem := catalog.ToolPolicy("mystery-tool"); sem.Known || catalog.OperationForToolType("mystery-tool") != catalog.CapUnknown {
		t.Fatalf("unknown tool type must not default to query: %+v", sem)
	}
	mysql, _ := catalog.Get("mysql")
	restricted := catalog.RestrictedPermissions("workspace_key", []string{"tool:debug"})
	if err := catalog.AuthorizeTool(mysql, catalog.Policy{}, restricted, catalog.ToolPolicy("mysql-sql"), true); err != nil {
		t.Fatalf("verified SQL query should be allowed for restricted caller: %v", err)
	}
	if err := catalog.AuthorizeTool(mysql, catalog.Policy{}, restricted, catalog.ToolPolicy("mysql-sql"), false); err == nil {
		t.Fatal("unverified SQL query must be denied for restricted caller")
	}
	neo4j, _ := catalog.Get("neo4j")
	if err := catalog.AuthorizeTool(neo4j, catalog.Policy{ReadOnly: true}, catalog.AdminPermissions("admin"), catalog.ToolPolicy("neo4j-cypher"), true); err == nil {
		t.Fatal("Neo4j Cypher cannot be proven read-only and must be denied in read-only policy")
	}
	mongo, _ := catalog.Get("mongodb")
	if err := catalog.AuthorizeTool(mongo, catalog.Policy{ReadOnly: true}, catalog.AdminPermissions("admin"), catalog.ToolPolicy("mongodb-aggregate"), false); err == nil {
		t.Fatal("MongoDB aggregate requires source-level read-only enforcement")
	}
	if err := catalog.AuthorizeTool(mongo, catalog.Policy{ReadOnly: true}, catalog.AdminPermissions("admin"), catalog.ToolPolicy("mongodb-aggregate"), true); err != nil {
		t.Fatalf("enforced MongoDB aggregate should be allowed: %v", err)
	}
}

func TestOperationMapping(t *testing.T) {
	cases := map[string]catalog.Capability{
		"mysql-sql":            catalog.CapQuery,
		"mysql-execute-sql":    catalog.CapExecute,
		"mongodb-find":         catalog.CapQuery,
		"mongodb-insert-one":   catalog.CapOperate,
		"redis":                catalog.CapOperate,
		"http":                 catalog.CapOperate,
		"jdbc-sql":             catalog.CapQuery,
		"starrocks-sql":        catalog.CapQuery,
		"elasticsearch-esql":   catalog.CapQuery,
		"elasticsearch-execute-esql": catalog.CapExecute,
	}
	for toolType, want := range cases {
		if got := catalog.OperationForToolType(toolType); got != want {
			t.Errorf("OperationForToolType(%q)=%q want %q", toolType, got, want)
		}
	}
	if got := catalog.OperationForPrebuiltTool("execute_sql", "sqlite-execute-sql"); got != catalog.CapQuery {
		t.Fatalf("prebuilt execute_sql mapped to %q", got)
	}
	if sem := catalog.PrebuiltToolPolicy("execute_sql", "sqlite-execute-sql"); sem.ReadOnly != catalog.ReadOnlySQLVerified {
		t.Fatalf("prebuilt execute_sql readOnly=%q want %q", sem.ReadOnly, catalog.ReadOnlySQLVerified)
	}
	if got := catalog.OperationForPrebuiltTool("render_sql_chart", "sqlite-execute-sql"); got != catalog.CapQuery {
		t.Fatalf("prebuilt render_sql_chart mapped to %q", got)
	}
	if got := catalog.OperationForPrebuiltTool("custom_exec", "sqlite-execute-sql"); got != catalog.CapExecute {
		t.Fatalf("custom execute-sql mapped to %q want %q", got, catalog.CapExecute)
	}
	if got := catalog.OperationForPrebuiltTool("list_tables", "mysql-list-tables"); got != catalog.CapSchema {
		t.Fatalf("prebuilt list_tables mapped to %q", got)
	}
}

func TestDirectoryProductsAndCategories(t *testing.T) {
	for _, id := range []string{"kafka", "rabbitmq", "rocketmq", "pulsar", "mqtt", "influxdb", "tdengine", "etcd", "qdrant"} {
		p, ok := catalog.Get(id)
		if !ok {
			t.Fatalf("missing directory product %q", id)
		}
		if !p.Selectable || p.Legacy || p.Installed || p.Available {
			t.Fatalf("directory product %q should be selectable but uninstalled: %+v", id, p)
		}
		if p.UnavailableReason == "" {
			t.Fatalf("directory product %q must expose an unavailable reason", id)
		}
	}
	if got := len(catalog.Search("", "mq", "")); got < 5 {
		t.Fatalf("expected at least 5 message queue products, got %d", got)
	}
	cats := map[string]bool{}
	for _, cat := range catalog.Categories() {
		cats[cat.ID] = true
	}
	for _, id := range []string{"timeseries", "mq", "registry_config", "graph", "all"} {
		if !cats[id] {
			t.Fatalf("expected picker category %q, got %+v", id, catalog.Categories())
		}
	}
}

func TestSearchFilters(t *testing.T) {
	if res := catalog.Search("star", "", ""); len(res) != 1 || res[0].ID != "starrocks" {
		t.Fatalf("unexpected search result: %+v", res)
	}
	if res := catalog.Search("", "keyvalue", "schema"); len(res) == 0 || res[0].ID != "redis" {
		t.Fatalf("unexpected capability search: %+v", res)
	}
	if res := catalog.Search("", "relational", "query"); len(res) == 0 {
		t.Fatal("expected relational query-capable products")
	}
}

func TestJDBCAvailabilityReportsReasonWhenUnavailable(t *testing.T) {
	t.Setenv("TOOLBOX_JDBC_JAVA", "/definitely/not/a/java")
	t.Setenv("TOOLBOX_JDBC_BRIDGE_CLASSPATH", "")
	ok, reason := catalog.JDBCAvailability()
	if ok || reason == "" {
		t.Fatalf("expected unavailable JDBC with reason, got ok=%v reason=%q", ok, reason)
	}
}
