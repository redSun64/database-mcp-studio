package config

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/googleapis/mcp-toolbox/internal/studio/crypto"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
)

var ErrStale = errors.New("workspace changed, reload the draft before saving")
var previewDone = errors.New("preview complete")

type Change struct {
	Action string `json:"action"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
}
type Draft struct {
	Revision string   `json:"revision"`
	YAML     string   `json:"yaml,omitempty"`
	Changes  []Change `json:"changes"`
}
type Edit struct {
	BaseRevision  string            `json:"baseRevision"`
	YAML          string            `json:"yaml"`
	Mode          string            `json:"mode"`
	ConfirmDelete bool              `json:"confirmDelete"`
	Files         map[string]string `json:"-"`
	Actor         string            `json:"-"`
	Agent         bool              `json:"-"`
}

func Revision(s store.TenantSnapshot) string {
	b, _ := json.Marshal(s)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func FilePath(a store.App) string {
	m, _ := decodeJSONMap(a.ConfigJSON)
	for _, k := range []string{"path", "pendingPath"} {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return "./ui/" + a.Name + ".html"
}
func ReadDraft(s store.TenantSnapshot, agent bool, kind, name string) (Draft, error) {
	docs, err := workspaceDocuments(s, agent)
	if err != nil {
		return Draft{}, err
	}
	selected := docs[:0]
	for _, d := range docs {
		if (kind == "" || kind == d["kind"]) && (name == "" || name == d["name"]) {
			selected = append(selected, d)
		}
	}
	if name != "" && len(selected) == 0 {
		return Draft{}, errors.New("resource not found")
	}
	data, err := encodeDocuments(selected)
	return Draft{Revision: Revision(s), YAML: string(data), Changes: []Change{}}, err
}

func equivalent(a, b document) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// A masked value may only stand for the credential in the same location.
func restoreMasked(next, old any) (any, error) {
	switch v := next.(type) {
	case document:
		prior, _ := old.(document)
		for k, item := range v {
			resolved, err := restoreMasked(item, prior[k])
			if err != nil {
				return nil, err
			}
			v[k] = resolved
		}
	case []any:
		prior, _ := old.([]any)
		for i, item := range v {
			var before any
			if i < len(prior) {
				before = prior[i]
			}
			resolved, err := restoreMasked(item, before)
			if err != nil {
				return nil, err
			}
			v[i] = resolved
		}
	case string:
		if v == "********" {
			if old == nil {
				return nil, errors.New("missing original credential")
			}
			return old, nil
		}
	}
	return next, nil
}

func ApplyDraft(ctx context.Context, st *store.Store, cipher *crypto.Cipher, id string, e Edit, preview bool) (Draft, error) {
	result := Draft{Changes: []Change{}}
	if e.Mode == "" {
		e.Mode = "merge"
	}
	if e.Mode != "merge" && e.Mode != "replace" {
		return result, errors.New("expected merge or replace")
	}
	docs, err := decodeYAMLDocuments([]byte(e.YAML))
	if err != nil {
		return result, err
	}
	err = st.Transaction(ctx, func(tx *store.Store) error {
		if err := tx.LockWorkspace(ctx, id); err != nil {
			return err
		}
		before, err := tx.BuildTenantSnapshot(ctx, id)
		if err != nil {
			return err
		}
		result.Revision = Revision(before)
		if e.BaseRevision != result.Revision {
			return ErrStale
		}
		if err := applyDocuments(ctx, tx, cipher, before, e, docs, &result); err != nil {
			return err
		}
		after, err := tx.BuildTenantSnapshot(ctx, id)
		if err != nil {
			return err
		}
		if _, _, err = buildServerConfig(ctx, after, cipher, true); err != nil {
			return err
		}
		if preview {
			return previewDone
		}
		result.Revision = Revision(after)
		actor := e.Actor
		if actor == "" {
			actor = "admin"
		}
		detail, _ := json.Marshal(result.Changes)
		return tx.AppendAuditLog(ctx, store.AuditLog{TenantID: id, Actor: actor, Action: "workspace.update", TargetType: "draft", TargetID: result.Revision, DetailJSON: string(detail)})
	})
	if errors.Is(err, previewDone) {
		err = nil
	}
	return result, err
}

type resourceID struct{ kind, name string }

func applyDocuments(ctx context.Context, tx *store.Store, cipher *crypto.Cipher, s store.TenantSnapshot, e Edit, docs []document, result *Draft) error {
	agent := e.Agent
	id := s.Tenant.ID
	original, err := workspaceDocuments(s, agent)
	if err != nil {
		return err
	}
	prior := map[resourceID]document{}
	for _, d := range original {
		prior[resourceID{d["kind"].(string), d["name"].(string)}] = d
	}
	sources := map[string]store.Source{}
	apps := map[string]store.App{}
	custom := map[string]bool{}
	disabled := map[resourceID]bool{}
	for _, v := range s.Sources {
		sources[v.Name] = v
		disabled[resourceID{"source", v.Name}] = !v.Enabled
	}
	for _, v := range s.Tools {
		custom[v.Name] = true
		disabled[resourceID{"tool", v.Name}] = !v.Enabled
	}
	for _, v := range s.Apps {
		apps[v.Name] = v
		disabled[resourceID{"resource", v.Name}] = !v.Enabled
	}
	for _, v := range s.Endpoints {
		disabled[resourceID{"group", v.Slug}] = !v.Enabled
	}
	seen := map[resourceID]bool{}
	used := map[string]bool{}
	for _, d := range docs {
		kind, _ := d["kind"].(string)
		name, _ := d["name"].(string)
		if kind == "toolset" {
			kind = "group"
			d["kind"] = kind
		}
		key := resourceID{kind, name}
		if name == "" || name != strings.TrimSpace(name) || seen[key] || disabled[key] {
			return fmt.Errorf("missing, duplicate or disabled %s %q", kind, name)
		}
		seen[key] = true
		old := prior[key]
		body, attached := e.Files[name]
		if kind == "resource" && attached && equivalent(old, d) {
			a := apps[name]
			if a.Type == "html" && body == a.Content {
				used[name] = true
				continue
			}
		}
		if equivalent(old, d) && !(kind == "resource" && attached) {
			continue
		}
		action := "update"
		if old == nil {
			action = "add"
		}
		result.Changes = append(result.Changes, Change{action, kind, name})
		switch kind {
		case "source":
			if agent {
				return errors.New("agents cannot edit connections")
			}
			productID, policyJSON, hasStudio, metaErr := extractStudioMeta(d)
			if metaErr != nil {
				return metaErr
			}
			delete(d, "studio")
			if src, ok := sources[name]; ok {
				current, err := decodeJSONMap(src.ConfigJSON)
				if err != nil {
					return err
				}
				if cipher != nil {
					current, err = cipher.DecryptSensitiveMap(current)
					if err != nil {
						return err
					}
				}
				if _, err = restoreMasked(d, current); err != nil {
					return err
				}
			} else if _, err = restoreMasked(d, nil); err != nil {
				return err
			}
			err = importSourceDoc(ctx, tx, cipher, id, name, d, productID, policyJSON, hasStudio)
		case "tool":
			if old != nil && !custom[name] {
				return fmt.Errorf("prebuilt tool %q is managed by its endpoint", name)
			}
			if old != nil {
				for _, existing := range s.Tools {
					if existing.Name != name {
						continue
					}
					current, derr := decodeJSONMap(existing.ConfigJSON)
					if derr != nil {
						return derr
					}
					if cipher != nil {
						current, derr = cipher.DecryptSensitiveMap(current)
						if derr != nil {
							return derr
						}
					}
					restored, rerr := crypto.RestoreMasked(map[string]any(d), current)
					if rerr != nil {
						return rerr
					}
					d = restored.(map[string]any)
					break
				}
			} else {
				if _, rerr := crypto.RestoreMasked(map[string]any(d), nil); rerr != nil {
					return rerr
				}
			}
			if agent {
				if !equivalent(document{"auth": old["authRequired"]}, document{"auth": d["authRequired"]}) {
					return errors.New("agents cannot change authentication")
				}
				src, _ := d["source"].(string)
				if !sources[src].Enabled {
					return fmt.Errorf("unknown or disabled source %q", src)
				}
				if old != nil {
					oldSrc, _ := old["source"].(string)
					if oldSrc != src {
						return errors.New("agents cannot change an existing tool's source binding")
					}
				}
			}
			err = importToolDoc(ctx, tx, cipher, id, name, d)
		case "group":
			for k := range d {
				if k != "kind" && k != "name" && k != "tools" && k != "description" {
					return fmt.Errorf("unsupported group field %q", k)
				}
			}
			err = importGroupDoc(ctx, tx, id, name, d)
		case "resource":
			loc, _ := d["path"].(string)
			if strings.TrimSpace(loc) == "" && name != "" {
				loc = "./ui/" + name + ".html"
				d["path"] = loc
			}
			if d["type"] != "file" || d["ui"] != true || !ValidHTMLPath(loc) || d["text"] != nil {
				return errors.New("expected a UI file resource with a relative .html path")
			}
			a, exists := apps[name]
			if exists && a.Type != "html" && !attached {
				return fmt.Errorf("upload the new file for %q first", name)
			}
			if attached {
				used[name] = true
				d["text"] = body
			} else if exists {
				if FilePath(a) != loc {
					return fmt.Errorf("upload the new file for %q first", name)
				}
				d["text"] = a.Content
			}
			err = importUIResourceDoc(ctx, tx, id, name, d)
		default:
			return fmt.Errorf("unsupported kind %q", kind)
		}
		if err != nil {
			return fmt.Errorf("%s %q: %w", kind, name, err)
		}
	}
	if len(used) != len(e.Files) {
		return errors.New("uploaded files must match resource documents")
	}
	if e.Mode == "replace" {
		remove := map[string]func(context.Context, string, string) error{"group": tx.DeleteEndpoint, "tool": tx.DeleteTool, "resource": tx.DeleteApp, "source": tx.DeleteSource}
		for _, kind := range []string{"group", "tool", "resource", "source"} {
			for key := range prior {
				if key.kind != kind || seen[key] || kind == "tool" && !custom[key.name] {
					continue
				}
				if agent || !e.ConfirmDelete {
					return errors.New("deletion requires confirmation in Studio")
				}
				if err := remove[kind](ctx, id, key.name); err != nil {
					return err
				}
				result.Changes = append(result.Changes, Change{"delete", kind, key.name})
			}
		}
	}
	sort.Slice(result.Changes, func(i, j int) bool {
		a, b := result.Changes[i], result.Changes[j]
		return a.Kind+"/"+a.Name < b.Kind+"/"+b.Name
	})
	return nil
}

func ValidHTMLPath(loc string) bool {
	return loc != "" && !strings.ContainsAny(loc, "\x00\\:") && !path.IsAbs(loc) && !strings.HasPrefix(path.Clean(loc), "../") && strings.EqualFold(path.Ext(loc), ".html")
}

func ResolveFiles(raw string, files map[string]string) (map[string]string, error) {
	docs, err := decodeYAMLDocuments([]byte(raw))
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	used := map[string]bool{}
	for _, d := range docs {
		if d["kind"] != "resource" {
			continue
		}
		loc, _ := d["path"].(string)
		name, _ := d["name"].(string)
		if strings.TrimSpace(loc) == "" && name != "" {
			loc = "./ui/" + name + ".html"
		}
		file := path.Clean(loc)
		if files[file] == "" {
			file = path.Base(file)
		}
		if data := files[file]; data != "" {
			if used[file] {
				return nil, fmt.Errorf("ambiguous HTML file %q", file)
			}
			out[name] = data
			used[file] = true
		}
	}
	if len(used) != len(files) {
		return nil, errors.New("HTML file does not match any resource path")
	}
	return out, nil
}
