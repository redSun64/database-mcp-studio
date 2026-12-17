package router

import (
	"database/sql"
	"reflect"
	"slices"
	"strings"

	srcarcadedb "github.com/googleapis/mcp-toolbox/internal/sources/arcadedb"
	srccassandra "github.com/googleapis/mcp-toolbox/internal/sources/cassandra"
	srcclickhouse "github.com/googleapis/mcp-toolbox/internal/sources/clickhouse"
	srccockroachdb "github.com/googleapis/mcp-toolbox/internal/sources/cockroachdb"
	srccouchbase "github.com/googleapis/mcp-toolbox/internal/sources/couchbase"
	srcdgraph "github.com/googleapis/mcp-toolbox/internal/sources/dgraph"
	srcelasticsearch "github.com/googleapis/mcp-toolbox/internal/sources/elasticsearch"
	srcfalkordb "github.com/googleapis/mcp-toolbox/internal/sources/falkordb"
	srcfirebird "github.com/googleapis/mcp-toolbox/internal/sources/firebird"
	srchttp "github.com/googleapis/mcp-toolbox/internal/sources/http"
	srcmindsdb "github.com/googleapis/mcp-toolbox/internal/sources/mindsdb"
	srcmongodb "github.com/googleapis/mcp-toolbox/internal/sources/mongodb"
	srcmssql "github.com/googleapis/mcp-toolbox/internal/sources/mssql"
	srcmysql "github.com/googleapis/mcp-toolbox/internal/sources/mysql"
	srcneo4j "github.com/googleapis/mcp-toolbox/internal/sources/neo4j"
	srcoceanbase "github.com/googleapis/mcp-toolbox/internal/sources/oceanbase"
	srcoracle "github.com/googleapis/mcp-toolbox/internal/sources/oracle"
	srcpostgres "github.com/googleapis/mcp-toolbox/internal/sources/postgres"
	srcredis "github.com/googleapis/mcp-toolbox/internal/sources/redis"
	srcscylladb "github.com/googleapis/mcp-toolbox/internal/sources/scylladb"
	srcsinglestore "github.com/googleapis/mcp-toolbox/internal/sources/singlestore"
	srcsnowflake "github.com/googleapis/mcp-toolbox/internal/sources/snowflake"
	srcsqlite "github.com/googleapis/mcp-toolbox/internal/sources/sqlite"
	srctidb "github.com/googleapis/mcp-toolbox/internal/sources/tidb"
	srctrino "github.com/googleapis/mcp-toolbox/internal/sources/trino"
	srcvalkey "github.com/googleapis/mcp-toolbox/internal/sources/valkey"
	srcyugabytedb "github.com/googleapis/mcp-toolbox/internal/sources/yugabytedb"
	"github.com/googleapis/mcp-toolbox/internal/studio/crypto"
	toolarcadedbexecutecypher "github.com/googleapis/mcp-toolbox/internal/tools/arcadedb/arcadedbexecutecypher"
	toolarcadedbexecutesql "github.com/googleapis/mcp-toolbox/internal/tools/arcadedb/arcadedbexecutesql"
	toolcassandracql "github.com/googleapis/mcp-toolbox/internal/tools/cassandra/cassandracql"
	toolclickhouseexecutesql "github.com/googleapis/mcp-toolbox/internal/tools/clickhouse/clickhouseexecutesql"
	toolclickhousesql "github.com/googleapis/mcp-toolbox/internal/tools/clickhouse/clickhousesql"
	toolcockroachdbexecutesql "github.com/googleapis/mcp-toolbox/internal/tools/cockroachdb/cockroachdbexecutesql"
	toolcockroachdbsql "github.com/googleapis/mcp-toolbox/internal/tools/cockroachdb/cockroachdbsql"
	toolcouchbase "github.com/googleapis/mcp-toolbox/internal/tools/couchbase"
	tooldgraph "github.com/googleapis/mcp-toolbox/internal/tools/dgraph"
	toolelasticsearchesql "github.com/googleapis/mcp-toolbox/internal/tools/elasticsearch/elasticsearchesql"
	toolelasticsearchexecuteesql "github.com/googleapis/mcp-toolbox/internal/tools/elasticsearch/elasticsearchexecuteesql"
	toolfalkordbcypher "github.com/googleapis/mcp-toolbox/internal/tools/falkordb/falkordbcypher"
	toolfalkordbexecutecypher "github.com/googleapis/mcp-toolbox/internal/tools/falkordb/falkordbexecutecypher"
	toolfirebirdexecutesql "github.com/googleapis/mcp-toolbox/internal/tools/firebird/firebirdexecutesql"
	toolfirebirdsql "github.com/googleapis/mcp-toolbox/internal/tools/firebird/firebirdsql"
	toolhttp "github.com/googleapis/mcp-toolbox/internal/tools/http"
	toolmindsdbexecutesql "github.com/googleapis/mcp-toolbox/internal/tools/mindsdb/mindsdbexecutesql"
	toolmindsdbsql "github.com/googleapis/mcp-toolbox/internal/tools/mindsdb/mindsdbsql"
	toolmongodbaggregate "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbaggregate"
	toolmongodbdeletemany "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbdeletemany"
	toolmongodbdeleteone "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbdeleteone"
	toolmongodbfind "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbfind"
	toolmongodbfindone "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbfindone"
	toolmongodbinsertmany "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbinsertmany"
	toolmongodbinsertone "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbinsertone"
	toolmongodbupdatemany "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbupdatemany"
	toolmongodbupdateone "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbupdateone"
	toolmssqlexecutesql "github.com/googleapis/mcp-toolbox/internal/tools/mssql/mssqlexecutesql"
	toolmssqlsql "github.com/googleapis/mcp-toolbox/internal/tools/mssql/mssqlsql"
	toolmysqlexecutesql "github.com/googleapis/mcp-toolbox/internal/tools/mysql/mysqlexecutesql"
	toolmysqlsql "github.com/googleapis/mcp-toolbox/internal/tools/mysql/mysqlsql"
	toolneo4jcypher "github.com/googleapis/mcp-toolbox/internal/tools/neo4j/neo4jcypher"
	toolneo4jexecutecypher "github.com/googleapis/mcp-toolbox/internal/tools/neo4j/neo4jexecutecypher"
	tooloceanbaseexecutesql "github.com/googleapis/mcp-toolbox/internal/tools/oceanbase/oceanbaseexecutesql"
	tooloceanbasesql "github.com/googleapis/mcp-toolbox/internal/tools/oceanbase/oceanbasesql"
	tooloracleexecutesql "github.com/googleapis/mcp-toolbox/internal/tools/oracle/oracleexecutesql"
	tooloraclesql "github.com/googleapis/mcp-toolbox/internal/tools/oracle/oraclesql"
	toolpostgresexecutesql "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgresexecutesql"
	toolpostgressql "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgressql"
	toolredis "github.com/googleapis/mcp-toolbox/internal/tools/redis"
	toolscyllacql "github.com/googleapis/mcp-toolbox/internal/tools/scylladb/scyllacql"
	toolsinglestoreexecutesql "github.com/googleapis/mcp-toolbox/internal/tools/singlestore/singlestoreexecutesql"
	toolsinglestoresql "github.com/googleapis/mcp-toolbox/internal/tools/singlestore/singlestoresql"
	toolsnowflakeexecutesql "github.com/googleapis/mcp-toolbox/internal/tools/snowflake/snowflakeexecutesql"
	toolsnowflakesql "github.com/googleapis/mcp-toolbox/internal/tools/snowflake/snowflakesql"
	toolsqliteexecutesql "github.com/googleapis/mcp-toolbox/internal/tools/sqlite/sqliteexecutesql"
	toolsqlitesql "github.com/googleapis/mcp-toolbox/internal/tools/sqlite/sqlitesql"
	tooltidbexecutesql "github.com/googleapis/mcp-toolbox/internal/tools/tidb/tidbexecutesql"
	tooltidbsql "github.com/googleapis/mcp-toolbox/internal/tools/tidb/tidbsql"
	tooltrinoexecutesql "github.com/googleapis/mcp-toolbox/internal/tools/trino/trinoexecutesql"
	tooltrinosql "github.com/googleapis/mcp-toolbox/internal/tools/trino/trinosql"
	toolvalkey "github.com/googleapis/mcp-toolbox/internal/tools/valkey"
	toolyugabytedbsql "github.com/googleapis/mcp-toolbox/internal/tools/yugabytedbsql"
)

// FieldSchema describes a single field in a JSON Schema object for dynamic forms.
type FieldSchema struct {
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

// TypeDescriptor defines a source or tool type and its dynamic form schema.
type TypeDescriptor struct {
	Type        string        `json:"type"`
	SourceType  string        `json:"sourceType,omitempty"`
	Label       string        `json:"label"`
	Category    string        `json:"category"` // source | tool
	Description string        `json:"description"`
	Fields      []FieldSchema `json:"fields"`
}

// Registering a driver here links its decoder and derives editor fields from its YAML contract.
func BuiltinSchemas() map[string][]TypeDescriptor {
	return map[string][]TypeDescriptor{
		"sources": {
			describe("arcadedb", "ArcadeDB", "", srcarcadedb.Config{}),
			describe("cassandra", "Cassandra", "", srccassandra.Config{}),
			describe("clickhouse", "ClickHouse", "", srcclickhouse.Config{}),
			describe("cockroachdb", "CockroachDB", "", srccockroachdb.Config{}),
			describe("couchbase", "Couchbase", "", srccouchbase.Config{}),
			describe("dgraph", "Dgraph", "", srcdgraph.Config{}),
			describe("elasticsearch", "Elasticsearch", "", srcelasticsearch.Config{}),
			describe("falkordb", "FalkorDB", "", srcfalkordb.Config{}),
			describe("firebird", "Firebird", "", srcfirebird.Config{}),
			describe("http", "HTTP", "", srchttp.Config{}),
			describe("mindsdb", "MindsDB", "", srcmindsdb.Config{}),
			describe("mongodb", "MongoDB", "", srcmongodb.Config{}),
			describe("mssql", "SQL Server", "", srcmssql.Config{}),
			describe("mysql", "MySQL", "", srcmysql.Config{}),
			describe("neo4j", "Neo4j", "", srcneo4j.Config{}),
			describe("oceanbase", "OceanBase", "", srcoceanbase.Config{}),
			describe("oracle", "Oracle", "", srcoracle.Config{}),
			describe("postgres", "PostgreSQL", "", srcpostgres.Config{}),
			describe("redis", "Redis", "", srcredis.Config{}),
			describe("scylladb", "ScyllaDB", "", srcscylladb.Config{}),
			describe("singlestore", "SingleStore", "", srcsinglestore.Config{}),
			describe("snowflake", "Snowflake", "", srcsnowflake.Config{}),
			describe("sqlite", "SQLite", "", srcsqlite.Config{}),
			describe("tidb", "TiDB", "", srctidb.Config{}),
			describe("trino", "Trino", "", srctrino.Config{}),
			describe("valkey", "Valkey", "", srcvalkey.Config{}),
			describe("yugabytedb", "YugabyteDB", "", srcyugabytedb.Config{}),
		},
		"tools": {
			describe("clickhouse-sql", "参数化 SQL", "clickhouse", toolclickhousesql.Config{}),
			describe("cockroachdb-sql", "参数化 SQL", "cockroachdb", toolcockroachdbsql.Config{}),
			describe("couchbase-sql", "参数化 SQL", "couchbase", toolcouchbase.Config{}),
			describe("elasticsearch-esql", "ES|QL 查询", "elasticsearch", toolelasticsearchesql.Config{}),
			describe("falkordb-cypher", "Cypher 查询", "falkordb", toolfalkordbcypher.Config{}),
			describe("firebird-sql", "参数化 SQL", "firebird", toolfirebirdsql.Config{}),
			describe("mindsdb-sql", "参数化 SQL", "mindsdb", toolmindsdbsql.Config{}),
			describe("mongodb-find", "查询文档", "mongodb", toolmongodbfind.Config{}),
			describe("mssql-sql", "参数化 SQL", "mssql", toolmssqlsql.Config{}),
			describe("mysql-sql", "参数化 SQL", "mysql", toolmysqlsql.Config{}),
			describe("neo4j-cypher", "Cypher 查询", "neo4j", toolneo4jcypher.Config{}),
			describe("oceanbase-sql", "参数化 SQL", "oceanbase", tooloceanbasesql.Config{}),
			describe("oracle-sql", "参数化 SQL", "oracle", tooloraclesql.Config{}),
			describe("postgres-sql", "参数化 SQL", "postgres", toolpostgressql.Config{}),
			describe("singlestore-sql", "参数化 SQL", "singlestore", toolsinglestoresql.Config{}),
			describe("snowflake-sql", "参数化 SQL", "snowflake", toolsnowflakesql.Config{}),
			describe("sqlite-sql", "参数化 SQL", "sqlite", toolsqlitesql.Config{}),
			describe("tidb-sql", "参数化 SQL", "tidb", tooltidbsql.Config{}),
			describe("trino-sql", "参数化 SQL", "trino", tooltrinosql.Config{}),
			describe("yugabytedb-sql", "参数化 SQL", "yugabytedb", toolyugabytedbsql.Config{}),
			describe("arcadedb-execute-cypher", "自由 Cypher", "arcadedb", toolarcadedbexecutecypher.Config{}),
			describe("arcadedb-execute-sql", "自由 SQL", "arcadedb", toolarcadedbexecutesql.Config{}),
			describe("cassandra-cql", "CQL 查询", "cassandra", toolcassandracql.Config{}),
			describe("clickhouse-execute-sql", "自由 SQL", "clickhouse", toolclickhouseexecutesql.Config{}),
			describe("cockroachdb-execute-sql", "自由 SQL", "cockroachdb", toolcockroachdbexecutesql.Config{}),
			describe("dgraph-dql", "DQL 查询", "dgraph", tooldgraph.Config{}),
			describe("elasticsearch-execute-esql", "自由 ES|QL", "elasticsearch", toolelasticsearchexecuteesql.Config{}),
			describe("falkordb-execute-cypher", "自由 Cypher", "falkordb", toolfalkordbexecutecypher.Config{}),
			describe("firebird-execute-sql", "自由 SQL", "firebird", toolfirebirdexecutesql.Config{}),
			describe("http", "HTTP 请求", "http", toolhttp.Config{}),
			describe("mindsdb-execute-sql", "自由 SQL", "mindsdb", toolmindsdbexecutesql.Config{}),
			describe("mongodb-aggregate", "聚合查询", "mongodb", toolmongodbaggregate.Config{}),
			describe("mongodb-delete-many", "批量删除", "mongodb", toolmongodbdeletemany.Config{}),
			describe("mongodb-delete-one", "删除单条", "mongodb", toolmongodbdeleteone.Config{}),
			describe("mongodb-find-one", "查询单条", "mongodb", toolmongodbfindone.Config{}),
			describe("mongodb-insert-many", "批量插入", "mongodb", toolmongodbinsertmany.Config{}),
			describe("mongodb-insert-one", "插入单条", "mongodb", toolmongodbinsertone.Config{}),
			describe("mongodb-update-many", "批量更新", "mongodb", toolmongodbupdatemany.Config{}),
			describe("mongodb-update-one", "更新单条", "mongodb", toolmongodbupdateone.Config{}),
			describe("mssql-execute-sql", "自由 SQL", "mssql", toolmssqlexecutesql.Config{}),
			describe("mysql-execute-sql", "自由 SQL", "mysql", toolmysqlexecutesql.Config{}),
			describe("neo4j-execute-cypher", "自由 Cypher", "neo4j", toolneo4jexecutecypher.Config{}),
			describe("oceanbase-execute-sql", "自由 SQL", "oceanbase", tooloceanbaseexecutesql.Config{}),
			describe("oracle-execute-sql", "自由 SQL", "oracle", tooloracleexecutesql.Config{}),
			describe("postgres-execute-sql", "自由 SQL", "postgres", toolpostgresexecutesql.Config{}),
			describe("redis", "Redis 命令", "redis", toolredis.Config{}),
			describe("scylladb-cql", "CQL 查询", "scylladb", toolscyllacql.Config{}),
			describe("singlestore-execute-sql", "自由 SQL", "singlestore", toolsinglestoreexecutesql.Config{}),
			describe("snowflake-execute-sql", "自由 SQL", "snowflake", toolsnowflakeexecutesql.Config{}),
			describe("sqlite-execute-sql", "自由 SQL", "sqlite", toolsqliteexecutesql.Config{}),
			describe("tidb-execute-sql", "自由 SQL", "tidb", tooltidbexecutesql.Config{}),
			describe("trino-execute-sql", "自由 SQL", "trino", tooltrinoexecutesql.Config{}),
			describe("valkey", "Valkey 命令", "valkey", toolvalkey.Config{}),
		},
	}
}

var fieldLabels = map[string]string{
	"host":               "主机地址",
	"port":               "端口",
	"maxOpenConns":       "最大连接数",
	"maxIdleConns":       "最大空闲连接数",
	"maxLifetimeSeconds": "连接最大生命周期（秒）",
	"maxIdleSeconds":     "最大空闲时间（秒）",
	"connectTimeout":     "连接超时（秒）",
	"queryParams":        "连接参数（JSON）",
	"user":               "用户名",
	"username":           "用户名",
	"database":           "数据库",
	"password":           "密码",
	"uri":                "连接 URI",
	"baseUrl":            "基础 URL",
	"timeout":            "超时时间",
	"addresses":          "服务地址",
	"address":            "节点地址",
	"hosts":              "主机列表",
	"connectionString":   "连接字符串",
	"bucket":             "存储桶",
	"scope":              "作用域",
	"keyspace":           "键空间",
	"graph":              "图名称",
	"account":            "账户",
	"warehouse":          "计算仓库",
	"path":               "请求路径",
	"method":             "请求方法",
	"headers":            "请求头",
	"requestBody":        "请求体",
	"commands":           "命令列表",
	"collection":         "集合",
	"filterPayload":      "查询条件",
	"limit":              "返回上限",
	"readOnly":           "只读模式",
	"query":              "查询语句",
	"statement":          "查询语句",
	"parameters":         "输入参数",
	"includeQueryMeta":   "返回查询元数据",
}

func describe(id, label, source string, config any) TypeDescriptor {
	d := TypeDescriptor{Type: id, Label: label, SourceType: source, Category: "source", Description: label, Fields: []FieldSchema{}}
	if source != "" {
		d.Category = "tool"
	}
	t := reflect.TypeOf(config)
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		key := strings.Split(sf.Tag.Get("yaml"), ",")[0]
		switch key {
		case "useOCI", "tnsAdmin":
			if !slices.Contains(sql.Drivers(), "godror") {
				continue
			}
		case "", "-", "name", "type", "source", "useGCPIAM":
			continue
		}
		f := FieldSchema{Name: key, Title: fieldLabels[key], Required: strings.Contains(sf.Tag.Get("validate"), "required"), Secret: crypto.IsSensitiveKey(key)}
		if id == "mysql" && key == "database" {
			f.Required = true
			f.Placeholder = "填写要连接的数据库名称"
		}
		if f.Title == "" {
			f.Title = key
		}
		ft := sf.Type
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		switch ft.Kind() {
		case reflect.Bool:
			f.Type = "boolean"
		case reflect.String:
			f.Type = "string"
		case reflect.Array, reflect.Slice:
			f.Type = "array"
		case reflect.Map, reflect.Struct, reflect.Interface:
			f.Type = "json"
		default:
			f.Type = "integer"
		}
		switch key {
		case "address", "addresses", "hosts":
			if f.Type == "array" {
				f.Placeholder = `["127.0.0.1"]`
			}
			if id == "redis" || id == "valkey" {
				f.Placeholder = `["127.0.0.1:6379"]`
			}
			if id == "elasticsearch" {
				f.Placeholder = `["https://example.com:9200"]`
			}
		case "method":
			f.Enum = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}
			f.Default = "GET"
		case "path":
			f.Placeholder = "/v1/orders"
		case "host":
			f.Placeholder = "127.0.0.1"
		case "baseUrl":
			f.Placeholder = "https://api.example.com"
		case "database":
			if id == "sqlite" {
				f.Title = "数据库文件路径"
				f.Placeholder = "./data/app.db"
			}
		case "requestBody":
			f.Type = "text"
		case "port":
			f.Placeholder = map[string]string{"mysql": "3306", "postgres": "5432", "mssql": "1433", "clickhouse": "9000", "oracle": "1521", "tidb": "4000", "cockroachdb": "26257", "yugabytedb": "5433", "oceanbase": "2881", "trino": "8080", "firebird": "3050", "singlestore": "3306", "falkordb": "6379"}[id]
		}
		d.Fields = append(d.Fields, f)
	}
	return d
}
