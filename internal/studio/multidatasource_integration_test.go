package studio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/googleapis/mcp-toolbox/internal/log"
	"github.com/googleapis/mcp-toolbox/internal/studio/crypto"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/doris"
	srcjdbc "github.com/googleapis/mcp-toolbox/internal/sources/jdbc"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/mysql"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/postgres"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/starrocks"
	"github.com/googleapis/mcp-toolbox/internal/studio"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mysql/mysqlexecutesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mysql/mysqlsql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgresexecutesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgressql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/product/sql"
	"go.opentelemetry.io/otel/trace/noop"
)

func studioRepoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve caller path")
	}
	dir := filepath.Dir(file)
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	t.Fatal("go.mod not found")
	return ""
}

func jdbcStudioArtifacts(t *testing.T) (root, h2Jar, bridgeJar, driverDir string) {
	t.Helper()
	root = studioRepoRoot(t)
	h2Jar = filepath.Join(root, "jdbc-drivers", "h2-2.3.232.jar")
	if _, err := os.Stat(h2Jar); err != nil {
		t.Skipf("H2 driver jar not present at %s", h2Jar)
	}
	bridgeJar = filepath.Join(root, "jdbc-bridge", "build", "jdbc-bridge.jar")
	if _, err := os.Stat(bridgeJar); err != nil {
		t.Skipf("JDBC bridge jar not built at %s", bridgeJar)
	}
	java := os.Getenv("TOOLBOX_JDBC_JAVA")
	if java == "" {
		found, err := exec.LookPath("java")
		if err != nil {
			t.Skip("java runtime not found")
		}
		java = found
	}
	t.Setenv("TOOLBOX_JDBC_JAVA", java)
	t.Setenv("TOOLBOX_JDBC_BRIDGE_JAR", bridgeJar)
	t.Setenv("TOOLBOX_JDBC_BRIDGE_CLASSPATH", "")
	driverDir = filepath.Join(root, "jdbc-drivers")
	t.Setenv("TOOLBOX_JDBC_DRIVER_DIR", driverDir)
	t.Setenv("TOOLBOX_JDBC_ALLOWED_DRIVERS", "org.h2.Driver")
	t.Setenv("TOOLBOX_JDBC_ALLOWED_URL_PREFIXES", "jdbc:h2:mem:,jdbc:h2:file:")
	t.Setenv("TOOLBOX_JDBC_ALLOWED_URL_OPTIONS", "DB_CLOSE_ON_EXIT")
	t.Setenv("TOOLBOX_JDBC_PRESETS", "")
	return root, h2Jar, bridgeJar, driverDir
}

func newTestStudio(t *testing.T, dbPath string) (*studio.StudioServer, *httptest.Server) {
	t.Helper()
	logger, _ := log.NewStdLogger(os.Stdout, os.Stderr, "error")
	srv, err := studio.NewServer(context.Background(), studio.ServerConfig{
		Version:    "test-studio",
		DBDriver:   "sqlite",
		DBDSN:      dbPath,
		MasterKey:  "integration-test-master-key",
		AdminToken: "admin-secret",
	}, logger, nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	return srv, ts
}

func postRaw(t *testing.T, client *http.Client, method, url, bearer, contentType string, body []byte) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", contentType)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(data)
}

func TestCatalogPolicyUpgradeAndRestart(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "studio.db")
	srv, ts := newTestStudio(t, dbPath)
	admin := "admin-secret"
	client := ts.Client()

	// Catalog is served by the backend and drives product selection.
	code, catalogRes := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/catalog", admin, nil)
	if code != http.StatusOK {
		t.Fatalf("catalog status=%d body=%v", code, catalogRes)
	}
	products, _ := catalogRes["products"].([]any)
	if len(products) < 30 {
		t.Fatalf("expected full product catalog, got %d products", len(products))
	}
	seen := map[string]map[string]any{}
	for _, raw := range products {
		p := raw.(map[string]any)
		seen[fmt.Sprint(p["id"])] = p
	}
	for _, id := range []string{"starrocks", "doris", "mariadb"} {
		p, ok := seen[id]
		if !ok {
			t.Fatalf("catalog missing product %q", id)
		}
		caps := fmt.Sprint(p["capabilities"])
		if strings.Contains(caps, "execute") {
			t.Fatalf("new product %q inherited execute capability: %s", id, caps)
		}
	}
	if _, exists := seen["jdbc"]; exists {
		t.Fatalf("legacy generic JDBC must not be listed as a new connection product")
	}
	for _, id := range []string{"dameng", "kingbase", "db2"} {
		p, ok := seen[id]
		if !ok {
			t.Fatalf("catalog missing planned product %q", id)
		}
		if p["installed"] != false || p["available"] != false || !strings.Contains(fmt.Sprint(p["unavailableReason"]), "当前版本未包含该驱动") {
			t.Fatalf("planned product %q should be uninstalled with reason: %v", id, p)
		}
	}
	if seen["starrocks"]["protocol"] != "mysql" || seen["doris"]["protocol"] != "mysql" || seen["mariadb"]["protocol"] != "mysql" {
		t.Fatalf("MySQL protocol products mismatch: %v %v %v", seen["starrocks"]["protocol"], seen["doris"]["protocol"], seen["mariadb"]["protocol"])
	}
	code, searchRes := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/catalog?q=starrocks", admin, nil)
	if code != http.StatusOK || len(searchRes["products"].([]any)) != 1 {
		t.Fatalf("catalog search failed: %d %v", code, searchRes)
	}
	code, aliasRes := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/catalog?q=PG", admin, nil)
	if code != http.StatusOK || !strings.Contains(fmt.Sprint(aliasRes["products"]), "postgres") {
		t.Fatalf("catalog alias search PG failed: %d %v", code, aliasRes)
	}
	if strings.Contains(fmt.Sprint(searchRes["categories"]), "keyvalue") || !strings.Contains(fmt.Sprint(searchRes["distribution"]), "mysql") {
		t.Fatalf("catalog categories/distribution missing: %v", searchRes)
	}

	// Legacy workspace and source creation (old payload shape: no productId/policy).
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces", admin, map[string]any{"slug": "acme", "name": "Acme"}); code != http.StatusCreated {
		t.Fatalf("create workspace status=%d", code)
	}
	dbFile := seedOrdersDB(t, "acme.db", "ACME_DATA")
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/sources", admin, map[string]any{
		"name": "main_db", "type": "sqlite", "config": map[string]any{"database": filepath.ToSlash(dbFile)},
	}); code != http.StatusOK {
		t.Fatalf("upsert legacy sqlite source status=%d", code)
	}
	code, listed := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/workspaces/acme/sources", admin, nil)
	if code != http.StatusOK {
		t.Fatalf("list sources status=%d", code)
	}
	srcItem := listed["items"].([]any)[0].(map[string]any)
	if srcItem["productId"] != "sqlite" || srcItem["policy"].(map[string]any)["readOnly"] != false {
		t.Fatalf("legacy source did not receive default product identity/policy: %v", srcItem)
	}
	if !strings.Contains(fmt.Sprint(srcItem["effectiveOperations"]), "execute") {
		t.Fatalf("legacy source loses execute capability: %v", srcItem["effectiveOperations"])
	}

	// Update source to read-only policy and verify effective operation intersection.
	code, _ = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/sources", admin, map[string]any{
		"name": "main_db", "type": "sqlite", "productId": "sqlite",
		"config": map[string]any{"database": filepath.ToSlash(dbFile)},
		"policy": map[string]any{"readOnly": true},
	})
	if code != http.StatusOK {
		t.Fatalf("update source policy status=%d", code)
	}
	_, listed = doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/workspaces/acme/sources", admin, nil)
	srcItem = listed["items"].([]any)[0].(map[string]any)
	if srcItem["policy"].(map[string]any)["readOnly"] != true {
		t.Fatalf("read-only policy not saved: %v", srcItem["policy"])
	}
	if strings.Contains(fmt.Sprint(srcItem["effectiveOperations"]), "execute") {
		t.Fatalf("read-only source still advertises execute: %v", srcItem["effectiveOperations"])
	}

	// Saving an execute tool on a read-only source must be rejected by the same rules.
	code, _ = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/tools", admin, map[string]any{
		"name": "write_orders", "type": "sqlite-execute-sql", "sourceName": "main_db", "description": "write",
		"config": map[string]any{},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("read-only source accepted execute tool: status=%d", code)
	}
	code, _ = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/tools", admin, map[string]any{
		"name": "list_orders", "type": "sqlite-sql", "sourceName": "main_db", "description": "list orders",
		"config": map[string]any{"statement": "SELECT id, tenant_tag, total FROM orders ORDER BY id"},
	})
	if code != http.StatusOK {
		t.Fatalf("read-only source rejected parameterized query: status=%d", code)
	}
	// Direct API debug bypass attempt with a write statement is denied.
	code, _ = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/tools/debug", admin, map[string]any{
		"name": "bypass", "type": "sqlite-execute-sql", "sourceName": "main_db", "description": "bypass",
		"config": map[string]any{}, "arguments": map[string]any{"sql": "DELETE FROM orders"},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("debug bypass write was not denied: status=%d", code)
	}
	code, okResult := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/tools/debug", admin, map[string]any{
		"name": "list_orders", "type": "sqlite-sql", "sourceName": "main_db", "description": "list orders",
		"config": map[string]any{"statement": "SELECT id, tenant_tag, total FROM orders ORDER BY id"},
	})
	if code != http.StatusOK || !strings.Contains(fmt.Sprint(okResult), "ACME_DATA") {
		t.Fatalf("read-only query failed: %d %v", code, okResult)
	}

	// Publish, re-publish validation and rollback must preserve the previous
	// live runtime when a policy edit makes the draft invalid.
	if code, epRes := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/endpoints", admin, map[string]any{
		"slug": "orders-api", "name": "Orders API", "toolNames": []string{"list_orders"}, "authMode": "token",
	}); code != http.StatusOK {
		t.Fatalf("create orders endpoint failed: %d %v", code, epRes)
	}
	code, pub1 := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/publish", admin, map[string]any{"message": "v1"})
	if code != http.StatusOK {
		t.Fatalf("publish v1 failed: %d %v", code, pub1)
	}
	firstVersion := int(pub1["version"].(float64))
	_, tokRes := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/endpoints/orders-api/tokens", admin, map[string]any{"name": "browser"})
	endpointToken := tokRes["token"].(string)
	callOrders := func(label string) {
		t.Helper()
		code, res := doMCP(t, client, ts.URL+"/mcp/acme/orders-api", endpointToken, "tools/call", map[string]any{"name": "list_orders", "arguments": map[string]any{}})
		if code != http.StatusOK || !strings.Contains(fmt.Sprint(res), "ACME_DATA") {
			t.Fatalf("%s MCP call failed: %d %v", label, code, res)
		}
	}
	callOrders("v1")

	// Policy edit that disallows query must fail publish; live v1 stays intact.
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/sources", admin, map[string]any{
		"name": "main_db", "type": "sqlite", "productId": "sqlite",
		"config": map[string]any{"database": filepath.ToSlash(dbFile)},
		"policy": map[string]any{"readOnly": true, "allowedOperations": []string{"probe", "schema"}},
	}); code != http.StatusOK {
		t.Fatalf("update restrictive policy status=%d", code)
	}
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/publish", admin, map[string]any{"message": "invalid"}); code != http.StatusBadRequest {
		t.Fatalf("publish with denied query should fail with 400, got %d", code)
	}
	callOrders("after failed publish")

	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/sources", admin, map[string]any{
		"name": "main_db", "type": "sqlite", "productId": "sqlite",
		"config": map[string]any{"database": filepath.ToSlash(dbFile)},
		"policy": map[string]any{"readOnly": true},
	}); code != http.StatusOK {
		t.Fatalf("restore policy status=%d", code)
	}
	if code, pub2 := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/publish", admin, map[string]any{"message": "v2"}); code != http.StatusOK {
		t.Fatalf("republish v2 failed: %d %v", code, pub2)
	}
	callOrders("v2")
	if code, rb := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/rollback", admin, map[string]any{"version": firstVersion}); code != http.StatusOK {
		t.Fatalf("rollback to v%d failed: %d %v", firstVersion, code, rb)
	}
	callOrders("rollback v1")

	// Export YAML carries product/policy metadata; native YAML without studio
	// metadata preserves the existing policy on import.
	code, exported := postRaw(t, client, http.MethodGet, ts.URL+"/api/v1/workspaces/acme/export-yaml", admin, "", nil)
	if code != http.StatusOK || !strings.Contains(exported, "studio:") || !strings.Contains(exported, "productId: sqlite") || !strings.Contains(exported, "readOnly: true") {
		t.Fatalf("export YAML missing studio metadata: code=%d\n%s", code, exported)
	}
	nativeYAML := fmt.Sprintf("kind: source\nname: main_db\ntype: sqlite\ndatabase: %q\n", filepath.ToSlash(dbFile))
	code, importRes := postRaw(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/import-yaml", admin, "application/yaml", []byte(nativeYAML))
	if code != http.StatusOK {
		t.Fatalf("native YAML import failed: %d %s", code, importRes)
	}
	_, listed = doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/workspaces/acme/sources", admin, nil)
	srcItem = listed["items"].([]any)[0].(map[string]any)
	if srcItem["policy"].(map[string]any)["readOnly"] != true || srcItem["productId"] != "sqlite" {
		t.Fatalf("native YAML import lost product/policy metadata: %v", srcItem)
	}

	// Restart on the same database: product identity, policy and tools persist.
	ts.Close()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown old server: %v", err)
	}
	srv2, ts2 := newTestStudio(t, dbPath)
	defer func() {
		ts2.Close()
		_ = srv2.Shutdown(ctx)
	}()
	client2 := ts2.Client()
	code, listed = doJSON(t, client2, http.MethodGet, ts2.URL+"/api/v1/workspaces/acme/sources", admin, nil)
	if code != http.StatusOK {
		t.Fatalf("list after restart status=%d", code)
	}
	srcItem = listed["items"].([]any)[0].(map[string]any)
	if srcItem["productId"] != "sqlite" || srcItem["policy"].(map[string]any)["readOnly"] != true {
		t.Fatalf("source metadata lost after restart: %v", srcItem)
	}
	code, toolsRes := doJSON(t, client2, http.MethodGet, ts2.URL+"/api/v1/workspaces/acme/tools", admin, nil)
	if code != http.StatusOK || len(toolsRes["items"].([]any)) != 1 {
		t.Fatalf("tools lost after restart: %d %v", code, toolsRes)
	}
}

func TestNewProductsYAMLValidation(t *testing.T) {
	ctx := context.Background()
	srv, ts := newTestStudio(t, filepath.Join(t.TempDir(), "studio.db"))
	defer func() { ts.Close(); _ = srv.Shutdown(ctx) }()
	admin := "admin-secret"
	if code, _ := doJSON(t, ts.Client(), http.MethodPost, ts.URL+"/api/v1/workspaces", admin, map[string]any{"slug": "preview", "name": "Preview"}); code != http.StatusCreated {
		t.Fatalf("create workspace status=%d", code)
	}
	good := `kind: source
name: sr
type: starrocks
host: 127.0.0.1
database: analytics
user: readonly
password: secret
---
kind: tool
name: sr_query
type: starrocks-sql
source: sr
description: parameterized query
statement: SELECT id FROM orders WHERE id = ?
---
kind: source
name: dor
type: doris
host: 127.0.0.1
database: analytics
user: readonly
password: secret
---
kind: tool
name: dor_query
type: doris-sql
source: dor
description: parameterized query
statement: SELECT id FROM orders WHERE id = ?
`
	code, body := postRaw(t, ts.Client(), http.MethodPost, ts.URL+"/api/v1/workspaces/preview/import-yaml?preview=true", admin, "application/yaml", []byte(good))
	if code != http.StatusOK || !strings.Contains(body, `"sources":2`) || !strings.Contains(body, `"tools":2`) {
		t.Fatalf("StarRocks/Doris YAML preview failed: %d %s", code, body)
	}
	// Reused protocol must not gain execute privileges: a write statement or
	// execute tool on these products is rejected even without a read-only policy.
	badStmt := strings.Replace(good, "SELECT id FROM orders WHERE id = ?", "DELETE FROM orders", 1)
	code, body = postRaw(t, ts.Client(), http.MethodPost, ts.URL+"/api/v1/workspaces/preview/import-yaml?preview=true", admin, "application/yaml", []byte(badStmt))
	if code != http.StatusBadRequest {
		t.Fatalf("StarRocks write query was not rejected: %d %s", code, body)
	}
	badTool := strings.Replace(good, "type: starrocks-sql", "type: mysql-execute-sql", 1)
	badTool = strings.Replace(badTool, "statement: SELECT id FROM orders WHERE id = ?", "", 1)
	code, body = postRaw(t, ts.Client(), http.MethodPost, ts.URL+"/api/v1/workspaces/preview/import-yaml?preview=true", admin, "application/yaml", []byte(badTool))
	if code != http.StatusBadRequest {
		t.Fatalf("StarRocks inherited execute tool was not rejected: %d %s", code, body)
	}
}

func TestJDBCBridgeStudioEndToEnd(t *testing.T) {
	ctx := context.Background()
	root, _, _, _ := jdbcStudioArtifacts(t)
	dbFile := filepath.Join(t.TempDir(), "h2orders")
	url := "jdbc:h2:file:" + filepath.ToSlash(dbFile) + ";DB_CLOSE_ON_EXIT=FALSE"

	// Seed real H2 data through the optional JDBC bridge.
	seedCfg := srcjdbc.Config{
		Name: "seed", Type: "jdbc", URL: url, DriverClass: "org.h2.Driver",
		User: "sa", Password: "s3cret-pass",
		MaxRows: 1000, LoginTimeoutSeconds: 5, QueryTimeout: "15s",
	}
	seeded, err := seedCfg.Initialize(ctx, noop.NewTracerProvider().Tracer("seed"))
	if err != nil {
		t.Fatalf("seed H2 source: %v", err)
	}
	runner := seeded.(interface {
		RunSQL(context.Context, string, []any) (any, error)
	})
	if _, err := runner.RunSQL(ctx, `CREATE TABLE orders (id INT PRIMARY KEY, name VARCHAR(64), total INT)`, nil); err != nil {
		t.Fatalf("create H2 table: %v", err)
	}
	if _, err := runner.RunSQL(ctx, `INSERT INTO orders (id, name, total) VALUES (?, ?, ?)`, []any{1, "alpha", 100}); err != nil {
		t.Fatalf("insert H2 row: %v", err)
	}
	if closer, ok := seeded.(interface{ Close() error }); ok {
		_ = closer.Close()
	}

	srv, ts := newTestStudio(t, filepath.Join(t.TempDir(), "studio.db"))
	defer func() { ts.Close(); _ = srv.Shutdown(ctx) }()
	admin := "admin-secret"
	client := ts.Client()
	if code, _ := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces", admin, map[string]any{"slug": "acme", "name": "Acme"}); code != http.StatusCreated {
		t.Fatalf("create workspace status=%d", code)
	}
	code, catalogRes := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/catalog?q=jdbc", admin, nil)
	if code != http.StatusOK {
		t.Fatalf("catalog jdbc status=%d", code)
	}
	for _, raw := range catalogRes["products"].([]any) {
		if raw.(map[string]any)["id"] == "jdbc" {
			t.Fatalf("generic legacy JDBC must not be returned as a new connection product: %v", raw)
		}
	}

	jdbcConfig := map[string]any{
		"url": url, "driverClass": "org.h2.Driver", "user": "sa", "password": "s3cret-pass",
		"maxRows": 1000, "loginTimeoutSeconds": 5, "queryTimeout": "15s",
	}
	// New creation through generic JDBC is forbidden.
	code, newJdbc := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/sources", admin, map[string]any{
		"name": "new_jdbc", "type": "jdbc", "productId": "jdbc", "config": jdbcConfig,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("new generic JDBC creation must be rejected: %d %v", code, newJdbc)
	}
	// Existing safe legacy JDBC rows remain usable. Insert through the store to
	// simulate an upgraded source created by the previous release.
	_, wsRes := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/workspaces/acme", admin, nil)
	tenantID := fmt.Sprint(wsRes["id"])
	cipher, err := crypto.NewCipher("integration-test-master-key")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	encrypted, err := cipher.EncryptSensitiveMap(jdbcConfig)
	if err != nil {
		t.Fatalf("encrypt jdbc config: %v", err)
	}
	rawConfig, _ := json.Marshal(encrypted)
	if _, err := srv.Store().UpsertSource(ctx, tenantID, store.Source{
		Name: "h2_db", Type: "jdbc", ProductID: "jdbc", ConfigJSON: string(rawConfig),
		PolicyJSON: `{"readOnly":true}`, Enabled: true,
	}); err != nil {
		t.Fatalf("seed legacy-safe JDBC source: %v", err)
	}
	code, testRes := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/sources/h2_db/test", admin, nil)
	if code != http.StatusOK || testRes["ok"] != true {
		t.Fatalf("JDBC connection test failed: %d %v", code, testRes)
	}

	code, schemaRes := doJSON(t, client, http.MethodGet, ts.URL+"/api/v1/workspaces/acme/sources/h2_db/schema", admin, nil)
	if code != http.StatusOK || schemaRes["supported"] != true || !strings.Contains(fmt.Sprint(schemaRes), "ORDERS") {
		t.Fatalf("JDBC schema failed: %d %v", code, schemaRes)
	}
	if schemaRes["productId"] != "jdbc" || schemaRes["model"] != "sql" {
		t.Fatalf("unexpected schema metadata: %v", schemaRes)
	}

	toolConfig := map[string]any{
		"statement": "SELECT id, name, total FROM orders WHERE id = ?",
		"parameters": []any{
			map[string]any{"name": "id", "type": "integer", "description": "order id"},
		},
	}
	code, toolRes := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/tools", admin, map[string]any{
		"name": "find_order", "type": "jdbc-sql", "sourceName": "h2_db", "description": "Find order by id", "config": toolConfig,
	})
	if code != http.StatusOK {
		t.Fatalf("save jdbc-sql tool failed: %d %v", code, toolRes)
	}
	// Write statement on a query-only product is rejected on save.
	code, _ = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/tools", admin, map[string]any{
		"name": "delete_order", "type": "jdbc-sql", "sourceName": "h2_db", "description": "write",
		"config": map[string]any{"statement": "DELETE FROM orders WHERE id = ?", "parameters": []any{
			map[string]any{"name": "id", "type": "integer", "description": "id"},
		}},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("query-only JDBC product accepted write statement: status=%d", code)
	}

	code, debugRes := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/tools/debug", admin, map[string]any{
		"name": "find_order", "type": "jdbc-sql", "sourceName": "h2_db", "description": "Find order by id",
		"config": toolConfig, "arguments": map[string]any{"id": 1},
	})
	if code != http.StatusOK || !strings.Contains(fmt.Sprint(debugRes), "alpha") {
		t.Fatalf("JDBC debug failed: %d %v", code, debugRes)
	}

	code, _ = doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/endpoints", admin, map[string]any{
		"slug": "jdbc-api", "name": "JDBC API", "toolNames": []string{"find_order"}, "authMode": "token",
	})
	if code != http.StatusOK {
		t.Fatalf("create endpoint status=%d", code)
	}
	code, publishRes := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/publish", admin, map[string]any{"message": "jdbc v1"})
	if code != http.StatusOK {
		t.Fatalf("publish JDBC endpoint failed: %d %v", code, publishRes)
	}
	_, tokenRes := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces/acme/endpoints/jdbc-api/tokens", admin, map[string]any{"name": "client"})
	token := tokenRes["token"].(string)
	code, mcpRes := doMCP(t, client, ts.URL+"/mcp/acme/jdbc-api", token, "tools/call", map[string]any{
		"name": "find_order", "arguments": map[string]any{"id": 1},
	})
	if code != http.StatusOK || !strings.Contains(fmt.Sprint(mcpRes), "alpha") {
		t.Fatalf("MCP JDBC tool call failed: %d %v", code, mcpRes)
	}
	// Call-time revalidation: revoking the deployment target allowlist takes
	// effect without republishing and does not expose stale results.
	t.Setenv("TOOLBOX_JDBC_ALLOWED_URL_PREFIXES", "")
	code, mcpDenied := doMCP(t, client, ts.URL+"/mcp/acme/jdbc-api", token, "tools/call", map[string]any{
		"name": "find_order", "arguments": map[string]any{"id": 1},
	})
	if code != http.StatusOK || mcpDenied["error"] == nil || strings.Contains(fmt.Sprint(mcpDenied), "alpha") {
		t.Fatalf("MCP call was not blocked after allowlist revocation: %d %v", code, mcpDenied)
	}
	t.Setenv("TOOLBOX_JDBC_ALLOWED_URL_PREFIXES", "jdbc:h2:mem:,jdbc:h2:file:")
	code, mcpRes = doMCP(t, client, ts.URL+"/mcp/acme/jdbc-api", token, "tools/call", map[string]any{
		"name": "find_order", "arguments": map[string]any{"id": 1},
	})
	if code != http.StatusOK || !strings.Contains(fmt.Sprint(mcpRes), "alpha") {
		t.Fatalf("MCP JDBC tool call failed after allowlist restore: %d %v", code, mcpRes)
	}
	_ = root
}
