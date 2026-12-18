package runtime

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/googleapis/mcp-toolbox/internal/sources"
	"github.com/googleapis/mcp-toolbox/internal/studio/catalog"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
)

// applyRuntimeSourcePolicies applies source-level restrictions that require a
// live connection object (SQLite query_only). Other products receive read-only
// driver settings in config.BuildServerConfig before initialization.
func applyRuntimeSourcePolicies(ctx context.Context, snap store.TenantSnapshot, srcs map[string]sources.Source) error {
	for _, row := range snap.Sources {
		if !row.Enabled {
			continue
		}
		policy := catalog.ParsePolicy(row.PolicyJSON)
		if !policy.ReadOnly {
			continue
		}
		src, ok := srcs[row.Name]
		if !ok || src == nil {
			continue
		}
		if sqliteSrc, ok := src.(interface{ SQLiteDB() *sql.DB }); ok {
			if db := sqliteSrc.SQLiteDB(); db != nil {
				db.SetMaxOpenConns(1)
				if _, err := db.ExecContext(ctx, "PRAGMA query_only = ON"); err != nil {
					return fmt.Errorf("source %q: enable sqlite query_only: %w", row.Name, err)
				}
			}
		}
	}
	return nil
}
