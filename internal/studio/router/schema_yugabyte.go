package router

import (
	"context"
	"fmt"

	yugapool "github.com/yugabyte/pgx/v5/pgxpool"
)

func introspectYugabyte(ctx context.Context, pool *yugapool.Pool) ([]TableSchema, error) {
	if pool == nil {
		return nil, fmt.Errorf("yugabytedb pool is nil")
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
		return nil, fmt.Errorf("query yugabytedb schema: %w", err)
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
			Name: col, Type: dtype, Nullable: nullable, Primary: primary,
		})
	}
	return tables, rows.Err()
}
