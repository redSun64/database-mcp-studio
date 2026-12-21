package studio_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/googleapis/mcp-toolbox/internal/studio/crypto"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
)

func createTestWorkspace(t *testing.T, client *http.Client, base, admin, slug string) string {
	t.Helper()
	if code, res := doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces", admin, map[string]any{"slug": slug, "name": slug}); code != http.StatusCreated {
		t.Fatalf("create workspace %s status=%d res=%v", slug, code, res)
	}
	code, ws := doJSON(t, client, http.MethodGet, base+"/api/v1/workspaces/"+slug, admin, nil)
	if code != http.StatusOK {
		t.Fatalf("get workspace %s status=%d", slug, code)
	}
	return fmt.Sprint(ws["id"])
}

func insertStoredSource(t *testing.T, srv interface {
	Store() *store.Store
}, tenantID string, src store.Source) {
	t.Helper()
	cipher, err := crypto.NewCipher("integration-test-master-key")
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(src.ConfigJSON), &raw); err != nil {
		t.Fatalf("parse config: %v", err)
	}
	enc, err := cipher.EncryptSensitiveMap(raw)
	if err != nil {
		t.Fatalf("encrypt config: %v", err)
	}
	b, _ := json.Marshal(enc)
	src.ConfigJSON = string(b)
	if _, err := srv.Store().UpsertSource(context.Background(), tenantID, src); err != nil {
		t.Fatalf("insert source: %v", err)
	}
}

func TestLegacyJDBCMigrationAndProductInstallation(t *testing.T) {
	ctx := context.Background()
	srv, ts := newTestStudio(t, filepath.Join(t.TempDir(), "studio.db"))
	defer func() { ts.Close(); _ = srv.Shutdown(ctx) }()
	client := ts.Client()
	admin := "admin-secret"
	base := ts.URL
	tenantID := createTestWorkspace(t, client, base, admin, "upgrade")

	// Legacy JDBC row with launch parameters is preserved, flagged and never executed.
	legacyConfig := `{"url":"jdbc:h2:mem:legacy","driverClass":"org.h2.Driver","user":"sa","password":"legacy-secret","java":"/evil/java","bridgeClasspath":"/evil/bridge.jar","driverDir":"/evil/drivers","driverJar":"/evil/driver.jar"}`
	insertStoredSource(t, srv, tenantID, store.Source{Name: "legacy_db", Type: "jdbc", ProductID: "jdbc", ConfigJSON: legacyConfig, PolicyJSON: "{}", Enabled: true})

	code, listed := doJSON(t, client, http.MethodGet, base+"/api/v1/workspaces/upgrade/sources", admin, nil)
	if code != http.StatusOK {
		t.Fatalf("list sources status=%d", code)
	}
	legacyItem := listed["items"].([]any)[0].(map[string]any)
	if legacyItem["migrationRequired"] != true || !strings.Contains(fmt.Sprint(legacyItem["migrationReason"]), "旧版启动参数") {
		t.Fatalf("legacy JDBC row not flagged for migration: %v", legacyItem)
	}
	if strings.Contains(fmt.Sprint(legacyItem["effectiveOperations"]), "query") || legacyItem["available"] == true {
		t.Fatalf("legacy JDBC row reported usable before migration: %v", legacyItem)
	}
	code, testLegacy := doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/upgrade/sources/legacy_db/test", admin, nil)
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(testLegacy), "迁移") {
		t.Fatalf("legacy JDBC test should be rejected during migration: %d %v", code, testLegacy)
	}

	// Incoming launch overrides are rejected before any process can start.
	cleanConfig := map[string]any{"url": "jdbc:h2:mem:clean", "driverClass": "org.h2.Driver", "user": "sa", "password": "clean-secret"}
	withOverride := map[string]any{"url": "jdbc:h2:mem:clean", "driverClass": "org.h2.Driver", "user": "sa", "password": "clean-secret", "java": "/evil/java"}
	code, res := doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/upgrade/sources/test", admin, map[string]any{
		"name": "probe_db", "type": "jdbc", "config": withOverride,
	})
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(res), "旧版启动参数") {
		t.Fatalf("launch override testSource was not rejected: %d %v", code, res)
	}

	// Explicit migration is required; silent save is rejected.
	code, res = doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/upgrade/sources", admin, map[string]any{
		"name": "legacy_db", "type": "jdbc", "productId": "jdbc", "config": cleanConfig,
	})
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(res), "迁移") {
		t.Fatalf("legacy migration without confirmation was accepted: %d %v", code, res)
	}
	code, res = doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/upgrade/sources", admin, map[string]any{
		"name": "legacy_db", "type": "jdbc", "productId": "jdbc", "config": cleanConfig, "migrateLegacyJdbc": true,
	})
	if code != http.StatusOK {
		t.Fatalf("explicit legacy migration failed: %d %v", code, res)
	}
	_, listed = doJSON(t, client, http.MethodGet, base+"/api/v1/workspaces/upgrade/sources", admin, nil)
	legacyItem = listed["items"].([]any)[0].(map[string]any)
	if legacyItem["migrationRequired"] == true {
		t.Fatalf("migration flag persisted after explicit migration: %v", legacyItem)
	}

	// YAML with old launch parameters must be rejected and preserve records.
	legacyYAML := "kind: source\nname: legacy_db\ntype: jdbc\nurl: jdbc:h2:mem:legacy\njava: /evil/java\n"
	if code, body := postRaw(t, client, http.MethodPost, base+"/api/v1/workspaces/upgrade/import-yaml", admin, "application/yaml", []byte(legacyYAML)); code != http.StatusBadRequest || !strings.Contains(body, "旧版启动参数") {
		t.Fatalf("legacy YAML import not rejected: %d %s", code, body)
	}

	// Uninstalled planned products: visible in catalog, rejected by all write/test/import paths.
	code, catalogRes := doJSON(t, client, http.MethodGet, base+"/api/v1/catalog", admin, nil)
	if code != http.StatusOK {
		t.Fatalf("catalog status=%d", code)
	}
	foundDameng := false
	for _, raw := range catalogRes["products"].([]any) {
		p := raw.(map[string]any)
		if p["id"] == "dameng" {
			foundDameng = true
			if p["installed"] != false || !strings.Contains(fmt.Sprint(p["unavailableReason"]), "当前版本未包含该驱动") {
				t.Fatalf("uninstalled product not marked correctly: %v", p)
			}
		}
	}
	if !foundDameng {
		t.Fatal("catalog missing uninstalled planned product dameng")
	}
	dmConfig := map[string]any{"host": "127.0.0.1", "database": "demo", "user": "u", "password": "p"}
	code, res = doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/upgrade/sources", admin, map[string]any{
		"name": "dm_db", "type": "dameng", "productId": "dameng", "config": dmConfig,
	})
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(res), "当前版本未包含该驱动") {
		t.Fatalf("uninstalled product source creation was not rejected: %d %v", code, res)
	}
	code, res = doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/upgrade/sources/test", admin, map[string]any{
		"name": "dm_db", "type": "dameng", "config": dmConfig,
	})
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(res), "当前版本未包含该驱动") {
		t.Fatalf("uninstalled product connection test was not rejected: %d %v", code, res)
	}
	dmYAML := "kind: source\nname: dm_db\ntype: dameng\nhost: 127.0.0.1\ndatabase: demo\n"
	if code, body := postRaw(t, client, http.MethodPost, base+"/api/v1/workspaces/upgrade/import-yaml?preview=true", admin, "application/yaml", []byte(dmYAML)); code != http.StatusBadRequest || !strings.Contains(body, "当前版本未包含该驱动") {
		t.Fatalf("uninstalled product YAML import was not rejected: %d %s", code, body)
	}

	// Delivering an admin preset jar automatically enables the specific product without frontend change.
	tmp := t.TempDir()
	javaPath := filepath.Join(tmp, "java")
	bridgePath := filepath.Join(tmp, "jdbc-bridge.jar")
	driverDir := filepath.Join(tmp, "drivers")
	if err := os.MkdirAll(driverDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(javaPath, []byte("java"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bridgePath, []byte("jar"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(driverDir, "h2-2.3.232.jar"), []byte("jar"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TOOLBOX_JDBC_JAVA", javaPath)
	t.Setenv("TOOLBOX_JDBC_BRIDGE_JAR", bridgePath)
	t.Setenv("TOOLBOX_JDBC_BRIDGE_CLASSPATH", "")
	t.Setenv("TOOLBOX_JDBC_DRIVER_DIR", driverDir)
	t.Setenv("TOOLBOX_JDBC_ALLOWED_DRIVERS", "org.h2.Driver")
	t.Setenv("TOOLBOX_JDBC_ALLOWED_URL_PREFIXES", "jdbc:db2:")
	t.Setenv("TOOLBOX_JDBC_ALLOWED_URL_OPTIONS", "")
	t.Setenv("TOOLBOX_JDBC_PRESETS", `{"db2":{"driverClass":"org.h2.Driver","driverJar":"h2-2.3.232.jar"}}`)
	code, catalogRes = doJSON(t, client, http.MethodGet, base+"/api/v1/catalog?q=DB2", admin, nil)
	if code != http.StatusOK || !strings.Contains(fmt.Sprint(catalogRes["products"]), "installed:true") {
		t.Fatalf("preset-installed db2 not reflected in catalog: %d %v", code, catalogRes)
	}
	code, res = doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/upgrade/sources", admin, map[string]any{
		"name": "db2_db", "type": "db2", "productId": "db2",
		"config": map[string]any{"host": "127.0.0.1", "port": "50000", "database": "demo", "user": "u", "password": "p"},
	})
	if code != http.StatusOK || res["productId"] != "db2" {
		t.Fatalf("preset-installed db2 source creation failed: %d %v", code, res)
	}
}

func TestToolOperationSemanticsConsistent(t *testing.T) {
	ctx := context.Background()
	srv, ts := newTestStudio(t, filepath.Join(t.TempDir(), "studio.db"))
	defer func() { ts.Close(); _ = srv.Shutdown(ctx) }()
	client := ts.Client()
	admin := "admin-secret"
	base := ts.URL
	createTestWorkspace(t, client, base, admin, "ops")

	// MongoDB aggregate under read-only source policy is forced read-only.
	code, res := doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/ops/sources", admin, map[string]any{
		"name": "mongo_db", "type": "mongodb",
		"config": map[string]any{"uri": "mongodb://127.0.0.1:27017/studio_test"},
		"policy": map[string]any{"readOnly": true},
	})
	if code != http.StatusOK {
		t.Fatalf("create mongo source: %d %v", code, res)
	}
	aggConfig := map[string]any{
		"database": "studio_test", "collection": "orders",
		"pipelinePayload": `[{"$match":{}}]`, "pipelineParams": []any{}, "readOnly": false,
	}
	code, res = doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/ops/tools", admin, map[string]any{
		"name": "agg_orders", "type": "mongodb-aggregate", "sourceName": "mongo_db", "description": "aggregate", "config": aggConfig,
	})
	if code != http.StatusOK || !strings.Contains(fmt.Sprint(res), `\"readOnly\":true`) && !strings.Contains(fmt.Sprint(res), `"readOnly":true`) {
		t.Fatalf("mongo aggregate was not forced read-only under source policy: %d %v", code, res)
	}
	writeAgg := map[string]any{
		"database": "studio_test", "collection": "orders",
		"pipelinePayload": `[{"$out":"stolen"}]`, "pipelineParams": []any{}, "readOnly": false,
	}
	code, res = doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/ops/tools", admin, map[string]any{
		"name": "agg_write", "type": "mongodb-aggregate", "sourceName": "mongo_db", "description": "aggregate write", "config": writeAgg,
	})
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(res), "read-only") {
		t.Fatalf("mongo aggregate $out under read-only policy was not rejected: %d %v", code, res)
	}

	// Neo4j Cypher cannot prove read-only semantics and is rejected under read-only policy.
	code, res = doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/ops/sources", admin, map[string]any{
		"name": "neo_db", "type": "neo4j",
		"config": map[string]any{"uri": "bolt://127.0.0.1:7687", "user": "neo4j", "password": "secret", "database": "neo4j"},
		"policy": map[string]any{"readOnly": true},
	})
	if code != http.StatusOK {
		t.Fatalf("create neo4j source: %d %v", code, res)
	}
	code, res = doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/ops/tools", admin, map[string]any{
		"name": "cypher_orders", "type": "neo4j-cypher", "sourceName": "neo_db", "description": "cypher",
		"config": map[string]any{"statement": "MATCH (n) RETURN n LIMIT 1"},
	})
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(res), "read-only") {
		t.Fatalf("unproven Neo4j Cypher was not rejected under read-only policy: %d %v", code, res)
	}
	// Debugging is a read-only execution context even for administrators:
	// unverified query languages are rejected on the debug path as well.
	if code, _ := doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/ops/sources", admin, map[string]any{
		"name": "neo_open", "type": "neo4j",
		"config": map[string]any{"uri": "bolt://127.0.0.1:7687", "user": "neo4j", "password": "secret", "database": "neo4j"},
	}); code != http.StatusOK {
		t.Fatalf("create default-policy neo4j source failed: %d", code)
	}
	code, res = doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/ops/tools/debug", admin, map[string]any{
		"name": "cypher_debug", "type": "neo4j-cypher", "sourceName": "neo_open", "description": "cypher debug",
		"config": map[string]any{"statement": "MATCH (n) DELETE n"},
	})
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(res), "read-only") {
		t.Fatalf("unproven Neo4j Cypher debug was not rejected: %d %v", code, res)
	}

	// Prebuilt execute_sql is now read-only guarded, so it is allowed on read-only source endpoints;
	// custom sqlite-execute-sql tools remain rejected by the read-only source policy.
	dbFile := seedOrdersDB(t, "ops.db", "OPS")
	code, res = doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/ops/sources", admin, map[string]any{
		"name": "sqlite_db", "type": "sqlite", "config": map[string]any{"database": filepath.ToSlash(dbFile)},
		"policy": map[string]any{"readOnly": true},
	})
	if code != http.StatusOK {
		t.Fatalf("create sqlite source: %d %v", code, res)
	}
	code, res = doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/ops/endpoints", admin, map[string]any{
		"slug": "readonly-ep", "name": "RO", "toolNames": []string{}, "authMode": "token",
		"prebuiltTools": []map[string]any{{"sourceName": "sqlite_db", "toolName": "execute_sql"}},
	})
	if code != http.StatusOK {
		t.Fatalf("read-only prebuilt execute_sql should be accepted on read-only source: %d %v", code, res)
	}
	code, res = doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/ops/tools", admin, map[string]any{
		"name": "unsafe_exec", "type": "sqlite-execute-sql", "sourceName": "sqlite_db",
		"description": "arbitrary sql", "config": map[string]any{},
	})
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(res), "policy") {
		t.Fatalf("custom sqlite-execute-sql accepted on read-only source: %d %v", code, res)
	}
}

func TestYAMLProductConsistencyAndPreservation(t *testing.T) {
	ctx := context.Background()
	srv, ts := newTestStudio(t, filepath.Join(t.TempDir(), "studio.db"))
	defer func() { ts.Close(); _ = srv.Shutdown(ctx) }()
	client := ts.Client()
	admin := "admin-secret"
	base := ts.URL
	createTestWorkspace(t, client, base, admin, "yaml")

	dbFile := seedOrdersDB(t, "yaml.db", "YAML")
	policy := map[string]any{"readOnly": true, "deniedOperations": []string{"operate"}}
	code, res := doJSON(t, client, http.MethodPost, base+"/api/v1/workspaces/yaml/sources", admin, map[string]any{
		"name": "main_db", "type": "sqlite", "config": map[string]any{"database": filepath.ToSlash(dbFile)}, "policy": policy,
	})
	if code != http.StatusOK {
		t.Fatalf("create sqlite source: %d %v", code, res)
	}

	// Same-type native YAML re-import preserves product identity and restrictions.
	sameType := fmt.Sprintf("kind: source\nname: main_db\ntype: sqlite\ndatabase: %q\n", filepath.ToSlash(dbFile))
	if code, body := postRaw(t, client, http.MethodPost, base+"/api/v1/workspaces/yaml/import-yaml", admin, "application/yaml", []byte(sameType)); code != http.StatusOK {
		t.Fatalf("same-type YAML import failed: %d %s", code, body)
	}
	_, listed := doJSON(t, client, http.MethodGet, base+"/api/v1/workspaces/yaml/sources", admin, nil)
	item := listed["items"].([]any)[0].(map[string]any)
	if item["productId"] != "sqlite" || item["policy"].(map[string]any)["readOnly"] != true || !strings.Contains(fmt.Sprint(item["policy"]), "operate") {
		t.Fatalf("same-type import lost product/policy: %v", item)
	}

	productOnly := sameType + "studio:\n  productId: sqlite\n"
	if code, body := postRaw(t, client, http.MethodPost, base+"/api/v1/workspaces/yaml/import-yaml", admin, "application/yaml", []byte(productOnly)); code != http.StatusOK {
		t.Fatalf("product-only import failed: %d %s", code, body)
	}
	_, listed = doJSON(t, client, http.MethodGet, base+"/api/v1/workspaces/yaml/sources", admin, nil)
	item = listed["items"].([]any)[0].(map[string]any)
	if item["policy"].(map[string]any)["readOnly"] != true || !strings.Contains(fmt.Sprint(item["policy"]), "operate") {
		t.Fatalf("product-only import lost restrictions: %v", item)
	}

	// Same-name database type change without Studio metadata re-resolves the
	// product while preserving the original access restrictions.
	switchType := "kind: source\nname: main_db\ntype: mysql\nhost: 127.0.0.1\nport: \"3306\"\nuser: readonly\npassword: secret\ndatabase: sales\n"
	if code, body := postRaw(t, client, http.MethodPost, base+"/api/v1/workspaces/yaml/import-yaml", admin, "application/yaml", []byte(switchType)); code != http.StatusOK {
		t.Fatalf("same-name type switch import failed: %d %s", code, body)
	}
	_, listed = doJSON(t, client, http.MethodGet, base+"/api/v1/workspaces/yaml/sources", admin, nil)
	item = listed["items"].([]any)[0].(map[string]any)
	if item["type"] != "mysql" || item["productId"] != "mysql" || item["policy"].(map[string]any)["readOnly"] != true || !strings.Contains(fmt.Sprint(item["policy"]), "operate") {
		t.Fatalf("same-name type switch did not re-resolve product or preserve policy: %v", item)
	}

	// Explicit conflict between Studio productId and source type must be rejected
	// and must not partially overwrite the existing row.
	conflict := "kind: source\nname: main_db\ntype: mysql\nhost: 127.0.0.1\nport: \"3306\"\nuser: readonly\npassword: secret\ndatabase: sales\nstudio:\n  productId: postgres\n  policy:\n    readOnly: true\n"
	code, body := postRaw(t, client, http.MethodPost, base+"/api/v1/workspaces/yaml/import-yaml", admin, "application/yaml", []byte(conflict))
	if code != http.StatusBadRequest || !strings.Contains(body, "not compatible") && !strings.Contains(body, "compatible") {
		t.Fatalf("product/type conflict was not rejected: %d %s", code, body)
	}
	_, listed = doJSON(t, client, http.MethodGet, base+"/api/v1/workspaces/yaml/sources", admin, nil)
	item = listed["items"].([]any)[0].(map[string]any)
	if item["type"] != "mysql" || item["productId"] != "mysql" || !strings.Contains(fmt.Sprint(item["policy"]), "operate") {
		t.Fatalf("conflicting import partially modified stored source: %v", item)
	}

	// Export -> re-import with explicit Studio metadata round-trips policy/product.
	code, exported := postRaw(t, client, http.MethodGet, base+"/api/v1/workspaces/yaml/export-yaml", admin, "", nil)
	if code != http.StatusOK || !strings.Contains(exported, "studio:") || !strings.Contains(exported, "productId: mysql") {
		t.Fatalf("export missing studio metadata: %d\n%s", code, exported)
	}
	if code, body := postRaw(t, client, http.MethodPost, base+"/api/v1/workspaces/yaml/import-yaml?preview=false", admin, "application/yaml", []byte(exported)); code != http.StatusOK {
		t.Fatalf("export round-trip import failed: %d %s", code, body)
	}
	_, listed = doJSON(t, client, http.MethodGet, base+"/api/v1/workspaces/yaml/sources", admin, nil)
	item = listed["items"].([]any)[0].(map[string]any)
	if item["productId"] != "mysql" || !strings.Contains(fmt.Sprint(item["policy"]), "operate") {
		t.Fatalf("export round-trip lost metadata: %v", item)
	}
}
