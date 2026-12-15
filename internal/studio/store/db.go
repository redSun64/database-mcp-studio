package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/googleapis/mcp-toolbox/migrations"
	"github.com/pressly/goose/v3"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// DBConfig configures the Studio metadata database.
type DBConfig struct {
	Driver string // "sqlite" (default) or "postgres"
	DSN    string // File path/DSN for sqlite or connection string for postgres
}

// Open opens the Studio metadata database and runs Goose migrations.
func Open(ctx context.Context, cfg DBConfig) (*gorm.DB, error) {
	driver := strings.ToLower(strings.TrimSpace(cfg.Driver))
	if driver == "" {
		driver = "sqlite"
	}
	dsn := strings.TrimSpace(cfg.DSN)
	if dsn == "" && driver == "sqlite" {
		dsn = "toolbox-studio.db"
	}

	gormCfg := &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	}

	var db *gorm.DB
	var err error
	var gooseDialect string

	switch driver {
	case "sqlite", "sqlite3":
		db, err = gorm.Open(newSQLiteDialector(dsn), gormCfg)
		gooseDialect = "sqlite3"
	case "postgres", "postgresql":
		db, err = gorm.Open(postgres.Open(dsn), gormCfg)
		gooseDialect = "postgres"
	default:
		return nil, fmt.Errorf("unsupported studio database driver %q", cfg.Driver)
	}
	if err != nil {
		return nil, fmt.Errorf("open studio database: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("unwrap sql.DB: %w", err)
	}

	if gooseDialect == "sqlite3" {
		// Serialize writes in SQLite so concurrent control-plane edits never hit SQLITE_BUSY.
		sqlDB.SetMaxOpenConns(1)
		if err := configureSQLite(ctx, sqlDB); err != nil {
			_ = sqlDB.Close()
			return nil, err
		}
	}

	if err := runMigrations(ctx, sqlDB, gooseDialect); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}

	return db, nil
}

func configureSQLite(ctx context.Context, sqlDB *sql.DB) error {
	pragmas := []string{
		"PRAGMA foreign_keys = ON;",
		"PRAGMA journal_mode = WAL;",
		"PRAGMA busy_timeout = 5000;",
	}
	for _, stmt := range pragmas {
		if _, err := sqlDB.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("configure sqlite (%s): %w", stmt, err)
		}
	}
	return nil
}

func runMigrations(ctx context.Context, sqlDB *sql.DB, dialect string) error {
	provider, err := goose.NewProvider(goose.Dialect(dialect), sqlDB, migrations.FS)
	if err != nil {
		return fmt.Errorf("create goose provider: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("run studio migrations: %w", err)
	}
	return nil
}
