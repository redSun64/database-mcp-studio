package router

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/googleapis/mcp-toolbox/internal/sources"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TableSchema describes a database table and its columns for the SQL Studio tree.
type TableSchema struct {
	Name    string         `json:"name"`
	Type    string         `json:"type"`
	Columns []ColumnSchema `json:"columns"`
}

// ColumnSchema describes a single column in a table.
type ColumnSchema struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Nullable bool   `json:"nullable"`
	Primary  bool   `json:"primary"`
}

func introspectSourceSchema(ctx context.Context, src sources.Source) ([]TableSchema, bool, error) {
	if p, ok := src.(interface{ PostgresPool() *pgxpool.Pool }); ok {
		if pool := p.PostgresPool(); pool != nil {
			tables, err := introspectPostgres(ctx, pool)
			return tables, true, err
		}
	}
	if s, ok := src.(interface{ SQLiteDB() *sql.DB }); ok {
		if db := s.SQLiteDB(); db != nil {
			tables, err := introspectSQLite(ctx, db)
			return tables, true, err
		}
	}
	if m, ok := src.(interface{ MySQLPool() *sql.DB }); ok {
		if db := m.MySQLPool(); db != nil {
			tables, err := introspectMySQL(ctx, db)
			return tables, true, err
		}
	}
	return nil, false, nil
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
	}
	return tables, nil
}

func introspectPostgres(ctx context.Context, pool *pgxpool.Pool) ([]TableSchema, error) {
	rows, err := pool.Query(ctx, `
		SELECT n.nspname || '.' || c.relname, a.attname, format_type(a.atttypid, a.atttypmod),
		       NOT a.attnotnull, CASE c.relkind WHEN 'v' THEN 'view' WHEN 'm' THEN 'materialized_view' ELSE 'table' END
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
		var tbl, col, dtype, kind string
		var nullable bool
		if err := rows.Scan(&tbl, &col, &dtype, &nullable, &kind); err != nil {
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
			Type:     dtype,
			Nullable: nullable,
		})
	}
	return tables, rows.Err()
}

func introspectMySQL(ctx context.Context, db *sql.DB) ([]TableSchema, error) {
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
	return tables, rows.Err()
}
