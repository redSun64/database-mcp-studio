package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	yaml "github.com/goccy/go-yaml"
	"github.com/googleapis/mcp-toolbox/internal/server"
	"github.com/googleapis/mcp-toolbox/internal/studio/crypto"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
)

// ImportSummary reports how many objects were imported from a Toolbox YAML payload.
type ImportSummary struct {
	Sources        int          `json:"sources"`
	Tools          int          `json:"tools"`
	Apps           int          `json:"apps"`
	Endpoints      int          `json:"endpoints"`
	Files          []ImportFile `json:"files,omitempty"`
	PendingSources []string     `json:"pendingSources,omitempty"`
}

// ImportFile describes one UI resource without returning uploaded HTML.
type ImportFile struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Filename string `json:"filename"`
	Existing bool   `json:"existing"`
	Status   string `json:"status"`
}

// ImportTenantYAML parses flat or nested Toolbox YAML documents and upserts them into a tenant.
func ImportTenantYAML(ctx context.Context, st *store.Store, cipher *crypto.Cipher, tenantID string, raw []byte) (ImportSummary, error) {
	return ImportTenantYAMLWithFiles(ctx, st, cipher, tenantID, raw, nil, false)
}

// ImportTenantYAMLWithFiles resolves UI paths only against explicit uploads, never the host filesystem.
func ImportTenantYAMLWithFiles(ctx context.Context, st *store.Store, cipher *crypto.Cipher, tenantID string, raw []byte, files map[string]string, preview bool) (ImportSummary, error) {
	docs, err := decodeYAMLDocuments(raw)
	if err != nil {
		return ImportSummary{}, err
	}
	// Preview runs exactly the same constraints and reference checks, but never commits.
	rollbackPreview := errors.New("preview complete")
	var summary ImportSummary
	err = st.Transaction(ctx, func(tx *store.Store) error {
		var err error
		summary, err = mergeDocuments(ctx, tx, cipher, tenantID, docs, files)
		if err != nil {
			return err
		}
		snap, err := tx.BuildTenantSnapshot(ctx, tenantID)
		if err != nil {
			return err
		}
		if _, _, err = buildServerConfig(ctx, snap, cipher, true); err != nil {
			return err
		}
		if preview {
			return rollbackPreview
		}
		return nil
	})
	if err != nil && !errors.Is(err, rollbackPreview) {
		return ImportSummary{}, err
	}
	return summary, nil
}

func mergeDocuments(ctx context.Context, st *store.Store, cipher *crypto.Cipher, tenantID string, docs []map[string]any, files map[string]string) (ImportSummary, error) {
	var summary ImportSummary
	existing, err := st.ListApps(ctx, tenantID)
	if err != nil {
		return summary, err
	}
	byName := make(map[string]store.App)
	for _, app := range existing {
		byName[app.Name] = app
	}
	groups := make(map[string]bool)
	seenApps := make(map[string]bool)
	used := make(map[string]string)
	for _, doc := range docs {
		kind, _ := doc["kind"].(string)
		name, _ := doc["name"].(string)
		if kind == "" {
			continue
		}
		switch kind {
		case "source":
			doc, err = restoreImportDocSecrets(ctx, st, cipher, tenantID, "source", name, doc)
			if err != nil {
				return summary, err
			}
			if err := importSourceDoc(ctx, st, cipher, tenantID, name, doc); err != nil {
				return summary, err
			}
			if HasSourcePlaceholder(doc) {
				summary.PendingSources = append(summary.PendingSources, name)
			}
			summary.Sources++
		case "tool":
			doc, err = restoreImportDocSecrets(ctx, st, cipher, tenantID, "tool", name, doc)
			if err != nil {
				return summary, err
			}
			if err := importToolDoc(ctx, st, cipher, tenantID, name, doc); err != nil {
				return summary, err
			}
			summary.Tools++
		case "resource":
			isUI, _ := doc["ui"].(bool)
			if !isUI {
				continue
			}
			name = strings.TrimSpace(name)
			if seenApps[name] {
				return summary, fmt.Errorf("duplicate UI resource %q", name)
			}
			seenApps[name] = true
			summary.Apps++
			if doc["type"] == "file" {
				location, _ := doc["path"].(string)
				if strings.TrimSpace(location) == "" && name != "" {
					location = "./ui/" + name + ".html"
					doc["path"] = location
				}
				base := path.Base(strings.ReplaceAll(location, "\\", "/"))
				if strings.TrimSpace(location) == "" || base == "." || base == ".." || base == "/" {
					return summary, fmt.Errorf("resource %q requires a file path", name)
				}
				old, exists := byName[name]
				file := ImportFile{Name: name, Path: location, Filename: base, Existing: exists, Status: "pending"}
				body, supplied := files[base]
				if supplied {
					if strings.TrimSpace(body) == "" {
						return summary, fmt.Errorf("empty HTML file %q", base)
					}
					if previous, ok := used[base]; ok && previous != location {
						return summary, fmt.Errorf("ambiguous HTML filename %q: use distinct filenames", base)
					}
					used[base] = location
					file.Status = "attached"
				} else if exists && (old.Type != "html" || strings.TrimSpace(old.Content) != "") {
					file.Status = "reuse"
				}
				summary.Files = append(summary.Files, file)
				if file.Status == "reuse" {
					continue
				}
				doc["text"] = body
			} else if body, _ := doc["text"].(string); strings.TrimSpace(body) == "" {
				return summary, fmt.Errorf("resource %q requires non-empty text", name)
			}
			if err := importUIResourceDoc(ctx, st, tenantID, name, doc); err != nil {
				return summary, err
			}
		case "group", "toolset":
			name = strings.TrimSpace(name)
			if name == "" && kind == "toolset" {
				name = "default"
			}
			if groups[name] {
				return summary, fmt.Errorf("duplicate group %q", name)
			}
			groups[name] = true
			if err := importGroupDoc(ctx, st, tenantID, name, doc); err != nil {
				return summary, err
			}
			summary.Endpoints++
		}
	}
	if len(used) != len(files) {
		return summary, fmt.Errorf("one or more HTML files do not match any UI resource path")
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

// restoreImportDocSecrets preserves existing credentials when an imported YAML
// uses API/export masks instead of real secret values.
func restoreImportDocSecrets(ctx context.Context, st *store.Store, cipher *crypto.Cipher, tenantID, kind, name string, doc map[string]any) (map[string]any, error) {
	var raw string
	switch kind {
	case "source":
		if row, err := st.GetSource(ctx, tenantID, name); err == nil {
			raw = row.ConfigJSON
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	case "tool":
		if row, err := st.GetTool(ctx, tenantID, name); err == nil {
			raw = row.ConfigJSON
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	var old map[string]any
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &old); err != nil {
			return nil, fmt.Errorf("parse stored %s %q config: %w", kind, name, err)
		}
		if cipher != nil {
			var err error
			old, err = cipher.DecryptSensitiveMap(old)
			if err != nil {
				return nil, fmt.Errorf("decrypt stored %s %q secrets: %w", kind, name, err)
			}
		}
	}
	restored, err := crypto.RestoreMasked(map[string]any(doc), old)
	if err != nil {
		return nil, fmt.Errorf("restore masked secrets for %s %q: %w", kind, name, err)
	}
	out, ok := restored.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("invalid %s %q document", kind, name)
	}
	return out, nil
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

func importToolDoc(ctx context.Context, st *store.Store, cipher *crypto.Cipher, tenantID, name string, doc map[string]any) error {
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
	if ui, ok := doc["ui"].(map[string]any); ok && ui["visibility"] != nil {
		cfgMap["ui"] = document{"visibility": ui["visibility"]}
	}
	if cipher != nil {
		var err error
		cfgMap, err = cipher.EncryptSensitiveMap(cfgMap)
		if err != nil {
			return fmt.Errorf("encrypt tool %q secrets: %w", name, err)
		}
	}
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
	var border *bool
	if value, ok := doc["prefersBorder"].(bool); ok {
		border = &value
	}
	cfg := map[string]any{}
	if desc, ok := doc["description"]; ok {
		cfg["description"] = desc
	}
	if doc["type"] == "file" {
		cfg["path"] = doc["path"]
	}
	if doc["type"] == "file" && textBody == "" {
		cfg["pendingPath"] = doc["path"]
	}
	if permissions, ok := doc["permissions"]; ok {
		cfg["permissions"] = permissions
	}
	configJSON, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	cspBytes := []byte("{}")
	if csp, ok := doc["csp"]; ok {
		if b, err := json.Marshal(csp); err == nil {
			cspBytes = b
		}
	}
	_, err = st.UpsertApp(ctx, tenantID, store.App{
		Name:          name,
		URI:           uri,
		Type:          "html",
		MimeType:      mimeType,
		Content:       textBody,
		ConfigJSON:    string(configJSON),
		PrefersBorder: border,
		CSPJSON:       string(cspBytes),
		Enabled:       true,
	})
	return err
}

func importGroupDoc(ctx context.Context, st *store.Store, tenantID, name string, doc map[string]any) error {
	desc, _ := doc["description"].(string)
	rawTools, ok := doc["tools"].([]any)
	if !ok {
		return fmt.Errorf("group %q: tools must be a list of tool names", name)
	}
	toolNames := make([]string, 0, len(rawTools))
	seen := make(map[string]bool)
	for _, item := range rawTools {
		tool, ok := item.(string)
		if !ok || strings.TrimSpace(tool) == "" || seen[tool] {
			return fmt.Errorf("group %q: invalid or duplicate tool name %v", name, item)
		}
		seen[tool] = true
		toolNames = append(toolNames, tool)
	}
	toolBytes, _ := json.Marshal(toolNames)
	ep := store.Endpoint{
		Slug:          name,
		Name:          name,
		Description:   desc,
		ToolNamesJSON: string(toolBytes),
		AppNamesJSON:  "[]",
		AuthMode:      store.EndpointAuthToken, Enabled: true,
	}
	old, err := st.GetEndpointBySlug(ctx, tenantID, name)
	if err == nil {
		ep.Name, ep.AuthMode, ep.AppNamesJSON = old.Name, old.AuthMode, old.AppNamesJSON
		bindings, e := DecodePrebuiltBindings(old.PrebuiltToolsJSON)
		if e != nil {
			return e
		}
		retained := bindings[:0]
		for _, b := range bindings {
			if seen[b.EffectiveName()] {
				retained = append(retained, b)
				delete(seen, b.EffectiveName())
			}
		}
		custom := toolNames[:0]
		for _, n := range toolNames {
			if seen[n] {
				custom = append(custom, n)
			}
		}
		raw, _ := json.Marshal(custom)
		ep.ToolNamesJSON = string(raw)
		if len(retained) > 0 {
			raw, _ = json.Marshal(retained)
			ep.PrebuiltToolsJSON = string(raw)
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	_, err = st.UpsertEndpoint(ctx, tenantID, ep)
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
		for section := range doc {
			if _, ok := nestedKindMap[section]; !ok {
				return nil, fmt.Errorf("unsupported YAML section %q", section)
			}
		}
		for section, kind := range nestedKindMap {
			sub, ok := doc[section].(map[string]any)
			if !ok && doc[section] != nil {
				return nil, fmt.Errorf("%s must be a mapping", section)
			}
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
					if kind != "toolset" && kind != "group" {
						return nil, fmt.Errorf("invalid %s %q: expected a mapping", kind, itemName)
					}
					flat = append(flat, map[string]any{
						"kind":  kind,
						"name":  itemName,
						"tools": typed,
					})
				default:
					return nil, fmt.Errorf("invalid %s %q", kind, itemName)
				}
			}
		}
	}
	if len(flat) == 0 {
		return nil, fmt.Errorf("no Toolbox configuration found")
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
