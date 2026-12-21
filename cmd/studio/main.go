package main

import (
	"context"
	"flag"

	"fmt"
	"github.com/googleapis/mcp-toolbox/cmd/internal/admin"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/googleapis/mcp-toolbox/internal/log"
	_ "github.com/googleapis/mcp-toolbox/internal/prompts/custom"
	_ "github.com/googleapis/mcp-toolbox/internal/resources/file"
	_ "github.com/googleapis/mcp-toolbox/internal/resources/text"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/clickhouse"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/doris"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/elasticsearch"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/http"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/jdbc"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/mariadb"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/mongodb"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/mssql"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/mysql"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/oceanbase"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/oracle"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/postgres"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/redis"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/sqlite"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/starrocks"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/tidb"
	"github.com/googleapis/mcp-toolbox/internal/studio"
	"github.com/googleapis/mcp-toolbox/internal/telemetry"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/clickhouse/clickhouseexecutesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/clickhouse/clickhouselistdatabases"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/clickhouse/clickhouselisttables"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/clickhouse/clickhousesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/elasticsearch/elasticsearchexecuteesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/elasticsearch/elasticsearchesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/http"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbaggregate"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbdeletemany"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbdeleteone"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbfind"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbfindone"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbinsertmany"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbinsertone"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbupdatemany"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mongodb/mongodbupdateone"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mssql/mssqlexecutesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mssql/mssqlgetdatabaseobjectsourcecode"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mssql/mssqllisttables"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mssql/mssqlsql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mysql/mysqlexecutesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mysql/mysqlgetqueryplan"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mysql/mysqllistactivequeries"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mysql/mysqllistalllocks"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mysql/mysqllisttablefragmentation"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mysql/mysqllisttables"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mysql/mysqllisttablesmissinguniqueindexes"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mysql/mysqllisttablestats"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mysql/mysqllistviews"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mysql/mysqlshowquerystats"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/mysql/mysqlsql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/oceanbase/oceanbaseexecutesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/oceanbase/oceanbasesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/oracle/oracleexecutesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/oracle/oraclesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgresdatabaseoverview"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgresexecutesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgresgetcolumncardinality"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslistactivequeries"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslistavailableextensions"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslistdatabasestats"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslistindexes"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslistinstalledextensions"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslistlocks"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslistpgsettings"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslistpublicationtables"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslistquerystats"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslistroles"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslistschemas"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslistsequences"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgresliststoredprocedure"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslisttables"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslisttablespaces"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslisttablestats"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslisttriggers"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslistviews"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslongrunningtransactions"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgresreplicationstats"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgressql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/product/sql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/redis"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/sqlite/sqliteexecutesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/sqlite/sqlitesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/tidb/tidbexecutesql"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/tidb/tidbsql"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "admin" {
		cmd := admin.NewCommand()
		cmd.SetArgs(os.Args[2:])
		if err := cmd.Execute(); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		return
	}
	addr := flag.String("address", "127.0.0.1", "Listen address")
	port := flag.Int("port", 8080, "Listen port")
	dbDriver := flag.String("db-driver", "sqlite", "Metadata DB driver (sqlite or postgres)")
	dbDSN := flag.String("db-dsn", "toolbox-studio.db", "Metadata DB DSN or file path")
	masterKey := flag.String("master-key", "", "Master encryption key (required unless -dev-mode is set)")
	devMode := flag.Bool("dev-mode", false, "Explicitly allow the insecure local development fallback master key")
	adminToken := flag.String("admin-token", "", "Optional admin bearer token")
	disableExtensionCheck := flag.Bool("disable-extension-check", false, "Disable client extension capability checks in older MCP protocol versions")
	flag.Parse()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigs
		cancel()
	}()

	logger, err := log.NewStdLogger(os.Stdout, os.Stderr, "info")
	if err != nil {
		fmt.Fprintf(os.Stderr, "logger init failed: %v\n", err)
		os.Exit(1)
	}
	inst, err := telemetry.CreateTelemetryInstrumentation("studio-local")
	if err != nil {
		fmt.Fprintf(os.Stderr, "telemetry init failed: %v\n", err)
		os.Exit(1)
	}

	srv, err := studio.NewServer(ctx, studio.ServerConfig{
		Version:    "studio-local",
		Address:    *addr,
		Port:       *port,
		DBDriver:   *dbDriver,
		DBDSN:      *dbDSN,
		MasterKey:  *masterKey,
		DevMode:               *devMode,
		AdminToken:            *adminToken,
		DisableExtensionCheck: *disableExtensionCheck,
	}, logger, inst)
	if err != nil {
		fmt.Fprintf(os.Stderr, "studio init failed: %v\n", err)
		os.Exit(1)
	}

	if err := srv.Listen(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "listen failed: %v\n", err)
		os.Exit(1)
	}
	logger.InfoContext(ctx, fmt.Sprintf("Database MCP Studio running at http://%s", srv.Addr()))

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve()
	}()

	select {
	case err := <-errCh:
		if err != nil {
			fmt.Fprintf(os.Stderr, "server error: %v\n", err)
		}
	case <-ctx.Done():
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutCancel()
		_ = srv.Shutdown(shutCtx)
	}
}
