package router

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/googleapis/mcp-toolbox/internal/sources"
	srcjdbc "github.com/googleapis/mcp-toolbox/internal/sources/jdbc"
	srcredis "github.com/googleapis/mcp-toolbox/internal/sources/redis"
	"github.com/googleapis/mcp-toolbox/internal/studio/catalog"
	"github.com/jackc/pgx/v5/pgxpool"
	yugapool "github.com/yugabyte/pgx/v5/pgxpool"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// TableSchema describes a database table/view and its columns for the Studio
// structure browser. Indexes are included for SQL products where available.
type TableSchema struct {
	Name      string         `json:"name"`
	Namespace string         `json:"namespace,omitempty"`
	Type      string         `json:"type"`
	Columns   []ColumnSchema `json:"columns"`
	Indexes   []IndexSchema  `json:"indexes,omitempty"`
}

// ColumnSchema describes a single column/field.
type ColumnSchema struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Nullable bool   `json:"nullable"`
	Primary  bool   `json:"primary"`
}

// IndexSchema describes an index and its columns/keys.
type IndexSchema struct {
	Name    string   `json:"name"`
	Unique  bool     `json:"unique"`
	Primary bool     `json:"primary,omitempty"`
	Columns []string `json:"columns"`
}

// ObjectSchema is a product-neutral structure object: SQL table/view,
// document collection, or key-value key.
type ObjectSchema struct {
	Name      string         `json:"name"`
	Namespace string         `json:"namespace,omitempty"`
	Type      string         `json:"type"`
	Columns   []ColumnSchema `json:"columns,omitempty"`
	Indexes   []IndexSchema  `json:"indexes,omitempty"`
}

// SchemaResult is the unified response returned by the structure browser and
// management agent tools.
type SchemaResult struct {
	ProductID string         `json:"productId,omitempty"`
	Protocol  string         `json:"protocol,omitempty"`
	Model     string         `json:"model,omitempty"`
	Supported bool           `json:"supported"`
	Reason    string         `json:"reason,omitempty"`
	Tables    []TableSchema  `json:"tables"`
	Objects   []ObjectSchema `json:"objects,omitempty"`
}

func introspectSourceSchema(ctx context.Context, src sources.Source) (SchemaResult, error) {
	out := SchemaResult{Tables: []TableSchema{}, Objects: []ObjectSchema{}}
	if src != nil {
		if p, ok := catalog.Get(src.SourceType()); ok {
			out.ProductID = p.ID
			out.Protocol = p.Protocol
			out.Model = p.Model
		} else {
			out.ProductID = src.SourceType()
		}
	}

	var (
		tables []TableSchema
		err    error
	)
	switch {
	case hasPostgresPool(src):
		tables, err = introspectPostgres(ctx, postgresPool(src))
	case hasSQLiteDB(src):
		tables, err = introspectSQLite(ctx, sqliteDB(src))
	case hasMySQLPool(src):
		tables, err = introspectMySQL(ctx, mysqlPool(src))
	case hasClickHousePool(src):
		tables, err = introspectClickHouse(ctx, clickHousePool(src))
	case hasMSSQLDB(src):
		tables, err = introspectMSSQL(ctx, mssqlDB(src))
	case hasYugabytePool(src):
		tables, err = introspectYugabyte(ctx, yugabytePool(src))
	case hasJDBCTables(src):
		tables, err = introspectJDBC(ctx, src)
	case hasMongoClient(src):
		objects, mongoErr := introspectMongo(ctx, src)
		if mongoErr != nil {
			return out, mongoErr
		}
		out.Supported = true
		out.Objects = objects
		return out, nil
	case hasRedisClient(src):
		objects, redisErr := introspectRedis(ctx, src)
		if redisErr != nil {
			return out, redisErr
		}
		out.Supported = true
		out.Objects = objects
		return out, nil
	default:
		out.Supported = false
		out.Reason = "该产品暂不支持结构浏览"
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Supported = true
	if tables == nil {
		tables = []TableSchema{}
	}
	out.Tables = tables
	for _, t := range tables {
		out.Objects = append(out.Objects, ObjectSchema{
			Name: t.Name, Namespace: t.Namespace, Type: t.Type, Columns: t.Columns, Indexes: t.Indexes,
		})
	}
	return out, nil
}

// The accessor helpers keep the adapter switch explicit without forcing every
// product package to depend on one shared interface.
func hasPostgresPool(src sources.Source) bool {
	_, ok := src.(interface{ PostgresPool() *pgxpool.Pool })
	return ok
}

func postgresPool(src sources.Source) *pgxpool.Pool {
	return src.(interface{ PostgresPool() *pgxpool.Pool }).PostgresPool()
}

func hasYugabytePool(src sources.Source) bool {
	_, ok := src.(interface{ YugabyteDBPool() *yugapool.Pool })
	return ok
}

func yugabytePool(src sources.Source) *yugapool.Pool {
	return src.(interface{ YugabyteDBPool() *yugapool.Pool }).YugabyteDBPool()
}

func hasSQLiteDB(src sources.Source) bool {
	_, ok := src.(interface{ SQLiteDB() *sql.DB })
	return ok
}

func sqliteDB(src sources.Source) *sql.DB {
	return src.(interface{ SQLiteDB() *sql.DB }).SQLiteDB()
}

func hasMySQLPool(src sources.Source) bool {
	_, ok := src.(interface{ MySQLPool() *sql.DB })
	return ok
}

func mysqlPool(src sources.Source) *sql.DB {
	return src.(interface{ MySQLPool() *sql.DB }).MySQLPool()
}

func hasClickHousePool(src sources.Source) bool {
	_, ok := src.(interface{ ClickHousePool() *sql.DB })
	return ok
}

func clickHousePool(src sources.Source) *sql.DB {
	return src.(interface{ ClickHousePool() *sql.DB }).ClickHousePool()
}

func hasMSSQLDB(src sources.Source) bool {
	_, ok := src.(interface{ MSSQLDB() *sql.DB })
	return ok
}

func mssqlDB(src sources.Source) *sql.DB {
	return src.(interface{ MSSQLDB() *sql.DB }).MSSQLDB()
}

func hasJDBCTables(src sources.Source) bool {
	_, ok := src.(interface {
		JDBCTables(context.Context) ([]srcjdbc.JDBCTable, error)
	})
	return ok
}

func hasMongoClient(src sources.Source) bool {
	_, ok := src.(interface{ MongoClient() *mongo.Client })
	return ok
}

func hasRedisClient(src sources.Source) bool {
	_, ok := src.(interface{ RedisClient() srcredis.RedisClient })
	return ok
}

func introspectSQLite(ctx context.Context, db *sql.DB) ([]TableSchema, error) {
	rows, err := db.QueryContext(ctx, `SELECT name, type FROM sqlite_master WHERE type IN ('table', 'view') AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("query sqlite_master: %w", err)
	}
	defer rows.Close()

	var tables []TableSchema
	for rows.Next() {
		var name, typ string
		if err := rows.Scan(&name, &typ); err != nil {
			return nil, err
		}
		tables = append(tables, TableSchema{Name: name, Type: typ})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range tables {
		escaped := strings.ReplaceAll(tables[i].Name, `"`, `""`)
		colRows, err := db.QueryContext(ctx, fmt.Sprintf(`PRAGMA table_info("%s")`, escaped))
		if err != nil {
			return nil, fmt.Errorf("pragma table_info(%s): %w", tables[i].Name, err)
		}
		for colRows.Next() {
			var cid, notNull, pk int
			var colName, colType string
			var dflt sql.NullString
			if err := colRows.Scan(&cid, &colName, &colType, &notNull, &dflt, &pk); err != nil {
				_ = colRows.Close()
				return nil, err
			}
			tables[i].Columns = append(tables[i].Columns, ColumnSchema{
				Name:     colName,
				Type:     colType,
				Nullable: notNull == 0,
				Primary:  pk > 0,
			})
		}
		_ = colRows.Close()
		idxRows, idxErr := db.QueryContext(ctx, fmt.Sprintf(`PRAGMA index_list("%s")`, escaped))
		if idxErr == nil {
			for idxRows.Next() {
				var seq int
				var idxName string
				var unique int
				var origin string
				var partial int
				if scanErr := idxRows.Scan(&seq, &idxName, &unique, &origin, &partial); scanErr != nil {
					continue
				}
				idx := IndexSchema{Name: idxName, Unique: unique != 0}
				escapedIdx := strings.ReplaceAll(idxName, `"`, `""`)
				if infoRows, infoErr := db.QueryContext(ctx, fmt.Sprintf(`PRAGMA index_info("%s")`, escapedIdx)); infoErr == nil {
					for infoRows.Next() {
						var seqno, cid int
						var colName sql.NullString
						if infoRows.Scan(&seqno, &cid, &colName) == nil && colName.Valid {
							idx.Columns = append(idx.Columns, colName.String)
						}
					}
					_ = infoRows.Close()
				}
				tables[i].Indexes = append(tables[i].Indexes, idx)
			}
			_ = idxRows.Close()
		}
	}
	return tables, nil
}

func introspectPostgres(ctx context.Context, pool *pgxpool.Pool) ([]TableSchema, error) {
	if pool == nil {
		return nil, fmt.Errorf("postgres pool is nil")
	}
	return introspectPostgresPool(ctx, pool)
}

func introspectPostgresPool(ctx context.Context, pool *pgxpool.Pool) ([]TableSchema, error) {
	if pool == nil {
		return nil, fmt.Errorf("postgres-compatible pool is nil")
	}
	rows, err := pool.Query(ctx, `
		SELECT n.nspname, c.relname, a.attname, format_type(a.atttypid, a.atttypmod),
		       NOT a.attnotnull, CASE c.relkind WHEN 'v' THEN 'view' WHEN 'm' THEN 'materialized_view' ELSE 'table' END,
		       COALESCE((SELECT true FROM pg_index i WHERE i.indrelid = c.oid AND i.indisprimary AND a.attnum = ANY(i.indkey)), false)
		FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid
		WHERE c.relkind IN ('r','p','f','v','m') AND a.attnum > 0 AND NOT a.attisdropped
		  AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
		  AND has_schema_privilege(n.oid, 'USAGE') AND has_column_privilege(c.oid, a.attnum, 'SELECT')
		ORDER BY n.nspname, c.relname, a.attnum
	`)
	if err != nil {
		return nil, fmt.Errorf("query postgres schema: %w", err)
	}
	defer rows.Close()

	byName := make(map[string]int)
	var tables []TableSchema
	for rows.Next() {
		var schema, tbl, col, dtype, kind string
		var nullable, primary bool
		if err := rows.Scan(&schema, &tbl, &col, &dtype, &nullable, &kind, &primary); err != nil {
			return nil, err
		}
		key := schema + "." + tbl
		idx, ok := byName[key]
		if !ok {
			idx = len(tables)
			byName[key] = idx
			tables = append(tables, TableSchema{Name: key, Namespace: schema, Type: kind})
		}
		tables[idx].Columns = append(tables[idx].Columns, ColumnSchema{
			Name:     col,
			Type:     dtype,
			Nullable: nullable,
			Primary:  primary,
		})
	}
	return tables, rows.Err()
}

func introspectMySQL(ctx context.Context, db *sql.DB) ([]TableSchema, error) {
	if db == nil {
		return nil, fmt.Errorf("mysql pool is nil")
	}
	rows, err := db.QueryContext(ctx, `
		SELECT c.TABLE_NAME, c.COLUMN_NAME, c.COLUMN_TYPE, c.IS_NULLABLE = 'YES', c.COLUMN_KEY = 'PRI',
		       CASE t.TABLE_TYPE WHEN 'VIEW' THEN 'view' ELSE 'table' END
		FROM information_schema.COLUMNS c
		JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = c.TABLE_SCHEMA AND t.TABLE_NAME = c.TABLE_NAME
		WHERE c.TABLE_SCHEMA = DATABASE()
		ORDER BY c.TABLE_NAME, c.ORDINAL_POSITION
	`)
	if err != nil {
		return nil, fmt.Errorf("query mysql information_schema: %w", err)
	}
	defer rows.Close()

	byName := make(map[string]int)
	var tables []TableSchema
	for rows.Next() {
		var tbl, col, ctype, kind string
		var nullable, pk bool
		if err := rows.Scan(&tbl, &col, &ctype, &nullable, &pk, &kind); err != nil {
			return nil, err
		}
		idx, ok := byName[tbl]
		if !ok {
			idx = len(tables)
			byName[tbl] = idx
			tables = append(tables, TableSchema{Name: tbl, Type: kind})
		}
		tables[idx].Columns = append(tables[idx].Columns, ColumnSchema{
			Name:     col,
			Type:     ctype,
			Nullable: nullable,
			Primary:  pk,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_ = rows.Close()

	// Indexes are optional; some MySQL-compatible engines expose partial info_schema.
	idxRows, err := db.QueryContext(ctx, `
		SELECT TABLE_NAME, INDEX_NAME, NON_UNIQUE = 0, COLUMN_NAME
		FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE()
		ORDER BY TABLE_NAME, INDEX_NAME, SEQ_IN_INDEX
	`)
	if err == nil {
		defer idxRows.Close()
		indexMaps := make(map[string]map[string]*IndexSchema)
		for idxRows.Next() {
			var tbl, indexName, column string
			var unique bool
			if scanErr := idxRows.Scan(&tbl, &indexName, &unique, &column); scanErr != nil {
				continue
			}
			tableIdx, ok := byName[tbl]
			if !ok {
				continue
			}
			if indexMaps[tbl] == nil {
				indexMaps[tbl] = map[string]*IndexSchema{}
			}
			idx, exists := indexMaps[tbl][indexName]
			if !exists {
				idx = &IndexSchema{Name: indexName, Unique: unique, Primary: indexName == "PRIMARY"}
				indexMaps[tbl][indexName] = idx
				tables[tableIdx].Indexes = append(tables[tableIdx].Indexes, *idx)
			}
			idx.Columns = append(idx.Columns, column)
		}
		// Refresh slice copies after columns were appended.
		for tbl, m := range indexMaps {
			tableIdx := byName[tbl]
			tables[tableIdx].Indexes = tables[tableIdx].Indexes[:0]
			for _, idx := range m {
				tables[tableIdx].Indexes = append(tables[tableIdx].Indexes, *idx)
			}
		}
	}
	return tables, nil
}

func introspectClickHouse(ctx context.Context, db *sql.DB) ([]TableSchema, error) {
	if db == nil {
		return nil, fmt.Errorf("clickhouse pool is nil")
	}
	rows, err := db.QueryContext(ctx, `
		SELECT database, name, engine
		FROM system.tables
		WHERE database = currentDatabase()
		ORDER BY name
	`)
	if err != nil {
		return nil, fmt.Errorf("query clickhouse system.tables: %w", err)
	}
	defer rows.Close()
	byName := make(map[string]int)
	var tables []TableSchema
	for rows.Next() {
		var dbName, name, engine string
		if err := rows.Scan(&dbName, &name, &engine); err != nil {
			return nil, err
		}
		kind := "table"
		if strings.Contains(strings.ToLower(engine), "view") {
			kind = "view"
		}
		full := dbName + "." + name
		byName[full] = len(tables)
		tables = append(tables, TableSchema{Name: full, Namespace: dbName, Type: kind})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_ = rows.Close()

	colRows, err := db.QueryContext(ctx, `
		SELECT database, table, name, type, is_in_primary_key
		FROM system.columns
		WHERE database = currentDatabase()
		ORDER BY table, position
	`)
	if err != nil {
		return nil, fmt.Errorf("query clickhouse system.columns: %w", err)
	}
	defer colRows.Close()
	for colRows.Next() {
		var dbName, table, name, ctype string
		var primary uint8
		if err := colRows.Scan(&dbName, &table, &name, &ctype, &primary); err != nil {
			return nil, err
		}
		idx, ok := byName[dbName+"."+table]
		if !ok {
			continue
		}
		tables[idx].Columns = append(tables[idx].Columns, ColumnSchema{
			Name: name, Type: ctype, Nullable: strings.HasPrefix(strings.ToLower(ctype), "nullable("), Primary: primary != 0,
		})
	}
	return tables, colRows.Err()
}

func introspectMSSQL(ctx context.Context, db *sql.DB) ([]TableSchema, error) {
	if db == nil {
		return nil, fmt.Errorf("mssql pool is nil")
	}
	rows, err := db.QueryContext(ctx, `
		SELECT c.TABLE_SCHEMA, c.TABLE_NAME, t.TABLE_TYPE, c.COLUMN_NAME, c.DATA_TYPE, c.IS_NULLABLE,
		  CASE WHEN EXISTS (
		    SELECT 1 FROM INFORMATION_SCHEMA.TABLE_CONSTRAINTS tc
		    JOIN INFORMATION_SCHEMA.KEY_COLUMN_USAGE k
		      ON tc.CONSTRAINT_NAME = k.CONSTRAINT_NAME AND tc.TABLE_SCHEMA = k.TABLE_SCHEMA AND tc.TABLE_NAME = k.TABLE_NAME
		    WHERE tc.CONSTRAINT_TYPE = 'PRIMARY KEY' AND tc.TABLE_SCHEMA = c.TABLE_SCHEMA
		      AND tc.TABLE_NAME = c.TABLE_NAME AND k.COLUMN_NAME = c.COLUMN_NAME
		  ) THEN 1 ELSE 0 END
		FROM INFORMATION_SCHEMA.COLUMNS c
		JOIN INFORMATION_SCHEMA.TABLES t
		  ON t.TABLE_SCHEMA = c.TABLE_SCHEMA AND t.TABLE_NAME = c.TABLE_NAME
		ORDER BY c.TABLE_SCHEMA, c.TABLE_NAME, c.ORDINAL_POSITION
	`)
	if err != nil {
		return nil, fmt.Errorf("query mssql information_schema: %w", err)
	}
	defer rows.Close()
	byName := make(map[string]int)
	var tables []TableSchema
	for rows.Next() {
		var schema, tbl, kind, col, ctype, nullable string
		var primary int
		if err := rows.Scan(&schema, &tbl, &kind, &col, &ctype, &nullable, &primary); err != nil {
			return nil, err
		}
		key := schema + "." + tbl
		idx, ok := byName[key]
		if !ok {
			idx = len(tables)
			byName[key] = idx
			tableKind := "table"
			if strings.Contains(strings.ToUpper(kind), "VIEW") {
				tableKind = "view"
			}
			tables = append(tables, TableSchema{Name: key, Namespace: schema, Type: tableKind})
		}
		tables[idx].Columns = append(tables[idx].Columns, ColumnSchema{
			Name: col, Type: ctype, Nullable: strings.EqualFold(nullable, "YES"), Primary: primary != 0,
		})
	}
	return tables, rows.Err()
}

func introspectJDBC(ctx context.Context, src sources.Source) ([]TableSchema, error) {
	raw, err := src.(interface {
		JDBCTables(context.Context) ([]srcjdbc.JDBCTable, error)
	}).JDBCTables(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]TableSchema, 0, len(raw))
	for _, t := range raw {
		item := TableSchema{Name: t.Name, Type: t.Type}
		if dot := strings.Index(t.Name, "."); dot > 0 {
			item.Namespace = t.Name[:dot]
		}
		for _, c := range t.Columns {
			item.Columns = append(item.Columns, ColumnSchema{
				Name: c.Name, Type: c.Type, Nullable: c.Nullable, Primary: c.Primary,
			})
		}
		out = append(out, item)
	}
	return out, nil
}

// Mongo/Redis accessors use small adapter functions defined in schema_nosql.go
// to keep driver-specific imports centralized.
func introspectMongo(ctx context.Context, src sources.Source) ([]ObjectSchema, error) {
	return mongoObjects(ctx, src)
}

func introspectRedis(ctx context.Context, src sources.Source) ([]ObjectSchema, error) {
	return redisObjects(ctx, src)
}
