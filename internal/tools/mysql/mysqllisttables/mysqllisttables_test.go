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

package mysqllisttables_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/googleapis/mcp-toolbox/internal/server"
	"github.com/googleapis/mcp-toolbox/internal/sources"
	"github.com/googleapis/mcp-toolbox/internal/testutils"
	"github.com/googleapis/mcp-toolbox/internal/tools"
	mysqllisttables "github.com/googleapis/mcp-toolbox/internal/tools/mysql/mysqllisttables"
	"github.com/googleapis/mcp-toolbox/internal/util/parameters"
)

func TestParseFromYamlMySQLListTables(t *testing.T) {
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
            type: mysql-list-tables
            source: my-mysql-instance
            description: some description
            authRequired:
                - my-google-auth-service
                - other-auth-service
			`,
			want: server.ToolConfigs{
				"example_tool": mysqllisttables.Config{
					ConfigBase: tools.ConfigBase{
						Name:         "example_tool",
						Description:  "some description",
						AuthRequired: []string{"my-google-auth-service", "other-auth-service"},
					},
					Type:   "mysql-list-tables",
					Source: "my-mysql-instance",
				},
			},
		},
		{
			desc: "allSchemas enabled",
			in: `
            kind: tool
            name: all_schemas_tool
            type: mysql-list-tables
            source: my-mysql-instance
            description: some description
            allSchemas: true
			`,
			want: server.ToolConfigs{
				"all_schemas_tool": mysqllisttables.Config{
					ConfigBase: tools.ConfigBase{
						Name:         "all_schemas_tool",
						Description:  "some description",
						AuthRequired: []string{},
					},
					Type:       "mysql-list-tables",
					Source:     "my-mysql-instance",
					AllSchemas: true,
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

type fakeMySQLSource struct {
	gotSQL    string
	gotParams []any
}

func (f *fakeMySQLSource) SourceType() string          { return "mysql" }
func (f *fakeMySQLSource) ToConfig() sources.SourceConfig { return nil }
func (f *fakeMySQLSource) IsReadOnly() bool            { return true }
func (f *fakeMySQLSource) MySQLPool() *sql.DB          { return nil }
func (f *fakeMySQLSource) RunSQL(_ context.Context, stmt string, params []any) (any, error) {
	f.gotSQL = stmt
	f.gotParams = params
	return []any{}, nil
}

func TestInvokeSchemaScope(t *testing.T) {
	ctx, err := testutils.ContextWithNewLogger()
	if err != nil {
		t.Fatalf("unexpected error: %s", err)
	}
	defaultCfg := mysqllisttables.Config{
		ConfigBase: tools.ConfigBase{Name: "list_tables", Description: "desc"},
		Type:       "mysql-list-tables",
		Source:     "my-mysql",
	}
	tl, err := defaultCfg.Initialize(ctx)
	if err != nil {
		t.Fatalf("initialize default: %s", err)
	}
	src := &fakeMySQLSource{}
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
		t.Fatalf("invoke default: %v", toolErr)
	}
	if !strings.Contains(src.gotSQL, "T.TABLE_SCHEMA = DATABASE()") {
		t.Fatalf("expected default query to restrict to DATABASE(), got SQL:\n%s", src.gotSQL)
	}
	if !strings.Contains(src.gotSQL, "T.TABLE_NAME AS name") || !strings.Contains(src.gotSQL, "IFNULL(T.TABLE_COMMENT, '') AS comment") {
		t.Fatalf("expected simple query to select table name and comment only, got SQL:\n%s", src.gotSQL)
	}
	if strings.Contains(src.gotSQL, "object_details") {
		t.Fatalf("did not expect heavy object_details in simple query, got SQL:\n%s", src.gotSQL)
	}

	// Verify explicit detailed output still returns full column/index metadata.
	srcDetailed := &fakeMySQLSource{}
	_, toolErr = tl.Invoke(ctx, srcDetailed, parameters.ParamValues{
		{Name: "table_names", Value: "work_ticket"},
		{Name: "output_format", Value: "detailed"},
	}, "")
	if toolErr != nil {
		t.Fatalf("invoke detailed: %v", toolErr)
	}
	if !strings.Contains(srcDetailed.gotSQL, "object_details") {
		t.Fatalf("expected detailed query to include object_details, got SQL:\n%s", srcDetailed.gotSQL)
	}

	allCfg := mysqllisttables.Config{
		ConfigBase: tools.ConfigBase{Name: "list_tables_all", Description: "desc"},
		Type:       "mysql-list-tables",
		Source:     "my-mysql",
		AllSchemas: true,
	}
	tlAll, err := allCfg.Initialize(ctx)
	if err != nil {
		t.Fatalf("initialize allSchemas: %s", err)
	}
	srcAll := &fakeMySQLSource{}
	_, toolErr = tlAll.Invoke(ctx, srcAll, parameters.ParamValues{
		{Name: "table_names", Value: ""},
		{Name: "output_format", Value: "simple"},
	}, "")
	if toolErr != nil {
		t.Fatalf("invoke allSchemas: %v", toolErr)
	}
	if strings.Contains(srcAll.gotSQL, "T.TABLE_SCHEMA = DATABASE()") {
		t.Fatalf("did not expect DATABASE() restriction when allSchemas=true, got SQL:\n%s", srcAll.gotSQL)
	}
}
