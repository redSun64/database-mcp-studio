package jdbc_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	srcjdbc "github.com/googleapis/mcp-toolbox/internal/sources/jdbc"
	bridge "github.com/googleapis/mcp-toolbox/internal/studio/jdbc"
	"go.opentelemetry.io/otel/trace/noop"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve caller path")
	}
	dir := filepath.Dir(file)
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	t.Fatal("go.mod not found")
	return ""
}

func jdbcArtifacts(t *testing.T) (root, h2Jar, bridgeJar, driverDir string) {
	t.Helper()
	root = repoRoot(t)
	h2Jar = filepath.Join(root, "jdbc-drivers", "h2-2.3.232.jar")
	if _, err := os.Stat(h2Jar); err != nil {
		t.Skipf("H2 driver jar not present at %s; see jdbc-bridge/README.md", h2Jar)
	}
	bridgeJar = filepath.Join(root, "jdbc-bridge", "build", "jdbc-bridge.jar")
	if _, err := os.Stat(bridgeJar); err != nil {
		t.Skipf("JDBC bridge jar not built at %s; run jdbc-bridge/build.ps1 or build.sh", bridgeJar)
	}
	java := os.Getenv("TOOLBOX_JDBC_JAVA")
	if java == "" {
		if found, err := exec.LookPath("java"); err == nil {
			java = found
		} else {
			t.Skip("java runtime not found")
		}
	}
	t.Setenv("TOOLBOX_JDBC_JAVA", java)
	t.Setenv("TOOLBOX_JDBC_BRIDGE_JAR", bridgeJar)
	t.Setenv("TOOLBOX_JDBC_BRIDGE_CLASSPATH", "")
	t.Setenv("TOOLBOX_JDBC_DRIVER_DIR", filepath.Join(root, "jdbc-drivers"))
	t.Setenv("TOOLBOX_JDBC_ALLOWED_DRIVERS", "org.h2.Driver")
	t.Setenv("TOOLBOX_JDBC_ALLOWED_URL_PREFIXES", "jdbc:h2:mem:,jdbc:h2:file:")
	t.Setenv("TOOLBOX_JDBC_ALLOWED_URL_OPTIONS", "DB_CLOSE_ON_EXIT")
	t.Setenv("TOOLBOX_JDBC_PRESETS", "")
	return root, h2Jar, bridgeJar, filepath.Join(root, "jdbc-drivers")
}

func TestJDBCH2RealChain(t *testing.T) {
	_, h2Jar, _, _ := jdbcArtifacts(t)
	_ = h2Jar
	cfg := srcjdbc.Config{
		Name:                "h2_demo",
		Type:                "jdbc",
		URL:                 "jdbc:h2:mem:studio_h2_" + strings.ReplaceAll(t.Name(), "/", "_") + ";DB_CLOSE_ON_EXIT=FALSE",
		DriverClass:         "org.h2.Driver",
		User:                "sa",
		Password:            "s3cret-pass",
		MaxRows:             1000,
		LoginTimeoutSeconds: 5,
		QueryTimeout:        "10s",
	}
	src, err := cfg.Initialize(context.Background(), noop.NewTracerProvider().Tracer("test"))
	if err != nil {
		t.Fatalf("initialize JDBC source: %v", err)
	}
	defer func() {
		if closer, ok := src.(interface{ Close() error }); ok {
			_ = closer.Close()
		}
	}()
	if src.SourceType() != "jdbc" {
		t.Fatalf("source type = %q", src.SourceType())
	}
	runner, ok := src.(interface {
		RunSQL(context.Context, string, []any) (any, error)
	})
	if !ok {
		t.Fatal("jdbc source does not implement RunSQL")
	}
	if _, err := runner.RunSQL(context.Background(), `CREATE TABLE orders (id INT PRIMARY KEY, name VARCHAR(64), note VARCHAR(64))`, nil); err != nil {
		t.Fatalf("create table: %v", err)
	}
	if _, err := runner.RunSQL(context.Background(), `INSERT INTO orders (id, name, note) VALUES (?, ?, ?)`, []any{1, "alpha", "秘密"}); err != nil {
		t.Fatalf("insert row: %v", err)
	}
	raw, err := runner.RunSQL(context.Background(), `SELECT id, name, note FROM orders WHERE id = ?`, []any{1})
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	text := JSON(raw)
	if !strings.Contains(text, "alpha") || !strings.Contains(text, "1") {
		t.Fatalf("unexpected query result: %s", text)
	}
	tables, err := src.(interface {
		JDBCTables(context.Context) ([]srcjdbc.JDBCTable, error)
	}).JDBCTables(context.Background())
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	found := false
	for _, table := range tables {
		if strings.EqualFold(table.Name, "ORDERS") || strings.EqualFold(table.Name, "PUBLIC.ORDERS") {
			found = true
			if len(table.Columns) < 3 {
				t.Fatalf("expected 3 columns, got %+v", table.Columns)
			}
			for _, col := range table.Columns {
				if strings.EqualFold(col.Name, "ID") && !col.Primary {
					t.Fatalf("expected ID primary key, columns=%+v", table.Columns)
				}
			}
		}
	}
	if !found {
		t.Fatalf("ORDERS table not found in schema: %+v", tables)
	}
}

func TestJDBCProcessRecoveryAndCancellation(t *testing.T) {
	_, _, _, _ = jdbcArtifacts(t)
	opts := bridge.Options{
		DriverClass:         "org.h2.Driver",
		URL:                 "jdbc:h2:mem:studio_recovery;DB_CLOSE_ON_EXIT=FALSE",
		User:                "sa",
		Password:            "recovery-secret",
		MaxRows:             100,
		LoginTimeoutSeconds: 5,
		QueryTimeout:        5 * time.Second,
	}
	client := bridge.New(opts)
	defer client.Close()
	ctx := context.Background()
	if err := client.Open(ctx); err != nil {
		t.Fatalf("open: %v", err)
	}
	firstPID := client.ProcessID()
	if firstPID == 0 {
		t.Fatal("expected bridge PID")
	}
	if _, err := client.Query(ctx, "SELECT 1", nil); err != nil {
		t.Fatalf("first query: %v", err)
	}
	proc, err := os.FindProcess(firstPID)
	if err != nil {
		t.Fatalf("find process: %v", err)
	}
	if err := proc.Kill(); err != nil {
		t.Fatalf("kill bridge: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for client.ProcessID() == firstPID && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := client.Query(ctx, "SELECT 1", nil); err != nil {
		t.Fatalf("query after crash should restart bridge: %v", err)
	}
	secondPID := client.ProcessID()
	if secondPID == 0 || secondPID == firstPID {
		t.Fatalf("expected a new bridge process after crash, first=%d second=%d", firstPID, secondPID)
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := client.Query(cancelCtx, "SELECT 1", nil); err == nil {
		t.Fatal("expected canceled context to fail")
	}
	if _, err := client.Query(ctx, "SELECT 1", nil); err != nil {
		t.Fatalf("query after cancellation should recover: %v", err)
	}
}

func TestJDBCSecurityRejectsBeforeProcessStart(t *testing.T) {
	jdbcArtifacts(t)
	ctx := context.Background()

	// Unconfigured target allowlist must deny without spawning a JVM.
	t.Setenv("TOOLBOX_JDBC_ALLOWED_URL_PREFIXES", "")
	unconfigured := bridge.New(bridge.Options{DriverClass: "org.h2.Driver", URL: "jdbc:h2:mem:denied", User: "sa", Password: "secret-should-not-leak"})
	if err := unconfigured.Open(ctx); err == nil || !strings.Contains(err.Error(), "白名单") {
		t.Fatalf("expected unconfigured target whitelist rejection, got %v", err)
	}
	if unconfigured.ProcessID() != 0 {
		t.Fatalf("process started despite missing target whitelist: pid=%d", unconfigured.ProcessID())
	}
	_ = unconfigured.Close()
	t.Setenv("TOOLBOX_JDBC_ALLOWED_URL_PREFIXES", "jdbc:h2:file:")
	t.Setenv("TOOLBOX_JDBC_ALLOWED_DRIVERS", "com.example.DeniedDriver")

	// Denied driver class.
	deniedDriver := bridge.New(bridge.Options{DriverClass: "org.h2.Driver", URL: "jdbc:h2:file:/tmp/x", User: "sa", Password: "secret-should-not-leak"})
	if err := deniedDriver.Open(ctx); err == nil || !strings.Contains(err.Error(), "驱动") {
		t.Fatalf("expected driver whitelist rejection, got %v", err)
	}
	if deniedDriver.ProcessID() != 0 {
		t.Fatalf("process started despite denied driver: pid=%d", deniedDriver.ProcessID())
	}
	_ = deniedDriver.Close()

	// Denied target prefix.
	t.Setenv("TOOLBOX_JDBC_ALLOWED_DRIVERS", "org.h2.Driver")
	deniedTarget := bridge.New(bridge.Options{DriverClass: "org.h2.Driver", URL: "jdbc:h2:mem:denied", User: "sa", Password: "secret-should-not-leak"})
	if err := deniedTarget.Open(ctx); err == nil || !strings.Contains(err.Error(), "白名单") {
		t.Fatalf("expected target prefix rejection, got %v", err)
	}
	if deniedTarget.ProcessID() != 0 {
		t.Fatalf("process started despite denied target: pid=%d", deniedTarget.ProcessID())
	}
	_ = deniedTarget.Close()

	// Unauthorized URL option must reject before JVM launch and not echo password.
	t.Setenv("TOOLBOX_JDBC_ALLOWED_URL_PREFIXES", "jdbc:h2:mem:")
	deniedOption := bridge.New(bridge.Options{DriverClass: "org.h2.Driver", URL: "jdbc:h2:mem:x;INIT=CREATE ALIAS X AS 'x'", User: "sa", Password: "s3cret-pass"})
	err := deniedOption.Open(ctx)
	if err == nil || !strings.Contains(err.Error(), "选项") {
		t.Fatalf("expected URL option rejection, got %v", err)
	}
	if strings.Contains(err.Error(), "s3cret-pass") {
		t.Fatalf("password leaked in error: %v", err)
	}
	if deniedOption.ProcessID() != 0 {
		t.Fatalf("process started despite denied option: pid=%d", deniedOption.ProcessID())
	}
	_ = deniedOption.Close()

	// Sensitive errors (including URL credentials) are redacted on both sides.
	t.Setenv("TOOLBOX_JDBC_ALLOWED_URL_PREFIXES", "jdbc:h2:tcp:")
	t.Setenv("TOOLBOX_JDBC_ALLOWED_URL_OPTIONS", "")
	leaky := bridge.New(bridge.Options{
		DriverClass: "org.h2.Driver",
		URL:         "jdbc:h2:tcp://user:super-secret-password@127.0.0.1:1/mem:leak",
		User:        "sa",
		Password:    "super-secret-password",
	})
	if err := leaky.Open(ctx); err == nil {
		t.Fatal("expected connection error for unreachable target")
	} else if strings.Contains(err.Error(), "super-secret-password") {
		t.Fatalf("sensitive credential leaked in error: %v", err)
	}
	_ = leaky.Close()

	// Preset-backed products are uninstalled by default and become available
	// only when an administrator preset + driver jar are delivered.
	t.Setenv("TOOLBOX_JDBC_PRESETS", "")
	if installed, _, reason := bridge.PresetStatus("db2"); installed || reason == "" {
		t.Fatalf("db2 should be uninstalled without preset: installed=%v reason=%q", installed, reason)
	}
	t.Setenv("TOOLBOX_JDBC_PRESETS", `{"db2":{"driverClass":"org.h2.Driver","driverJar":"h2-2.3.232.jar"}}`)
	if installed, available, reason := bridge.PresetStatus("db2"); !installed || !available || reason != "" {
		t.Fatalf("db2 preset should be installed and available: installed=%v available=%v reason=%q", installed, available, reason)
	}
}

func JSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
