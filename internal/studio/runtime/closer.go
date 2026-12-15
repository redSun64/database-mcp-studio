package runtime

import (
	"database/sql"
	"errors"
	"io"

	"github.com/googleapis/mcp-toolbox/internal/sources"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CloseSource releases underlying connection pools or clients held by an upstream Source.
func CloseSource(src sources.Source) error {
	if src == nil {
		return nil
	}
	if c, ok := src.(io.Closer); ok {
		return c.Close()
	}
	if p, ok := src.(interface{ PostgresPool() *pgxpool.Pool }); ok {
		if pool := p.PostgresPool(); pool != nil {
			pool.Close()
		}
		return nil
	}

	// Upstream SQL sources expose their *sql.DB via typed accessors rather than io.Closer.
	sqlAccessors := []func(sources.Source) *sql.DB{
		func(s sources.Source) *sql.DB {
			if v, ok := s.(interface{ SQLiteDB() *sql.DB }); ok {
				return v.SQLiteDB()
			}
			return nil
		},
		func(s sources.Source) *sql.DB {
			if v, ok := s.(interface{ MySQLPool() *sql.DB }); ok {
				return v.MySQLPool()
			}
			return nil
		},
		func(s sources.Source) *sql.DB {
			if v, ok := s.(interface{ ClickHousePool() *sql.DB }); ok {
				return v.ClickHousePool()
			}
			return nil
		},
		func(s sources.Source) *sql.DB {
			if v, ok := s.(interface{ MSSQLDB() *sql.DB }); ok {
				return v.MSSQLDB()
			}
			return nil
		},
		func(s sources.Source) *sql.DB {
			if v, ok := s.(interface{ OracleDB() *sql.DB }); ok {
				return v.OracleDB()
			}
			return nil
		},
		func(s sources.Source) *sql.DB {
			if v, ok := s.(interface{ FirebirdDB() *sql.DB }); ok {
				return v.FirebirdDB()
			}
			return nil
		},
		func(s sources.Source) *sql.DB {
			if v, ok := s.(interface{ TrinoDB() *sql.DB }); ok {
				return v.TrinoDB()
			}
			return nil
		},
		func(s sources.Source) *sql.DB {
			if v, ok := s.(interface{ OceanBasePool() *sql.DB }); ok {
				return v.OceanBasePool()
			}
			return nil
		},
		func(s sources.Source) *sql.DB {
			if v, ok := s.(interface{ SingleStorePool() *sql.DB }); ok {
				return v.SingleStorePool()
			}
			return nil
		},
		func(s sources.Source) *sql.DB {
			if v, ok := s.(interface{ TiDBPool() *sql.DB }); ok {
				return v.TiDBPool()
			}
			return nil
		},
	}

	for _, getDB := range sqlAccessors {
		if db := getDB(src); db != nil {
			return db.Close()
		}
	}
	return nil
}

// CloseAllSources closes every source in the map and aggregates any errors.
func CloseAllSources(srcs map[string]sources.Source) error {
	var errs []error
	for _, src := range srcs {
		if err := CloseSource(src); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
