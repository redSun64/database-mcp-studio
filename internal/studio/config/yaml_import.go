package config

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	yaml "github.com/goccy/go-yaml"
	"github.com/googleapis/mcp-toolbox/internal/server"
	"github.com/googleapis/mcp-toolbox/internal/studio/crypto"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
)

// ImportSummary reports how many objects were imported from a Toolbox YAML payload.
type ImportSummary struct {
	Sources   int `json:"sources"`
	Tools     int `json:"tools"`
	Apps      int `json:"apps"`
	Endpoints int `json:"endpoints"`
}

// ImportTenantYAML parses flat or nested Toolbox YAML documents and upserts them into a tenant.
func ImportTenantYAML(ctx context.Context, st *store.Store, cipher *crypto.Cipher, tenantID string, raw []byte) (ImportSummary, error) {
	docs, err := decodeYAMLDocuments(raw)
	if err != nil {
		return ImportSummary{}, err
	}

	var summary ImportSummary
	for _, doc := range docs {
		kind, _ := doc["kind"].(string)
		name, _ := doc["name"].(string)
		if kind == "" {
			continue
		}
		switch kind {
		case "source":
			if err := importSourceDoc(ctx, st, cipher, tenantID, name, doc); err != nil {
				return summary, err
			}
			summary.Sources++
		case "tool":
			if err := importToolDoc(ctx, st, tenantID, name, doc); err != nil {
				return summary, err
			}
			summary.Tools++
		case "resource":
			isUI, _ := doc["ui"].(bool)
			if isUI {
				if err := importUIResourceDoc(ctx, st, tenantID, name, doc); err != nil {
					return summary, err
				}
				summary.Apps++
			}
		case "group", "toolset":
			if name == "" {
				name = "default"
			}
			if err := importGroupDoc(ctx, st, tenantID, name, doc); err != nil {
				return summary, err
			}
			summary.Endpoints++
		}
	}
	return summary, nil
}

// ValidateSourceDatabase applies only to new Studio writes and connection tests.
// Existing Toolbox configurations may intentionally use qualified table names.
func ValidateSourceDatabase(driver string, cfg map[string]any) error {
	db, _ := cfg["database"].(string)
	if driver == "mysql" && strings.TrimSpace(db) == "" {
		return fmt.Errorf("MySQL 数据源必须填写数据库名称")
	}
	return nil
}

func importSourceDoc(ctx context.Context, st *store.Store, cipher *crypto.Cipher, tenantID, name string, doc map[string]any) error {
	srcType, _ := doc["type"].(string)
	if err := ValidateSourceDatabase(srcType, doc); err != nil {
		return fmt.Errorf("invalid source %q: %w", name, err)
	}
	valMap := cloneWithoutKind(doc)
	valMap["name"] = name
	if _, err := server.UnmarshalYAMLSourceConfig(ctx, name, valMap); err != nil {
		return fmt.Errorf("invalid source %q: %w", name, err)
	}

	cfgMap := cloneWithoutKeys(doc, "kind", "name", "type")
	if cipher != nil {
		var err error
		cfgMap, err = cipher.EncryptSensitiveMap(cfgMap)
		if err != nil {
			return err
		}
	}
	rawJSON, _ := json.Marshal(cfgMap)
	_, err := st.UpsertSource(ctx, tenantID, store.Source{
		Name:       name,
		Type:       srcType,
		ConfigJSON: string(rawJSON),
		Enabled:    true,
	})
	return err
}

func importToolDoc(ctx context.Context, st *store.Store, tenantID, name string, doc map[string]any) error {
	valMap := cloneWithoutKind(doc)
	valMap["name"] = name
	if _, err := server.UnmarshalYAMLToolConfig(ctx, name, valMap); err != nil {
		return fmt.Errorf("invalid tool %q: %w", name, err)
	}

	toolType, _ := doc["type"].(string)
	sourceName, _ := doc["source"].(string)
	desc, _ := doc["description"].(string)

	var uiRes string
	if uiMap, ok := doc["ui"].(map[string]any); ok {
		uiRes, _ = uiMap["resource"].(string)
	}

	authBytes := []byte("[]")
	if authReq, ok := doc["authRequired"]; ok {
		if b, err := json.Marshal(authReq); err == nil {
			authBytes = b
		}
	}

	cfgMap := cloneWithoutKeys(doc, "kind", "name", "type", "source", "description", "authRequired", "ui")
	rawJSON, _ := json.Marshal(cfgMap)
	_, err := st.UpsertTool(ctx, tenantID, store.Tool{
		Name:             name,
		Type:             toolType,
		SourceName:       sourceName,
		Description:      desc,
		ConfigJSON:       string(rawJSON),
		AuthRequiredJSON: string(authBytes),
		UIResourceName:   uiRes,
		Enabled:          true,
	})
	return err
}

func importUIResourceDoc(ctx context.Context, st *store.Store, tenantID, name string, doc map[string]any) error {
	uri, _ := doc["uri"].(string)
	mimeType, _ := doc["mimeType"].(string)
	textBody, _ := doc["text"].(string)
	cspBytes := []byte("{}")
	if csp, ok := doc["csp"]; ok {
		if b, err := json.Marshal(csp); err == nil {
			cspBytes = b
		}
	}
	_, err := st.UpsertApp(ctx, tenantID, store.App{
		Name:       name,
		URI:        uri,
		Type:       "html",
		MimeType:   mimeType,
		Content:    textBody,
		ConfigJSON: "{}",
		CSPJSON:    string(cspBytes),
		Enabled:    true,
	})
	return err
}

func importGroupDoc(ctx context.Context, st *store.Store, tenantID, name string, doc map[string]any) error {
	desc, _ := doc["description"].(string)
	var toolNames []string
	if rawTools, ok := doc["tools"].([]any); ok {
		for _, item := range rawTools {
			if s, ok := item.(string); ok {
				toolNames = append(toolNames, s)
			}
		}
	}
	toolBytes, _ := json.Marshal(toolNames)
	if len(toolNames) == 0 {
		toolBytes = []byte("[]")
	}
	_, err := st.UpsertEndpoint(ctx, tenantID, store.Endpoint{
		Slug:          name,
		Name:          name,
		Description:   desc,
		ToolNamesJSON: string(toolBytes),
		AppNamesJSON:  "[]",
		AuthMode:      store.EndpointAuthToken,
		Enabled:       true,
	})
	return err
}

func decodeYAMLDocuments(raw []byte) ([]map[string]any, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var flat []map[string]any

	nestedKindMap := map[string]string{
		"sources":   "source",
		"tools":     "tool",
		"resources": "resource",
		"groups":    "group",
		"toolsets":  "toolset",
	}

	for {
		var doc map[string]any
		err := dec.Decode(&doc)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse YAML: %w", err)
		}
		if len(doc) == 0 {
			continue
		}
		if _, hasKind := doc["kind"]; hasKind {
			flat = append(flat, doc)
			continue
		}
		// Expand nested Toolbox YAML format (sources:, tools:, resources:, groups:, toolsets:).
		for section, kind := range nestedKindMap {
			sub, ok := doc[section].(map[string]any)
			if !ok {
				continue
			}
			for itemName, itemVal := range sub {
				switch typed := itemVal.(type) {
				case map[string]any:
					entry := cloneWithoutKind(typed)
					entry["kind"] = kind
					entry["name"] = itemName
					flat = append(flat, entry)
				case []any:
					if kind == "toolset" {
						flat = append(flat, map[string]any{
							"kind":  "toolset",
							"name":  itemName,
							"tools": typed,
						})
					}
				}
			}
		}
	}
	return flat, nil
}

func cloneWithoutKind(m map[string]any) map[string]any {
	return cloneWithoutKeys(m, "kind")
}

func cloneWithoutKeys(m map[string]any, skip ...string) map[string]any {
	skipSet := make(map[string]struct{}, len(skip))
	for _, k := range skip {
		skipSet[strings.ToLower(k)] = struct{}{}
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if _, omit := skipSet[strings.ToLower(k)]; omit {
			continue
		}
		out[k] = v
	}
	return out
}
