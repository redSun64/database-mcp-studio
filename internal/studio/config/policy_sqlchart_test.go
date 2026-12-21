package config

import (
	"testing"

	"github.com/googleapis/mcp-toolbox/internal/studio/catalog"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
)

func TestRenderSQLChartReadOnlyPolicyConfig(t *testing.T) {
	src := store.Source{Name: "db", Type: "sqlite", ProductID: "sqlite", PolicyJSON: `{"readOnly":true}`}
	perms := catalog.AdminPermissions("publish")

	if _, satisfied, err := prepareToolForPolicy(src, "sqlite-execute-sql", RenderSQLChartToolName, map[string]any{"readOnly": true}, perms, true); err != nil || !satisfied {
		t.Fatalf("render_sql_chart with readOnly:true should be publishable: satisfied=%v err=%v", satisfied, err)
	}
	if _, _, err := prepareToolForPolicy(src, "sqlite-execute-sql", RenderSQLChartToolName, map[string]any{"readOnly": false}, perms, true); err == nil {
		t.Fatal("render_sql_chart without readOnly:true must be rejected under read-only policy")
	}
	if _, _, err := prepareToolForPolicy(src, "sqlite-execute-sql", "execute_sql", map[string]any{"readOnly": true}, perms, true); err == nil {
		t.Fatal("execute_sql must remain rejected under read-only policy")
	}
}
