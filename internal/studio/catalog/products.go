package catalog

import (
	"slices"
	"strings"
	"sync"

	srcarcadedb "github.com/googleapis/mcp-toolbox/internal/sources/arcadedb"
	srccassandra "github.com/googleapis/mcp-toolbox/internal/sources/cassandra"
	srcclickhouse "github.com/googleapis/mcp-toolbox/internal/sources/clickhouse"
	srccockroachdb "github.com/googleapis/mcp-toolbox/internal/sources/cockroachdb"
	srccouchbase "github.com/googleapis/mcp-toolbox/internal/sources/couchbase"
	srcdgraph "github.com/googleapis/mcp-toolbox/internal/sources/dgraph"
	srcdoris "github.com/googleapis/mcp-toolbox/internal/sources/doris"
	srcelasticsearch "github.com/googleapis/mcp-toolbox/internal/sources/elasticsearch"
	srcfalkordb "github.com/googleapis/mcp-toolbox/internal/sources/falkordb"
	srcfirebird "github.com/googleapis/mcp-toolbox/internal/sources/firebird"
	srchttp "github.com/googleapis/mcp-toolbox/internal/sources/http"
	srcjdbc "github.com/googleapis/mcp-toolbox/internal/sources/jdbc"
	srcmariadb "github.com/googleapis/mcp-toolbox/internal/sources/mariadb"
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
	srcstarrocks "github.com/googleapis/mcp-toolbox/internal/sources/starrocks"
	srctidb "github.com/googleapis/mcp-toolbox/internal/sources/tidb"
	srctrino "github.com/googleapis/mcp-toolbox/internal/sources/trino"
	srcvalkey "github.com/googleapis/mcp-toolbox/internal/sources/valkey"
	srcyugabytedb "github.com/googleapis/mcp-toolbox/internal/sources/yugabytedb"
)

var (
	registryOnce sync.Once
	registry     []Product
	byID         map[string]Product
)

func firstPort(placeholder string) func(*Field) {
	return func(f *Field) {
		f.Placeholder = placeholder
		f.Default = placeholder
	}
}

func buildRegistry() {
	portField := func(port string) map[string]func(*Field) {
		return map[string]func(*Field){
			"port": firstPort(port),
		}
	}
	hostField := map[string]func(*Field){
		"host": func(f *Field) { f.Placeholder = "127.0.0.1" },
	}
	merge := func(base map[string]func(*Field), extra map[string]func(*Field)) map[string]func(*Field) {
		out := map[string]func(*Field){}
		for k, v := range base {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	mysqlOverrides := merge(merge(hostField, portField("3306")), map[string]func(*Field){
		"database": func(f *Field) {
			f.Required = true
			f.Placeholder = "填写要连接的数据库名称"
		},
	})
	pgOverrides := merge(merge(hostField, portField("5432")), map[string]func(*Field){
		"password": func(f *Field) { f.Required = true },
	})
	sqliteOverrides := map[string]func(*Field){
		"database": func(f *Field) {
			f.Title = "数据库文件路径"
			f.Placeholder = "./data/app.db"
		},
	}

	catalog := []Product{
		// ------------------------------------------------------------------
		// Relational / SQL products
		// ------------------------------------------------------------------
		{
			ID: "mysql", Label: "MySQL", Category: "relational", Protocol: "mysql", Dialect: "mysql", Driver: "go-sql-driver/mysql", Model: "sql",
			Description: "MySQL 协议关系型数据库", DefaultPort: "3306",
			Capabilities: []Capability{CapProbe, CapSchema, CapQuery, CapExecute}, ReadOnlyVerification: true,
			ToolTypes:        []string{"mysql-sql", "mysql-execute-sql"},
			PrebuiltToolKeys: []string{"mysql"},
		},
		{
			ID: "mariadb", Label: "MariaDB", Category: "relational", Protocol: "mysql", Dialect: "mysql", Driver: "go-sql-driver/mysql", Model: "sql",
			Description: "MariaDB 关系型数据库（复用 MySQL 协议）", DefaultPort: "3306",
			Capabilities: []Capability{CapProbe, CapSchema, CapQuery}, ReadOnlyVerification: true,
			ToolTypes: []string{"mariadb-sql"},
		},
		{
			ID: "postgres", Label: "PostgreSQL", Category: "relational", Protocol: "postgres", Dialect: "postgres", Driver: "pgx/v5", Model: "sql",
			Description: "PostgreSQL 协议关系型数据库", DefaultPort: "5432",
			Capabilities: []Capability{CapProbe, CapSchema, CapQuery, CapExecute}, ReadOnlyVerification: true,
			ToolTypes:        []string{"postgres-sql", "postgres-execute-sql"},
			PrebuiltToolKeys: []string{"postgres"},
		},
		{
			ID: "sqlite", Label: "SQLite", Category: "relational", Protocol: "sqlite", Dialect: "sqlite", Driver: "modernc.org/sqlite", Model: "sql",
			Description:  "本地文件型嵌入式数据库",
			Capabilities: []Capability{CapProbe, CapSchema, CapQuery, CapExecute}, ReadOnlyVerification: true,
			ToolTypes:        []string{"sqlite-sql", "sqlite-execute-sql"},
			PrebuiltToolKeys: []string{"sqlite"},
		},
		{
			ID: "cockroachdb", Label: "CockroachDB", Category: "relational", Protocol: "postgres", Dialect: "postgres", Driver: "pgx/v5", Model: "sql",
			Description: "PostgreSQL 协议分布式 SQL 数据库", DefaultPort: "26257",
			Capabilities: []Capability{CapProbe, CapSchema, CapQuery, CapExecute}, ReadOnlyVerification: true,
			ToolTypes: []string{"cockroachdb-sql", "cockroachdb-execute-sql"},
		},
		{
			ID: "yugabytedb", Label: "YugabyteDB", Category: "relational", Protocol: "postgres", Dialect: "postgres", Driver: "pgx/v5", Model: "sql",
			Description: "PostgreSQL 协议分布式数据库（参数化查询）", DefaultPort: "5433",
			Capabilities: []Capability{CapProbe, CapSchema, CapQuery}, ReadOnlyVerification: true,
			ToolTypes: []string{"yugabytedb-sql"},
		},
		{
			ID: "tidb", Label: "TiDB", Category: "relational", Protocol: "mysql", Dialect: "mysql", Driver: "go-sql-driver/mysql", Model: "sql",
			Description: "MySQL 协议分布式 HTAP 数据库", DefaultPort: "4000",
			Capabilities: []Capability{CapProbe, CapSchema, CapQuery, CapExecute}, ReadOnlyVerification: true,
			ToolTypes: []string{"tidb-sql", "tidb-execute-sql"},
		},
		{
			ID: "oceanbase", Label: "OceanBase", Category: "relational", Protocol: "mysql", Dialect: "mysql", Driver: "go-sql-driver/mysql", Model: "sql",
			Description: "MySQL 协议分布式关系数据库", DefaultPort: "2881",
			Capabilities: []Capability{CapProbe, CapQuery, CapExecute}, ReadOnlyVerification: true,
			ToolTypes: []string{"oceanbase-sql", "oceanbase-execute-sql"},
		},
		{
			ID: "mssql", Label: "SQL Server", Category: "relational", Protocol: "sqlserver", Dialect: "mssql", Driver: "microsoft/go-mssqldb", Model: "sql",
			Description: "Microsoft SQL Server 关系数据库", DefaultPort: "1433",
			Capabilities: []Capability{CapProbe, CapSchema, CapQuery, CapExecute}, ReadOnlyVerification: true,
			ToolTypes:        []string{"mssql-sql", "mssql-execute-sql"},
			PrebuiltToolKeys: []string{"mssql"},
		},
		{
			ID: "oracle", Label: "Oracle", Category: "relational", Protocol: "oracle", Dialect: "oracle", Driver: "godror", Model: "sql",
			Description: "Oracle 数据库", DefaultPort: "1521",
			Capabilities: []Capability{CapProbe, CapQuery, CapExecute}, ReadOnlyVerification: false,
			ToolTypes: []string{"oracle-sql", "oracle-execute-sql"},
		},
		{
			ID: "firebird", Label: "Firebird", Category: "relational", Protocol: "firebird", Dialect: "firebird", Driver: "firebirdsql", Model: "sql",
			Description: "Firebird 关系数据库", DefaultPort: "3050",
			Capabilities: []Capability{CapProbe, CapQuery, CapExecute}, ReadOnlyVerification: true,
			ToolTypes: []string{"firebird-sql", "firebird-execute-sql"},
		},
		// ------------------------------------------------------------------
		// Analytics / warehouse products
		// ------------------------------------------------------------------
		{
			ID: "clickhouse", Label: "ClickHouse", Category: "analytics", Protocol: "clickhouse", Dialect: "clickhouse", Driver: "clickhouse-go/v2", Model: "sql",
			Description: "ClickHouse 列式分析数据库", DefaultPort: "9000",
			Capabilities: []Capability{CapProbe, CapSchema, CapQuery, CapExecute}, ReadOnlyVerification: true,
			ToolTypes:        []string{"clickhouse-sql", "clickhouse-execute-sql"},
			PrebuiltToolKeys: []string{"clickhouse"},
		},
		{
			ID: "starrocks", Label: "StarRocks", Category: "analytics", Protocol: "mysql", Dialect: "mysql", Driver: "go-sql-driver/mysql", Model: "sql",
			Description: "StarRocks 实时分析数据库（复用 MySQL 协议，仅参数化查询）", DefaultPort: "9030",
			Capabilities: []Capability{CapProbe, CapSchema, CapQuery}, ReadOnlyVerification: true,
			ToolTypes: []string{"starrocks-sql"},
		},
		{
			ID: "doris", Label: "Apache Doris", Category: "analytics", Protocol: "mysql", Dialect: "mysql", Driver: "go-sql-driver/mysql", Model: "sql",
			Description: "Apache Doris 分析型数据库（复用 MySQL 协议，仅参数化查询）", DefaultPort: "9030",
			Capabilities: []Capability{CapProbe, CapSchema, CapQuery}, ReadOnlyVerification: true,
			ToolTypes: []string{"doris-sql"},
		},
		{
			ID: "singlestore", Label: "SingleStore", Category: "analytics", Protocol: "mysql", Dialect: "mysql", Driver: "go-sql-driver/mysql", Model: "sql",
			Description: "MySQL 协议实时分析数据库", DefaultPort: "3306",
			Capabilities: []Capability{CapProbe, CapQuery, CapExecute}, ReadOnlyVerification: true,
			ToolTypes: []string{"singlestore-sql", "singlestore-execute-sql"},
		},
		{
			ID: "snowflake", Label: "Snowflake", Category: "analytics", Protocol: "snowflake", Dialect: "snowflake", Driver: "gosnowflake/v2", Model: "sql",
			Description:  "Snowflake 云数据仓库",
			Capabilities: []Capability{CapProbe, CapQuery, CapExecute}, ReadOnlyVerification: true,
			ToolTypes: []string{"snowflake-sql", "snowflake-execute-sql"},
		},
		{
			ID: "trino", Label: "Trino", Category: "analytics", Protocol: "trino", Dialect: "trino", Driver: "trino-go-client", Model: "sql",
			Description: "Trino 分布式查询引擎", DefaultPort: "8080",
			Capabilities: []Capability{CapProbe, CapQuery, CapExecute}, ReadOnlyVerification: true,
			ToolTypes: []string{"trino-sql", "trino-execute-sql"},
		},
		{
			ID: "mindsdb", Label: "MindsDB", Category: "analytics", Protocol: "mysql", Dialect: "mysql", Driver: "go-sql-driver/mysql", Model: "sql",
			Description: "MindsDB 机器学习与 SQL 查询层", DefaultPort: "47335",
			Capabilities: []Capability{CapProbe, CapQuery, CapExecute}, ReadOnlyVerification: true,
			ToolTypes: []string{"mindsdb-sql", "mindsdb-execute-sql"},
		},
		// ------------------------------------------------------------------
		// Document / search products
		// ------------------------------------------------------------------
		{
			ID: "mongodb", Label: "MongoDB", Category: "document", Protocol: "mongodb", Dialect: "mongodb", Driver: "mongo-driver/v2", Model: "document",
			Description:  "MongoDB 文档数据库（集合与索引浏览、文档查询与写入）",
			Capabilities: []Capability{CapProbe, CapSchema, CapQuery, CapOperate},
			ToolTypes: []string{
				"mongodb-find", "mongodb-find-one", "mongodb-aggregate",
				"mongodb-insert-one", "mongodb-insert-many",
				"mongodb-update-one", "mongodb-update-many",
				"mongodb-delete-one", "mongodb-delete-many",
			},
		},
		{
			ID: "couchbase", Label: "Couchbase", Category: "document", Protocol: "couchbase", Dialect: "couchbase", Driver: "gocb/v2", Model: "document",
			Description: "Couchbase 文档数据库", DefaultPort: "8091",
			Capabilities: []Capability{CapProbe, CapQuery}, ReadOnlyVerification: true,
			ToolTypes: []string{"couchbase-sql"},
		},
		{
			ID: "elasticsearch", Label: "Elasticsearch", Category: "document", Protocol: "elasticsearch", Dialect: "esql", Driver: "go-elasticsearch/v9", Model: "search",
			Description: "Elasticsearch 搜索与分析引擎", DefaultPort: "9200",
			Capabilities: []Capability{CapProbe, CapQuery, CapExecute}, ReadOnlyVerification: true,
			ToolTypes: []string{"elasticsearch-esql", "elasticsearch-execute-esql"},
		},
		// ------------------------------------------------------------------
		// Key-value / wide-column products
		// ------------------------------------------------------------------
		{
			ID: "redis", Label: "Redis", Category: "keyvalue", Protocol: "redis", Dialect: "redis", Driver: "go-redis/v9", Model: "keyvalue",
			Description: "Redis 键值数据库（键与类型浏览、命令调用）", DefaultPort: "6379",
			Capabilities: []Capability{CapProbe, CapSchema, CapOperate},
			ToolTypes:    []string{"redis"},
		},
		{
			ID: "valkey", Label: "Valkey", Category: "keyvalue", Protocol: "redis", Dialect: "redis", Driver: "valkey-go", Model: "keyvalue",
			Description: "Valkey 键值数据库（Redis 协议兼容）", DefaultPort: "6379",
			Capabilities: []Capability{CapProbe, CapOperate},
			ToolTypes:    []string{"valkey"},
		},
		{
			ID: "cassandra", Label: "Cassandra", Category: "keyvalue", Protocol: "cassandra", Dialect: "cql", Driver: "gocql", Model: "sql",
			Description: "Cassandra 宽列数据库", DefaultPort: "9042",
			Capabilities: []Capability{CapProbe, CapQuery},
			ToolTypes:    []string{"cassandra-cql"},
		},
		{
			ID: "scylladb", Label: "ScyllaDB", Category: "keyvalue", Protocol: "cassandra", Dialect: "cql", Driver: "gocql", Model: "sql",
			Description: "ScyllaDB 宽列数据库（Cassandra 协议兼容）", DefaultPort: "9042",
			Capabilities: []Capability{CapProbe, CapQuery},
			ToolTypes:    []string{"scylladb-cql"},
		},
		// ------------------------------------------------------------------
		// Graph products
		// ------------------------------------------------------------------
		{
			ID: "neo4j", Label: "Neo4j", Category: "graph", Protocol: "neo4j", Dialect: "cypher", Driver: "neo4j-go-driver/v6", Model: "graph",
			Description: "Neo4j 图数据库", DefaultPort: "7687",
			Capabilities: []Capability{CapProbe, CapQuery, CapExecute}, ReadOnlyVerification: true,
			ToolTypes: []string{"neo4j-cypher", "neo4j-execute-cypher"},
		},
		{
			ID: "dgraph", Label: "Dgraph", Category: "graph", Protocol: "dgraph", Dialect: "dql", Driver: "dgo", Model: "graph",
			Description: "Dgraph 图数据库", DefaultPort: "9080",
			Capabilities: []Capability{CapProbe, CapQuery}, ReadOnlyVerification: true,
			ToolTypes: []string{"dgraph-dql"},
		},
		{
			ID: "arcadedb", Label: "ArcadeDB", Category: "graph", Protocol: "arcadedb", Dialect: "sql", Driver: "arcadedb-http", Model: "graph",
			Description: "ArcadeDB 多模型数据库", DefaultPort: "2480",
			Capabilities: []Capability{CapProbe, CapExecute}, ReadOnlyVerification: false,
			ToolTypes: []string{"arcadedb-execute-sql", "arcadedb-execute-cypher"},
		},
		{
			ID: "falkordb", Label: "FalkorDB", Category: "graph", Protocol: "redis", Dialect: "cypher", Driver: "falkordb-go/v2", Model: "graph",
			Description: "FalkorDB 图数据库（Redis 协议）", DefaultPort: "6379",
			Capabilities: []Capability{CapProbe, CapQuery, CapExecute}, ReadOnlyVerification: true,
			ToolTypes: []string{"falkordb-cypher", "falkordb-execute-cypher"},
		},
		// ------------------------------------------------------------------
		// Optional JDBC products / administrator presets
		// ------------------------------------------------------------------
		{
			ID: "dameng", Label: "达梦数据库", Category: "relational", Protocol: "jdbc", Dialect: "sql", Driver: "jdbc-preset", Model: "sql",
			Description: "达梦数据库（需部署管理员预置厂商 JDBC 驱动）", DefaultPort: "5236",
			Capabilities: []Capability{CapProbe, CapSchema, CapQuery}, ReadOnlyVerification: true,
			ToolTypes: []string{"dameng-sql"}, presetProduct: true,
		},
		{
			ID: "kingbase", Label: "人大金仓", Category: "relational", Protocol: "jdbc", Dialect: "sql", Driver: "jdbc-preset", Model: "sql",
			Description: "人大金仓 KingbaseES（需部署管理员预置厂商 JDBC 驱动）", DefaultPort: "54321",
			Capabilities: []Capability{CapProbe, CapSchema, CapQuery}, ReadOnlyVerification: true,
			ToolTypes: []string{"kingbase-sql"}, presetProduct: true,
		},
		{
			ID: "db2", Label: "IBM DB2", Category: "relational", Protocol: "jdbc", Dialect: "sql", Driver: "jdbc-preset", Model: "sql",
			Description: "IBM DB2（需部署管理员预置厂商 JDBC 驱动）", DefaultPort: "50000",
			Capabilities: []Capability{CapProbe, CapSchema, CapQuery}, ReadOnlyVerification: true,
			ToolTypes: []string{"db2-sql"}, presetProduct: true,
		},
		{
			ID: "jdbc", Label: "JDBC（旧版通用适配）", Category: "other", Protocol: "jdbc", Dialect: "jdbc", Driver: "java-jdbc-bridge", Model: "sql",
			Description:  "旧版通用 JDBC 适配，仅保留已有连接与工具引用，不作为新建数据源类型",
			Capabilities: []Capability{CapProbe, CapSchema, CapQuery}, ReadOnlyVerification: true,
			OptionalComponent: "jdbc-bridge",
			ToolTypes:         []string{"jdbc-sql"},
		},
		// ------------------------------------------------------------------
		// HTTP API product
		// ------------------------------------------------------------------
		{
			ID: "http", Label: "HTTP", Category: "api", Protocol: "http", Dialect: "http", Driver: "net/http", Model: "http",
			Description:  "HTTP 接口数据源",
			Capabilities: []Capability{CapProbe, CapOperate},
			ToolTypes:    []string{"http"},
		},
	}

	// Attach reflection-derived fields and product-specific defaults.
	overrides := map[string]map[string]func(*Field){
		"mysql":     mysqlOverrides,
		"mariadb":   mysqlOverrides,
		"tidb":      mysqlOverrides,
		"oceanbase": mysqlOverrides,
		"starrocks": merge(merge(hostField, portField("9030")), map[string]func(*Field){
			"database": func(f *Field) { f.Required = true; f.Placeholder = "填写要连接的数据库名称" },
		}),
		"doris": merge(merge(hostField, portField("9030")), map[string]func(*Field){
			"database": func(f *Field) { f.Required = true; f.Placeholder = "填写要连接的数据库名称" },
		}),
		"singlestore": mysqlOverrides,
		"mindsdb":     mysqlOverrides,
		"postgres":    pgOverrides,
		"cockroachdb": pgOverrides,
		"yugabytedb":  pgOverrides,
		"sqlite":      sqliteOverrides,
		"clickhouse": merge(merge(hostField, portField("9000")), map[string]func(*Field){
			"database": func(f *Field) { f.Placeholder = "default" },
		}),
		"mssql": merge(merge(hostField, portField("1433")), map[string]func(*Field){
			"encrypt": func(f *Field) { f.Placeholder = "disable" },
		}),
		"oracle":   merge(hostField, portField("1521")),
		"firebird": merge(hostField, portField("3050")),
		"redis": merge(map[string]func(*Field){
			"address": func(f *Field) { f.Placeholder = `["127.0.0.1:6379"]`; f.Type = "array" },
		}, nil),
		"valkey": merge(map[string]func(*Field){
			"address": func(f *Field) { f.Placeholder = `["127.0.0.1:6379"]`; f.Type = "array" },
		}, nil),
		"mongodb": map[string]func(*Field){
			"uri": func(f *Field) { f.Placeholder = "mongodb://user:pass@127.0.0.1:27017/demo" },
		},
		"jdbc": map[string]func(*Field){
			"url":          func(f *Field) { f.Placeholder = "jdbc:h2:mem:demo" },
			"driverClass":  func(f *Field) { f.Placeholder = "org.h2.Driver" },
			"queryTimeout": func(f *Field) { f.Placeholder = "15s"; f.Default = "15s" },
			"maxRows":      func(f *Field) { f.Default = 10000 },
		},
		"dameng": merge(merge(hostField, portField("5236")), map[string]func(*Field){
			"database": func(f *Field) { f.Required = true; f.Placeholder = "填写要连接的数据库名称" },
		}),
		"kingbase": merge(merge(hostField, portField("54321")), map[string]func(*Field){
			"database": func(f *Field) { f.Required = true; f.Placeholder = "填写要连接的数据库名称" },
		}),
		"db2": merge(merge(hostField, portField("50000")), map[string]func(*Field){
			"database": func(f *Field) { f.Required = true; f.Placeholder = "填写要连接的数据库名称" },
		}),
	}

	sampleByID := map[string]any{
		"mysql":         srcmysql.Config{},
		"mariadb":       srcmariadb.Config{},
		"tidb":          srctidb.Config{},
		"oceanbase":     srcoceanbase.Config{},
		"starrocks":     srcstarrocks.Config{},
		"doris":         srcdoris.Config{},
		"singlestore":   srcsinglestore.Config{},
		"mindsdb":       srcmindsdb.Config{},
		"postgres":      srcpostgres.Config{},
		"cockroachdb":   srccockroachdb.Config{},
		"yugabytedb":    srcyugabytedb.Config{},
		"sqlite":        srcsqlite.Config{},
		"clickhouse":    srcclickhouse.Config{},
		"mssql":         srcmssql.Config{},
		"oracle":        srcoracle.Config{},
		"firebird":      srcfirebird.Config{},
		"redis":         srcredis.Config{},
		"valkey":        srcvalkey.Config{},
		"cassandra":     srccassandra.Config{},
		"scylladb":      srcscylladb.Config{},
		"mongodb":       srcmongodb.Config{},
		"couchbase":     srccouchbase.Config{},
		"elasticsearch": srcelasticsearch.Config{},
		"neo4j":         srcneo4j.Config{},
		"dgraph":        srcdgraph.Config{},
		"arcadedb":      srcarcadedb.Config{},
		"falkordb":      srcfalkordb.Config{},
		"snowflake":     srcsnowflake.Config{},
		"trino":         srctrino.Config{},
		"http":          srchttp.Config{},
		"jdbc":          srcjdbc.Config{},
		"dameng":        srcjdbc.PresetConfig{},
		"kingbase":      srcjdbc.PresetConfig{},
		"db2":           srcjdbc.PresetConfig{},
	}

	catalog = append(catalog, directoryProducts()...)
	meta := productMetadata()
	for i := range catalog {
		p := &catalog[i]
		p.Type = p.ID
		if p.SourceType == "" {
			p.SourceType = p.ID
		}
		if m, ok := meta[p.ID]; ok {
			p.Aliases = append(p.Aliases, m.Aliases...)
			p.Categories = append(p.Categories, m.Categories...)
		}
		if len(p.Categories) == 0 {
			p.Categories = []string{p.Category}
		}
		p.CategoryLabel = CategoryLabel(p.Category)
		if sample, ok := sampleByID[p.ID]; ok {
			p.Fields = applyFieldOverrides(fieldsFromSample(sample), overrides[p.ID])
		}
		// Keep capabilities ordered canonically.
		ordered := make([]Capability, 0, len(p.Capabilities))
		for _, c := range AllCapabilities {
			if slices.Contains(p.Capabilities, c) {
				ordered = append(ordered, c)
			}
		}
		p.Capabilities = ordered
		refreshed := refreshProductStatus(*p)
		*p = refreshed
	}

	registry = catalog
	byID = make(map[string]Product, len(catalog))
	for _, p := range catalog {
		byID[p.ID] = p
	}
}

type productMeta struct {
	Aliases    []string
	Categories []string
}

func productMetadata() map[string]productMeta {
	rel := []string{"relational"}
	return map[string]productMeta{
		"mysql":         {Aliases: []string{"My SQL"}, Categories: []string{"common", "relational"}},
		"mariadb":       {Aliases: []string{"Maria DB"}, Categories: []string{"common", "relational"}},
		"postgres":      {Aliases: []string{"PG", "Postgres", "PostgreSQL"}, Categories: []string{"common", "relational"}},
		"sqlite":        {Aliases: []string{"SQLite3"}, Categories: []string{"common", "relational", "lightweight"}},
		"mssql":         {Aliases: []string{"MSSQL", "SQLServer", "Microsoft SQL Server"}, Categories: []string{"common", "relational"}},
		"oracle":        {Aliases: []string{"ORA", "Oracle Database", "甲骨文"}, Categories: []string{"common", "relational"}},
		"clickhouse":    {Aliases: []string{"CK", "Click House"}, Categories: []string{"common", "analytics"}},
		"tidb":          {Aliases: []string{"PingCAP TiDB"}, Categories: []string{"common", "relational", "analytics", "domestic"}},
		"oceanbase":     {Aliases: []string{"OB", "OceanBase"}, Categories: []string{"common", "relational", "domestic"}},
		"starrocks":     {Aliases: []string{"SR", "Star Rocks"}, Categories: []string{"common", "analytics", "domestic"}},
		"doris":         {Aliases: []string{"Apache Doris"}, Categories: []string{"common", "analytics", "domestic"}},
		"mongodb":       {Aliases: []string{"Mongo", "Mongo DB"}, Categories: []string{"common", "document"}},
		"redis":         {Aliases: []string{"Redis"}, Categories: []string{"common", "document"}},
		"valkey":        {Aliases: []string{"Valkey"}, Categories: []string{"document"}},
		"cassandra":     {Aliases: []string{"Apache Cassandra"}, Categories: []string{"document"}},
		"scylladb":      {Aliases: []string{"Scylla DB"}, Categories: []string{"document"}},
		"elasticsearch": {Aliases: []string{"ES", "Elastic Search"}, Categories: []string{"common", "document"}},
		"dameng":        {Aliases: []string{"达梦", "DM", "Dameng", "DM8"}, Categories: []string{"relational", "domestic"}},
		"kingbase":      {Aliases: []string{"金仓", "人大金仓", "Kingbase", "KingbaseES"}, Categories: []string{"relational", "domestic"}},
		"db2":           {Aliases: []string{"IBM DB2", "DB2 LUW"}, Categories: []string{"relational"}},
		"cockroachdb":   {Aliases: []string{"CRDB"}, Categories: rel},
		"yugabytedb":    {Aliases: []string{"YB", "Yugabyte"}, Categories: rel},
		"firebird":      {Aliases: []string{"Firebird SQL"}, Categories: []string{"relational", "lightweight"}},
		"singlestore":   {Aliases: []string{"Single Store", "MemSQL"}, Categories: []string{"analytics", "relational"}},
		"snowflake":     {Aliases: []string{"Snowflake"}, Categories: []string{"analytics"}},
		"trino":         {Aliases: []string{"PrestoSQL"}, Categories: []string{"analytics"}},
		"mindsdb":       {Aliases: []string{"Minds DB"}, Categories: []string{"analytics"}},
		"couchbase":     {Aliases: []string{"Couchbase"}, Categories: []string{"document"}},
		"neo4j":         {Aliases: []string{"Neo4J"}, Categories: []string{"graph"}},
		"dgraph":        {Aliases: []string{"Dgraph"}, Categories: []string{"graph"}},
		"arcadedb":      {Aliases: []string{"Arcade DB"}, Categories: []string{"graph"}},
		"falkordb":      {Aliases: []string{"Falkor DB"}, Categories: []string{"graph"}},
		"http":          {Aliases: []string{"HTTP API", "REST"}, Categories: []string{"other"}},
		"jdbc":          {Aliases: []string{"JDBC", "JDBCX"}, Categories: []string{"other"}},
	}
}

func ensureRegistry() {
	registryOnce.Do(buildRegistry)
}

// List returns all catalog products with dynamic installation/availability refreshed.
func List() []Product {
	ensureRegistry()
	out := make([]Product, 0, len(registry))
	for _, p := range registry {
		out = append(out, refreshProductStatus(cloneProduct(p)))
	}
	return out
}

// Get returns one product by stable ID.
func Get(id string) (Product, bool) {
	ensureRegistry()
	p, ok := byID[strings.ToLower(strings.TrimSpace(id))]
	if !ok {
		return Product{}, false
	}
	return refreshProductStatus(cloneProduct(p)), true
}

// ProductForSourceType resolves the product owning a source implementation type.
func ProductForSourceType(sourceType string) (Product, bool) {
	ensureRegistry()
	needle := strings.ToLower(strings.TrimSpace(sourceType))
	for _, p := range registry {
		if strings.ToLower(p.SourceType) == needle || strings.ToLower(p.ID) == needle {
			return refreshProductStatus(cloneProduct(p)), true
		}
	}
	return Product{}, false
}

func cloneProduct(p Product) Product {
	cp := p
	cp.Fields = slices.Clone(p.Fields)
	cp.Capabilities = slices.Clone(p.Capabilities)
	cp.ToolTypes = slices.Clone(p.ToolTypes)
	cp.PrebuiltToolKeys = slices.Clone(p.PrebuiltToolKeys)
	cp.Aliases = slices.Clone(p.Aliases)
	cp.Categories = slices.Clone(p.Categories)
	return cp
}

// Search filters products by query, category and capability. Empty filters
// return all products. Search matches names, aliases, IDs, protocols and descriptions.
func Search(q, category, capability string) []Product {
	all := List()
	q = strings.ToLower(strings.TrimSpace(q))
	category = strings.ToLower(strings.TrimSpace(category))
	var capFilter Capability
	if strings.TrimSpace(capability) != "" {
		if c, err := OperationFromString(capability); err == nil {
			capFilter = c
		}
	}
	out := make([]Product, 0, len(all))
	for _, p := range all {
		if p.Legacy || !p.Selectable {
			continue
		}
		if category != "" && category != "all" {
			matched := strings.EqualFold(p.Category, category) || slices.Contains(p.Categories, category)
			if !matched {
				continue
			}
		}
		if capFilter != "" && !slices.Contains(p.Capabilities, capFilter) {
			continue
		}
		if q != "" {
			haystack := strings.ToLower(strings.Join([]string{
				p.ID, p.Label, strings.Join(p.Aliases, " "), p.Description, p.Category, p.CategoryLabel,
				strings.Join(p.Categories, " "), p.Protocol, p.Dialect, p.Driver, strings.Join(p.ToolTypes, " "),
			}, " "))
			if !strings.Contains(haystack, q) {
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

// Categories returns ordered non-empty picker categories plus the always-present all category.
func Categories() []Category {
	all := List()
	counts := map[string]int{}
	allCount := 0
	for _, p := range all {
		if !p.Selectable || p.Legacy {
			continue
		}
		allCount++
		for _, c := range p.Categories {
			counts[c]++
		}
	}
	out := []Category{}
	for _, id := range categoryOrder {
		if id == "all" {
			out = append(out, Category{ID: "all", Label: CategoryLabel("all"), Count: allCount})
			continue
		}
		if counts[id] > 0 {
			out = append(out, Category{ID: id, Label: CategoryLabel(id), Count: counts[id]})
		}
	}
	return out
}
