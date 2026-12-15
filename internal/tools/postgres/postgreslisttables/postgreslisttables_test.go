// Modified by the Database MCP Studio project. See MODIFICATIONS.md.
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

package postgreslisttables_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/googleapis/mcp-toolbox/internal/server"
	"github.com/googleapis/mcp-toolbox/internal/sources"
	"github.com/googleapis/mcp-toolbox/internal/testutils"
	"github.com/googleapis/mcp-toolbox/internal/tools"
	postgreslisttables "github.com/googleapis/mcp-toolbox/internal/tools/postgres/postgreslisttables"
	"github.com/googleapis/mcp-toolbox/internal/util/parameters"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestParseFromYamlPostgresListTables(t *testing.T) {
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
            type: postgres-list-tables
            source: my-postgres-instance
            description: some description
            authRequired:
                - my-google-auth-service
                - other-auth-service
			`,
			want: server.ToolConfigs{
				"example_tool": postgreslisttables.Config{
					ConfigBase: tools.ConfigBase{
						Name:         "example_tool",
						Description:  "some description",
						AuthRequired: []string{"my-google-auth-service", "other-auth-service"},
					},
					Type:   "postgres-list-tables",
					Source: "my-postgres-instance",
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

type fakePGSource struct {
	gotSQL    string
	gotParams []any
}

func (f *fakePGSource) SourceType() string          { return "postgres" }
func (f *fakePGSource) ToConfig() sources.SourceConfig { return nil }
func (f *fakePGSource) IsReadOnly() bool            { return true }
func (f *fakePGSource) PostgresPool() *pgxpool.Pool { return nil }
func (f *fakePGSource) RunSQL(_ context.Context, stmt string, params []any) (any, error) {
	f.gotSQL = stmt
	f.gotParams = params
	return []any{}, nil
}

func TestInvokeOutputFormat(t *testing.T) {
	ctx, err := testutils.ContextWithNewLogger()
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	cfg := postgreslisttables.Config{
		ConfigBase: tools.ConfigBase{Name: "list_tables", Description: "desc"},
		Type:       "postgres-list-tables",
		Source:     "my-pg",
	}
	tl, err := cfg.Initialize(ctx)
	if err != nil {
		t.Fatalf("initialize: %s", err)
	}
	src := &fakePGSource{}
	manifest, mErr := tl.Manifest(src)
	if mErr != nil {
		t.Fatalf("manifest: %v", mErr)
	}
	if len(manifest.Parameters) < 2 || manifest.Parameters[1].Default != "simple" {
		t.Fatalf("expected output_format default to be 'simple', got %#v", manifest.Parameters)
	}

	_, toolErr := tl.Invoke(ctx, src, parameters.ParamValues{
		{Name: "table_names", Value: ""},
		{Name: "output_format", Value: "simple"},
	}, "")
	if toolErr != nil {
		t.Fatalf("invoke simple: %v", toolErr)
	}
	if !strings.Contains(src.gotSQL, "t.relname AS name") || !strings.Contains(src.gotSQL, "AS comment") {
		t.Fatalf("expected simple SQL to return schema_name, name and comment, got SQL:\n%s", src.gotSQL)
	}
	if strings.Contains(src.gotSQL, "object_details") {
		t.Fatalf("did not expect object_details in simple SQL, got SQL:\n%s", src.gotSQL)
	}

	srcDetailed := &fakePGSource{}
	_, toolErr = tl.Invoke(ctx, srcDetailed, parameters.ParamValues{
		{Name: "table_names", Value: "orders"},
		{Name: "output_format", Value: "detailed"},
	}, "")
	if toolErr != nil {
		t.Fatalf("invoke detailed: %v", toolErr)
	}
	if !strings.Contains(srcDetailed.gotSQL, "object_details") {
		t.Fatalf("expected detailed SQL to include object_details, got SQL:\n%s", srcDetailed.gotSQL)
	}
}
