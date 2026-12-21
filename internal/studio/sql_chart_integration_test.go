package studio_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/googleapis/mcp-toolbox/internal/resources/text"
	_ "github.com/googleapis/mcp-toolbox/internal/sources/sqlite"
	_ "github.com/googleapis/mcp-toolbox/internal/tools/sqlite/sqliteexecutesql"
	_ "modernc.org/sqlite"
)

func seedChartStatsDB(t *testing.T, filename, label string, amount int) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), filename)
	db, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatalf("open sqlite %s: %v", filename, err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE stats (label TEXT, amount INTEGER);`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO stats (label, amount) VALUES (?, ?);`, label, amount); err != nil {
		t.Fatalf("insert row: %v", err)
	}
	return p
}

func publishWorkspace(t *testing.T, client *http.Client, baseURL, admin, slug string) map[string]any {
	t.Helper()
	code, res := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/workspaces/"+slug+"/publish", admin, map[string]any{"message": "test"})
	if code != http.StatusOK {
		t.Fatalf("publish %s: code=%d res=%v", slug, code, res)
	}
	return res
}

func setupChartWorkspace(t *testing.T, client *http.Client, baseURL, admin, slug string, source map[string]any, endpoints []map[string]any) {
	t.Helper()
	if code, res := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/workspaces", admin, map[string]any{"slug": slug, "name": slug}); code != http.StatusCreated {
		t.Fatalf("create workspace: %d %v", code, res)
	}
	if code, res := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/workspaces/"+slug+"/sources", admin, source); code != http.StatusOK {
		t.Fatalf("create source: %d %v", code, res)
	}
	for _, ep := range endpoints {
		if code, res := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/workspaces/"+slug+"/endpoints", admin, ep); code != http.StatusOK {
			t.Fatalf("create endpoint %v: %d %v", ep["slug"], code, res)
		}
	}
}

func TestRenderSQLChartEndpointIsolationAndSlimContract(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "studio.db")
	srv, ts := newTestStudio(t, dbPath)
	ctx := context.Background()
	defer srv.Shutdown(ctx)
	client := ts.Client()
	baseURL := ts.URL
	admin := "admin-secret"

	statsDB := seedChartStatsDB(t, "stats.db", "2026-12-01", 12)
	setupChartWorkspace(t, client, baseURL, admin, "acme", map[string]any{
		"name": "main_db", "type": "sqlite", "config": map[string]any{"database": filepath.ToSlash(statsDB)},
	}, []map[string]any{
		{
			"slug": "chart_ep", "name": "Chart", "authMode": "none",
			"toolNames": []string{},
			"prebuiltTools": []map[string]any{
				{"sourceName": "main_db", "toolName": "render_sql_chart", "name": "render_sql_chart"},
			},
		},
		{
			"slug": "plain_ep", "name": "Plain", "authMode": "none",
			"toolNames": []string{}, "prebuiltTools": []map[string]any{},
		},
	})
	publishWorkspace(t, client, baseURL, admin, "acme")

	// Chart endpoint exposes the tool and can read the auto-mounted UI resource.
	code, listed := doMCP(t, client, baseURL+"/mcp/acme/chart_ep", "", "tools/list", map[string]any{})
	if code != http.StatusOK || !strings.Contains(mustJSON(listed), "render_sql_chart") {
		t.Fatalf("chart endpoint tools/list missing render_sql_chart: %d %v", code, listed)
	}
	code, uiOK := doMCP(t, client, baseURL+"/mcp/acme/chart_ep", "", "resources/read", map[string]any{"uri": "ui://studio/sql-chart"})
	if code != http.StatusOK || uiOK["error"] != nil || !strings.Contains(mustJSON(uiOK), "SQL 图表 - MCP App") {
		t.Fatalf("chart endpoint resources/read failed: %d %v", code, uiOK)
	}

	args := map[string]any{
		"sql":        "SELECT label AS day, amount AS cnt FROM stats ORDER BY day",
		"chart_type": "line",
		"title":      "趋势",
		"x_field":    "day",
		"y_fields":   []any{"cnt"},
		"unit":       "单",
	}
	code, call := doMCP(t, client, baseURL+"/mcp/acme/chart_ep", "", "tools/call", map[string]any{"name": "render_sql_chart", "arguments": args})
	if code != http.StatusOK || call["error"] != nil {
		t.Fatalf("render_sql_chart call failed: %d %v", code, call)
	}
	result := call["result"].(map[string]any)
	if result["isError"] == true {
		t.Fatalf("render_sql_chart returned error: %v", result)
	}
	sc, ok := result["structuredContent"].(map[string]any)
	if !ok {
		t.Fatalf("missing structuredContent: %v", result)
	}
	if _, ok := sc["rowCount"]; ok {
		t.Fatal("structuredContent must not contain rowCount")
	}
	if _, ok := sc["chartSpec"]; ok {
		t.Fatal("structuredContent must not contain chartSpec")
	}
	for _, col := range sc["columns"].([]any) {
		if _, ok := col.(map[string]any)["role"]; ok {
			t.Fatalf("columns must not contain role: %v", col)
		}
	}
	query := sc["query"].(map[string]any)
	if query["dialect"] != "sqlite" || query["sql"] == "" {
		t.Fatalf("unexpected query: %v", query)
	}
	for _, forbidden := range []string{"statement", "arguments", "params", "toolName"} {
		if _, ok := query[forbidden]; ok {
			t.Fatalf("query must not contain %q: %v", forbidden, query)
		}
	}
	widget := sc["widget"].(map[string]any)
	if widget["type"] != "line" || widget["title"] != "趋势" || widget["xField"] != "day" || widget["unit"] != "单" {
		t.Fatalf("unexpected widget: %v", widget)
	}
	content := result["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("expected row + summary content, got %d: %v", len(content), content)
	}
	lastText := content[len(content)-1].(map[string]any)["text"].(string)
	var summary map[string]any
	if err := json.Unmarshal([]byte(lastText), &summary); err != nil {
		t.Fatalf("parse summary: %v (%s)", err, lastText)
	}
	if len(summary) != 2 || summary["sql"] == nil || summary["rowCount"] != float64(1) {
		t.Fatalf("content summary must be minimal {sql,rowCount}: %v", summary)
	}

	// Endpoint without render_sql_chart must not see the tool or read the resource.
	_, plainList := doMCP(t, client, baseURL+"/mcp/acme/plain_ep", "", "tools/list", map[string]any{})
	if strings.Contains(mustJSON(plainList), "render_sql_chart") {
		t.Fatalf("plain endpoint unexpectedly lists render_sql_chart: %v", plainList)
	}
	_, plainCall := doMCP(t, client, baseURL+"/mcp/acme/plain_ep", "", "tools/call", map[string]any{"name": "render_sql_chart", "arguments": args})
	if plainCall["error"] == nil {
		t.Fatalf("plain endpoint unexpectedly allowed tool call: %v", plainCall)
	}
	code, plainRead := doMCP(t, client, baseURL+"/mcp/acme/plain_ep", "", "resources/read", map[string]any{"uri": "ui://studio/sql-chart"})
	if code == http.StatusOK && plainRead["error"] == nil {
		t.Fatalf("plain endpoint unexpectedly read built-in chart resource: %v", plainRead)
	}
}

func TestRenderSQLChartReadOnlyPolicy(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "studio.db")
	srv, ts := newTestStudio(t, dbPath)
	ctx := context.Background()
	defer srv.Shutdown(ctx)
	client := ts.Client()
	baseURL := ts.URL
	admin := "admin-secret"

	statsDB := seedChartStatsDB(t, "stats.db", "A", 5)
	setupChartWorkspace(t, client, baseURL, admin, "ro", map[string]any{
		"name": "ro_db", "type": "sqlite",
		"config": map[string]any{"database": filepath.ToSlash(statsDB)},
		"policy": map[string]any{"readOnly": true},
	}, []map[string]any{
		{
			"slug": "chart_ep", "name": "Chart", "authMode": "none",
			"toolNames": []string{},
			"prebuiltTools": []map[string]any{
				{"sourceName": "ro_db", "toolName": "render_sql_chart", "name": "render_sql_chart"},
			},
		},
	})
	publishWorkspace(t, client, baseURL, admin, "ro")

	baseArgs := func(sqlText string) map[string]any {
		return map[string]any{
			"sql":        sqlText,
			"chart_type": "bar",
			"title":      "统计",
			"x_field":    "label",
			"y_fields":   []any{"amount"},
		}
	}
	code, okCall := doMCP(t, client, baseURL+"/mcp/ro/chart_ep", "", "tools/call", map[string]any{
		"name": "render_sql_chart", "arguments": baseArgs("SELECT label, amount FROM stats"),
	})
	if code != http.StatusOK || okCall["error"] != nil {
		t.Fatalf("read-only SELECT failed: %d %v", code, okCall)
	}
	if res, _ := okCall["result"].(map[string]any); res["isError"] == true {
		t.Fatalf("read-only SELECT returned tool error: %v", okCall)
	}

	for _, badSQL := range []string{
		"DELETE FROM stats",
		"UPDATE stats SET amount = 99",
		"INSERT INTO stats(label, amount) VALUES ('B', 1)",
		"DROP TABLE stats",
		"SELECT 1; DELETE FROM stats",
	} {
		code, badCall := doMCP(t, client, baseURL+"/mcp/ro/chart_ep", "", "tools/call", map[string]any{
			"name": "render_sql_chart", "arguments": baseArgs(badSQL),
		})
		res, _ := badCall["result"].(map[string]any)
		if code != http.StatusOK || badCall["error"] == nil && res["isError"] != true {
			t.Fatalf("write SQL was not rejected (%s): code=%d res=%v", badSQL, code, badCall)
		}
	}
	dbConn, err := sql.Open("sqlite", statsDB)
	if err != nil {
		t.Fatal(err)
	}
	defer dbConn.Close()
	var label string
	var amount int
	if err := dbConn.QueryRow("SELECT label, amount FROM stats").Scan(&label, &amount); err != nil {
		t.Fatalf("read stats after guarded calls: %v", err)
	}
	if label != "A" || amount != 5 {
		t.Fatalf("guarded chart tool changed data: label=%s amount=%d", label, amount)
	}

	// Prebuilt execute_sql is also read-only guarded and allowed on read-only sources,
	// rejecting write/DDL/multi-statement SQL at runtime.
	code, res := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/workspaces/ro/endpoints", admin, map[string]any{
		"slug": "exec_ep", "name": "Exec", "authMode": "none",
		"toolNames": []string{},
		"prebuiltTools": []map[string]any{
			{"sourceName": "ro_db", "toolName": "execute_sql", "name": "execute_sql"},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("saving read-only prebuilt execute_sql failed: %d %v", code, res)
	}
	publishWorkspace(t, client, baseURL, admin, "ro")
	code, execOK := doMCP(t, client, baseURL+"/mcp/ro/exec_ep", "", "tools/call", map[string]any{
		"name": "execute_sql", "arguments": map[string]any{"sql": "SELECT label, amount FROM stats"},
	})
	if code != http.StatusOK || execOK["error"] != nil {
		t.Fatalf("read-only execute_sql SELECT failed: %d %v", code, execOK)
	}
	for _, badSQL := range []string{"DELETE FROM stats", "UPDATE stats SET amount = 1", "INSERT INTO stats VALUES ('X', 9)", "DROP TABLE stats", "SELECT 1; DELETE FROM stats"} {
		code, execBad := doMCP(t, client, baseURL+"/mcp/ro/exec_ep", "", "tools/call", map[string]any{
			"name": "execute_sql", "arguments": map[string]any{"sql": badSQL},
		})
		resMap, _ := execBad["result"].(map[string]any)
		if code != http.StatusOK || (execBad["error"] == nil && resMap["isError"] != true) {
			t.Fatalf("read-only execute_sql did not reject %q: code=%d res=%v", badSQL, code, execBad)
		}
	}
}

func TestRenderSQLChartMultiSourceAliases(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "studio.db")
	srv, ts := newTestStudio(t, dbPath)
	ctx := context.Background()
	defer srv.Shutdown(ctx)
	client := ts.Client()
	baseURL := ts.URL
	admin := "admin-secret"

	salesDB := seedChartStatsDB(t, "sales.db", "sales", 1)
	hrDB := seedChartStatsDB(t, "hr.db", "hr", 2)
	if code, res := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/workspaces", admin, map[string]any{"slug": "multi", "name": "Multi"}); code != http.StatusCreated {
		t.Fatalf("create workspace: %d %v", code, res)
	}
	for _, src := range []map[string]any{
		{"name": "sales_db", "type": "sqlite", "config": map[string]any{"database": filepath.ToSlash(salesDB)}},
		{"name": "hr_db", "type": "sqlite", "config": map[string]any{"database": filepath.ToSlash(hrDB)}},
	} {
		if code, res := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/workspaces/multi/sources", admin, src); code != http.StatusOK {
			t.Fatalf("create source %v: %d %v", src["name"], code, res)
		}
	}
	if code, res := doJSON(t, client, http.MethodPost, baseURL+"/api/v1/workspaces/multi/endpoints", admin, map[string]any{
		"slug": "combined", "name": "Combined", "authMode": "none", "toolNames": []string{},
		"prebuiltTools": []map[string]any{
			{"sourceName": "sales_db", "toolName": "render_sql_chart", "name": "chart_a"},
			{"sourceName": "hr_db", "toolName": "render_sql_chart", "name": "chart_b"},
		},
	}); code != http.StatusOK {
		t.Fatalf("create endpoint: %d %v", code, res)
	}
	publishWorkspace(t, client, baseURL, admin, "multi")

	_, listed := doMCP(t, client, baseURL+"/mcp/multi/combined", "", "tools/list", map[string]any{})
	if !strings.Contains(mustJSON(listed), "chart_a") || !strings.Contains(mustJSON(listed), "chart_b") {
		t.Fatalf("aliases missing from tools/list: %v", listed)
	}
	args := map[string]any{
		"sql":        "SELECT label, amount FROM stats",
		"chart_type": "bar",
		"title":      "统计",
		"x_field":    "label",
		"y_fields":   []any{"amount"},
	}
	for alias, wantLabel := range map[string]string{"chart_a": "sales", "chart_b": "hr"} {
		code, call := doMCP(t, client, baseURL+"/mcp/multi/combined", "", "tools/call", map[string]any{"name": alias, "arguments": args})
		if code != http.StatusOK || call["error"] != nil {
			t.Fatalf("%s call failed: %d %v", alias, code, call)
		}
		res := call["result"].(map[string]any)
		if res["isError"] == true {
			t.Fatalf("%s returned error: %v", alias, res)
		}
		sc := res["structuredContent"].(map[string]any)
		rows := sc["rows"].([]any)
		if len(rows) != 1 || rows[0].(map[string]any)["label"] != wantLabel {
			t.Fatalf("%s routed to wrong source: %v", alias, rows)
		}
	}
	code, shared := doMCP(t, client, baseURL+"/mcp/multi/combined", "", "resources/read", map[string]any{"uri": "ui://studio/sql-chart"})
	if code != http.StatusOK || shared["error"] != nil {
		t.Fatalf("shared built-in chart resource unavailable: %d %v", code, shared)
	}
}
