package studio_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	srcclickhouse "github.com/googleapis/mcp-toolbox/internal/sources/clickhouse"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/cockroachdb"
	srcmariadb "github.com/googleapis/mcp-toolbox/internal/sources/mariadb"
	srcmongodb "github.com/googleapis/mcp-toolbox/internal/sources/mongodb"
	srcmysql "github.com/googleapis/mcp-toolbox/internal/sources/mysql"
	srcpostgres "github.com/googleapis/mcp-toolbox/internal/sources/postgres"
	srcredis "github.com/googleapis/mcp-toolbox/internal/sources/redis"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/yugabytedb"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/clickhouse/clickhousesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/cockroachdb/cockroachdbsql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbfind"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/redis"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/yugabytedbsql"
	"github.com/googleapis/mcp-toolbox/internal/util"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.opentelemetry.io/otel/trace/noop"
)

func envOrSkip(t *testing.T, key string) string {
	t.Helper()
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		t.Skipf("%s not set; skipping external datasource verification", key)
	}
	return v
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func externalHost() string { return envOr("STUDIO_TEST_HOST", "127.0.0.1") }

func seedContext() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	return util.WithUserAgent(ctx, "studio-verification"), cancel
}

type studioTestEnv struct {
	srv    *httptest.Server
	client *http.Client
	admin  string
	base   string
}

func newWorkspaceStudio(t *testing.T) *studioTestEnv {
	t.Helper()
	srv, ts := newTestStudio(t, t.TempDir()+"/studio.db")
	t.Cleanup(func() {
		ts.Close()
		_ = srv.Shutdown(context.Background())
	})
	admin := "admin-secret"
	client := ts.Client()
	if code, res := doJSON(t, client, http.MethodPost, ts.URL+"/api/v1/workspaces", admin, map[string]any{"slug": "acme", "name": "Acme"}); code != http.StatusCreated {
		t.Fatalf("create workspace status=%d res=%v", code, res)
	}
	return &studioTestEnv{srv: ts, client: client, admin: admin, base: ts.URL}
}

func externalE2E(t *testing.T, env *studioTestEnv, product string, sourceConfig, policy, tool map[string]any, args map[string]any, expectSchema, expect string) {
	t.Helper()
	sourceName := tool["sourceName"].(string)
	toolName := tool["name"].(string)
	code, testRes := doJSON(t, env.client, http.MethodPost, env.base+"/api/v1/workspaces/acme/sources/test", env.admin, map[string]any{
		"name": sourceName, "type": product, "config": sourceConfig,
	})
	if code != http.StatusOK || testRes["ok"] != true {
		t.Fatalf("[%s] connection test failed: %d %v", product, code, testRes)
	}
	code, srcRes := doJSON(t, env.client, http.MethodPost, env.base+"/api/v1/workspaces/acme/sources", env.admin, map[string]any{
		"name": sourceName, "type": product, "productId": product, "config": sourceConfig, "policy": policy,
	})
	if code != http.StatusOK || srcRes["productId"] != product {
		t.Fatalf("[%s] save source failed: %d %v", product, code, srcRes)
	}
	code, schemaRes := doJSON(t, env.client, http.MethodGet, env.base+"/api/v1/workspaces/acme/sources/"+sourceName+"/schema", env.admin, nil)
	if code != http.StatusOK || schemaRes["supported"] != true || !strings.Contains(fmt.Sprint(schemaRes), expectSchema) {
		t.Fatalf("[%s] schema failed: %d %v", product, code, schemaRes)
	}
	code, toolRes := doJSON(t, env.client, http.MethodPost, env.base+"/api/v1/workspaces/acme/tools", env.admin, tool)
	if code != http.StatusOK {
		t.Fatalf("[%s] save tool failed: %d %v", product, code, toolRes)
	}
	debugReq := map[string]any{
		"name": toolName, "type": tool["type"], "sourceName": sourceName, "description": tool["description"],
		"config": tool["config"],
	}
	if args != nil {
		debugReq["arguments"] = args
	}
	code, debugRes := doJSON(t, env.client, http.MethodPost, env.base+"/api/v1/workspaces/acme/tools/debug", env.admin, debugReq)
	if code != http.StatusOK || !strings.Contains(fmt.Sprint(debugRes), expect) {
		t.Fatalf("[%s] debug failed: %d %v", product, code, debugRes)
	}
	slug := "ep-" + product + "-" + sourceName
	code, epRes := doJSON(t, env.client, http.MethodPost, env.base+"/api/v1/workspaces/acme/endpoints", env.admin, map[string]any{
		"slug": slug, "name": product, "toolNames": []string{toolName}, "authMode": "token",
	})
	if code != http.StatusOK {
		t.Fatalf("[%s] create endpoint failed: %d %v", product, code, epRes)
	}
	code, pubRes := doJSON(t, env.client, http.MethodPost, env.base+"/api/v1/workspaces/acme/publish", env.admin, map[string]any{"message": product})
	if code != http.StatusOK {
		t.Fatalf("[%s] publish failed: %d %v", product, code, pubRes)
	}
	_, tokenRes := doJSON(t, env.client, http.MethodPost, env.base+"/api/v1/workspaces/acme/endpoints/"+slug+"/tokens", env.admin, map[string]any{"name": "client"})
	token := tokenRes["token"].(string)
	callParams := map[string]any{"name": toolName}
	if args != nil {
		callParams["arguments"] = args
	}
	code, mcpRes := doMCP(t, env.client, env.base+"/mcp/acme/"+slug, token, "tools/call", callParams)
	if code != http.StatusOK || !strings.Contains(fmt.Sprint(mcpRes), expect) {
		t.Fatalf("[%s] MCP call failed: %d %v", product, code, mcpRes)
	}
}

func seedMySQL(t *testing.T) (password, port string) {
	t.Helper()
	password = envOrSkip(t, "STUDIO_TEST_MYSQL_PASSWORD")
	port = envOr("STUDIO_TEST_MYSQL_PORT", "13306")
	ctx, cancel := seedContext()
	defer cancel()
	src, err := (srcmysql.Config{Name: "seed", Type: "mysql", Host: externalHost(), Port: port, User: "studio", Password: password, Database: "studio_test"}).Initialize(ctx, noop.NewTracerProvider().Tracer("seed-mysql"))
	if err != nil {
		t.Fatalf("seed mysql: %v", err)
	}
	db := src.(interface{ MySQLPool() *sql.DB }).MySQLPool()
	for _, stmt := range []string{
		`DROP TABLE IF EXISTS orders`,
		`CREATE TABLE orders (id INT PRIMARY KEY, name VARCHAR(64) NOT NULL, total INT NOT NULL)`,
		`INSERT INTO orders (id, name, total) VALUES (1, 'alpha', 100), (2, 'beta', 200)`,
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed mysql statement %q: %v", stmt, err)
		}
	}
	_ = db.Close()
	return password, port
}

func seedPostgres(t *testing.T) (password, port string) {
	t.Helper()
	password = envOrSkip(t, "STUDIO_TEST_POSTGRES_PASSWORD")
	port = envOr("STUDIO_TEST_POSTGRES_PORT", "16432")
	ctx, cancel := seedContext()
	defer cancel()
	src, err := (srcpostgres.Config{Name: "seed", Type: "postgres", Host: externalHost(), Port: port, User: "studio", Password: password, Database: "studio_test"}).Initialize(ctx, noop.NewTracerProvider().Tracer("seed-pg"))
	if err != nil {
		t.Fatalf("seed postgres: %v", err)
	}
	pgPool := src.(interface{ PostgresPool() *pgxpool.Pool }).PostgresPool()
	for _, stmt := range []string{
		`DROP TABLE IF EXISTS orders`,
		`CREATE TABLE orders (id INT PRIMARY KEY, name TEXT NOT NULL, total INT NOT NULL)`,
		`INSERT INTO orders (id, name, total) VALUES (1, 'alpha', 100), (2, 'beta', 200)`,
	} {
		if _, err := pgPool.Exec(ctx, stmt); err != nil {
			t.Fatalf("seed postgres statement %q: %v", stmt, err)
		}
	}
	pgPool.Close()
	return password, port
}

func seedClickHouse(t *testing.T) (password, port string) {
	t.Helper()
	password = envOrSkip(t, "STUDIO_TEST_CLICKHOUSE_PASSWORD")
	port = envOr("STUDIO_TEST_CLICKHOUSE_PORT", "18123")
	ctx, cancel := seedContext()
	defer cancel()
	src, err := (srcclickhouse.Config{Name: "seed", Type: "clickhouse", Host: externalHost(), Port: port, Database: "studio_test", User: "studio", Password: password, Protocol: "http", Secure: false}).Initialize(ctx, noop.NewTracerProvider().Tracer("seed-ch"))
	if err != nil {
		t.Fatalf("seed clickhouse: %v", err)
	}
	db := src.(interface{ ClickHousePool() *sql.DB }).ClickHousePool()
	for _, stmt := range []string{
		`DROP TABLE IF EXISTS orders`,
		`CREATE TABLE orders (id UInt32, name String, total UInt32) ENGINE = Memory`,
		`INSERT INTO orders (id, name, total) VALUES (1, 'alpha', 100), (2, 'beta', 200)`,
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed clickhouse statement %q: %v", stmt, err)
		}
	}
	_ = db.Close()
	return password, port
}

func TestExternalMariaDB(t *testing.T) {
	password := envOrSkip(t, "STUDIO_TEST_MARIADB_PASSWORD")
	ctx, cancel := seedContext()
	defer cancel()
	// Omit port to verify the MariaDB product default port (3306).
	src, err := (srcmariadb.Config{Name: "seed", Type: "mariadb", Host: externalHost(), User: "studio", Password: password, Database: "studio_test"}).Initialize(ctx, noop.NewTracerProvider().Tracer("seed-mariadb"))
	if err != nil {
		t.Fatalf("seed mariadb: %v", err)
	}
	db := src.(interface{ MySQLPool() *sql.DB }).MySQLPool()
	for _, stmt := range []string{
		`DROP TABLE IF EXISTS orders`,
		`CREATE TABLE orders (id INT PRIMARY KEY, name VARCHAR(64) NOT NULL, total INT NOT NULL)`,
		`INSERT INTO orders (id, name, total) VALUES (1, 'alpha', 100), (2, 'beta', 200)`,
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed mariadb statement %q: %v", stmt, err)
		}
	}
	_ = db.Close()

	env := newWorkspaceStudio(t)
	config := map[string]any{"host": externalHost(), "user": "studio", "password": password, "database": "studio_test"}
	tool := map[string]any{
		"name": "find_order", "type": "mariadb-sql", "sourceName": "mariadb_db", "description": "find order",
		"config": map[string]any{
			"statement":  "SELECT id, name FROM orders WHERE id = ?",
			"parameters": []any{map[string]any{"name": "id", "type": "integer", "description": "id"}},
		},
	}
	externalE2E(t, env, "mariadb", config, map[string]any{"readOnly": true}, tool, map[string]any{"id": 1}, "orders", "alpha")
}

func TestExternalMySQLPostgreSQLClickHouse(t *testing.T) {
	t.Run("mysql", func(t *testing.T) {
		pw, port := seedMySQL(t)
		env := newWorkspaceStudio(t)
		config := map[string]any{"host": externalHost(), "port": port, "user": "studio", "password": pw, "database": "studio_test"}
		tool := map[string]any{
			"name": "find_order", "type": "mysql-sql", "sourceName": "mysql_db", "description": "find order",
			"config": map[string]any{
				"statement":  "SELECT id, name FROM orders WHERE id = ?",
				"parameters": []any{map[string]any{"name": "id", "type": "integer", "description": "id"}},
			},
		}
		externalE2E(t, env, "mysql", config, map[string]any{"readOnly": true}, tool, map[string]any{"id": 1}, "orders", "alpha")
	})

	t.Run("postgres", func(t *testing.T) {
		pw, port := seedPostgres(t)
		env := newWorkspaceStudio(t)
		config := map[string]any{"host": externalHost(), "port": port, "user": "studio", "password": pw, "database": "studio_test"}
		tool := map[string]any{
			"name": "find_order", "type": "postgres-sql", "sourceName": "pg_db", "description": "find order",
			"config": map[string]any{
				"statement":  "SELECT id, name FROM orders WHERE id = $1",
				"parameters": []any{map[string]any{"name": "id", "type": "integer", "description": "id"}},
			},
		}
		externalE2E(t, env, "postgres", config, map[string]any{"readOnly": true}, tool, map[string]any{"id": 1}, "orders", "alpha")
	})

	t.Run("clickhouse", func(t *testing.T) {
		pw, port := seedClickHouse(t)
		env := newWorkspaceStudio(t)
		config := map[string]any{"host": externalHost(), "port": port, "user": "studio", "password": pw, "database": "studio_test", "protocol": "http"}
		tool := map[string]any{
			"name": "find_order", "type": "clickhouse-sql", "sourceName": "ch_db", "description": "find order",
			"config": map[string]any{
				"statement":  "SELECT id, name FROM orders WHERE id = ?",
				"parameters": []any{map[string]any{"name": "id", "type": "integer", "description": "id"}},
			},
		}
		externalE2E(t, env, "clickhouse", config, map[string]any{"readOnly": true}, tool, map[string]any{"id": 1}, "orders", "alpha")
	})
}

func TestExternalMongoRedis(t *testing.T) {
	t.Run("mongodb", func(t *testing.T) {
		uri := envOrSkip(t, "STUDIO_TEST_MONGO_URI")
		ctx, cancel := seedContext()
		defer cancel()
		src, err := (srcmongodb.Config{Name: "seed", Type: "mongodb", Uri: uri}).Initialize(ctx, noop.NewTracerProvider().Tracer("seed-mongo"))
		if err != nil {
			t.Fatalf("seed mongodb: %v", err)
		}
		mongoClient := src.(interface{ MongoClient() *mongo.Client }).MongoClient()
		coll := mongoClient.Database("studio_test").Collection("orders")
		_, _ = coll.DeleteMany(ctx, bson.D{})
		if _, err := coll.InsertMany(ctx, []any{
			bson.D{{Key: "_id", Value: 1}, {Key: "name", Value: "alpha"}, {Key: "total", Value: 100}},
			bson.D{{Key: "_id", Value: 2}, {Key: "name", Value: "beta"}, {Key: "total", Value: 200}},
		}); err != nil {
			t.Fatalf("seed mongodb docs: %v", err)
		}
		_ = mongoClient.Disconnect(ctx)

		env := newWorkspaceStudio(t)
		config := map[string]any{"uri": uri}
		tool := map[string]any{
			"name": "find_order", "type": "mongodb-find", "sourceName": "mongo_db", "description": "find order",
			"config": map[string]any{
				"database": "studio_test", "collection": "orders", "filterPayload": `{"_id":1}`, "limit": 10,
			},
		}
		externalE2E(t, env, "mongodb", config, map[string]any{"readOnly": true}, tool, nil, "orders", "alpha")

		// Non-SQL write tool must be rejected under read-only policy.
		code, res := doJSON(t, env.client, http.MethodPost, env.base+"/api/v1/workspaces/acme/tools", env.admin, map[string]any{
			"name": "write_order", "type": "mongodb-insert-one", "sourceName": "mongo_db", "description": "write",
			"config": map[string]any{"database": "studio_test", "collection": "orders", "documentPayload": `{"_id":3}`},
		})
		if code != http.StatusBadRequest {
			t.Fatalf("read-only mongo source accepted write tool: %d %v", code, res)
		}
	})

	t.Run("redis", func(t *testing.T) {
		addr := envOrSkip(t, "STUDIO_TEST_REDIS_ADDR")
		ctx, cancel := seedContext()
		defer cancel()
		src, err := (srcredis.Config{Name: "seed", Type: "redis", Address: []string{addr}}).Initialize(ctx, noop.NewTracerProvider().Tracer("seed-redis"))
		if err != nil {
			t.Fatalf("seed redis: %v", err)
		}
		client := src.(interface{ RedisClient() srcredis.RedisClient }).RedisClient()
		if err := client.Do(ctx, "SET", "order:1", "alpha").Err(); err != nil {
			t.Fatalf("seed redis key: %v", err)
		}
		if closer, ok := client.(interface{ Close() error }); ok {
			_ = closer.Close()
		}

		env := newWorkspaceStudio(t)
		config := map[string]any{"address": []string{addr}}
		tool := map[string]any{
			"name": "get_order", "type": "redis", "sourceName": "redis_db", "description": "get order",
			"config": map[string]any{
				"commands":   []any{[]string{"GET", "$key"}},
				"parameters": []any{map[string]any{"name": "key", "type": "string", "description": "key"}},
			},
		}
		// Redis commands are non-SQL operations and allowed under the default policy.
		externalE2E(t, env, "redis", config, map[string]any{}, tool, map[string]any{"key": "order:1"}, "order:1", "alpha")
	})
}

func TestExternalProtocolReuse(t *testing.T) {
	t.Run("mysql-protocol-starrocks-doris", func(t *testing.T) {
		pw, port := seedMySQL(t)
		env := newWorkspaceStudio(t)
		config := map[string]any{"host": externalHost(), "port": port, "user": "studio", "password": pw, "database": "studio_test"}
		for _, product := range []string{"starrocks", "doris"} {
			tool := map[string]any{
				"name": "find_order", "type": product + "-sql", "sourceName": product + "_db", "description": "find order",
				"config": map[string]any{
					"statement":  "SELECT id, name FROM orders WHERE id = ?",
					"parameters": []any{map[string]any{"name": "id", "type": "integer", "description": "id"}},
				},
			}
			externalE2E(t, env, product, config, map[string]any{"readOnly": true}, tool, map[string]any{"id": 1}, "orders", "alpha")
		}
	})

	t.Run("postgres-protocol-cockroachdb-yugabytedb", func(t *testing.T) {
		pw, port := seedPostgres(t)
		env := newWorkspaceStudio(t)
		config := map[string]any{"host": externalHost(), "port": port, "user": "studio", "password": pw, "database": "studio_test"}
		for _, product := range []string{"cockroachdb", "yugabytedb"} {
			tool := map[string]any{
				"name": "find_order", "type": product + "-sql", "sourceName": product + "_db", "description": "find order",
				"config": map[string]any{
					"statement":   "SELECT id, name FROM orders WHERE id = $1",
					"parameters":  []any{map[string]any{"name": "id", "type": "integer", "description": "id"}},
					"annotations": map[string]any{"readOnlyHint": true},
				},
			}
			externalE2E(t, env, product, config, map[string]any{"readOnly": true}, tool, map[string]any{"id": 1}, "orders", "alpha")
		}
	})
}
