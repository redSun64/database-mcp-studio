// Copyright 2025 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package sqliteexecutesql_test

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/googleapis/mcp-toolbox/internal/server"
	"github.com/googleapis/mcp-toolbox/internal/testutils"
	"github.com/googleapis/mcp-toolbox/internal/tools"
	"github.com/googleapis/mcp-toolbox/internal/tools/sqlite/sqliteexecutesql"
	"github.com/googleapis/mcp-toolbox/internal/util/parameters"
	_ "modernc.org/sqlite"
)

func TestParseFromYamlExecuteSql(t *testing.T) {
	ctx, err := testutils.ContextWithNewLogger()
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	tcs := []struct {
		desc string
		in   string
		want server.ToolConfigs
	}{
		{
			desc: "basic example",
			in: `
            kind: tool
            name: example_tool
            type: sqlite-execute-sql
            source: my-instance
            description: some description
            authRequired:
                - my-google-auth-service
                - other-auth-service
			`,
			want: server.ToolConfigs{
				"example_tool": sqliteexecutesql.Config{
					ConfigBase: tools.ConfigBase{
						Name:         "example_tool",
						Description:  "some description",
						AuthRequired: []string{"my-google-auth-service", "other-auth-service"},
					},
					Type:   "sqlite-execute-sql",
					Source: "my-instance",
				},
			},
		},
	}
	for _, tc := range tcs {
		t.Run(tc.desc, func(t *testing.T) {
			// Parse contents
			_, _, _, got, _, _, _, _, err := server.UnmarshalPrimitiveConfig(ctx, testutils.FormatYaml(tc.in))
			if err != nil {
				t.Fatalf("unable to unmarshal: %s", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Fatalf("incorrect parse: diff %v", diff)
			}
		})
	}

}

type chartFakeSource struct {
	testutils.MockSource
	rows  any
	calls int
}

func (s *chartFakeSource) SQLiteDB() *sql.DB { return nil }
func (s *chartFakeSource) RunSQL(context.Context, string, []any) (any, error) {
	s.calls++
	return s.rows, nil
}

func TestIncludeChartParamsReadOnlyGuard(t *testing.T) {
	ctx, err := testutils.ContextWithNewLogger()
	if err != nil {
		t.Fatalf("logger: %v", err)
	}
	cfg := sqliteexecutesql.Config{
		ConfigBase:         tools.ConfigBase{Name: "render_sql_chart", Description: "chart"},
		Type:               "sqlite-execute-sql",
		Source:             "db",
		IncludeChartParams: true,
		ReadOnly:           true,
	}
	tool, err := cfg.Initialize(ctx)
	if err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	ann := tool.GetAnnotations(nil)
	if ann == nil || ann.ReadOnlyHint == nil || !*ann.ReadOnlyHint {
		t.Fatalf("readOnly config must default to read-only annotations: %+v", ann)
	}
	paramNames := make([]string, 0, len(tool.StaticManifest().Parameters))
	for _, p := range tool.StaticManifest().Parameters {
		paramNames = append(paramNames, p.Name)
	}
	for _, want := range []string{"sql", "chart_type", "title", "x_field", "y_fields", "unit"} {
		if !slices.Contains(paramNames, want) {
			t.Fatalf("missing parameter %q in %v", want, paramNames)
		}
	}

	src := &chartFakeSource{
		MockSource: testutils.MockSource{MockSourceConfig: testutils.MockSourceConfig{Name: "db", Type: "sqlite"}},
		rows:       []any{map[string]any{"day": "2026-12-01", "cnt": 3}},
	}
	base := parameters.ParamValues{
		{Name: "chart_type", Value: "pie"},
		{Name: "title", Value: "占比"},
		{Name: "x_field", Value: "day"},
		{Name: "y_fields", Value: []any{"cnt"}},
	}
	for _, badSQL := range []string{
		"DELETE FROM stats", "UPDATE stats SET cnt=1", "INSERT INTO stats(day) VALUES ('x')", "DROP TABLE stats", "SELECT 1; DELETE FROM stats",
	} {
		params := append(parameters.ParamValues{{Name: "sql", Value: badSQL}}, base...)
		if _, terr := tool.Invoke(ctx, src, params, ""); terr == nil {
			t.Fatalf("write SQL accepted: %s", badSQL)
		}
		if src.calls != 0 {
			t.Fatalf("RunSQL was called for rejected SQL: %s", badSQL)
		}
	}

	params := append(parameters.ParamValues{{Name: "sql", Value: "SELECT day, cnt FROM stats"}}, base...)
	res, terr := tool.Invoke(ctx, src, params, "")
	if terr != nil {
		t.Fatalf("chart invocation failed: %v", terr)
	}
	if src.calls != 1 {
		t.Fatalf("expected RunSQL to be called once, got %d", src.calls)
	}
	structured, ok := res.(tools.StructuredToolResult)
	if !ok {
		t.Fatalf("expected StructuredToolResult, got %T", res)
	}
	if widget, ok := structured.StructuredContent["widget"].(map[string]any); !ok || widget["type"] != "pie" {
		t.Fatalf("unexpected widget: %#v", structured.StructuredContent["widget"])
	}
}
