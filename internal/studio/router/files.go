package router

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/googleapis/mcp-toolbox/internal/studio/config"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
)

const maxHTML = 2 << 20

type uploadTicket struct {
	expires                                     time.Time
	keyID, tenantID, slug, name, revision, yaml string
}
type uploadTickets struct {
	sync.Mutex
	active map[string]uploadTicket
}

func (u *uploadTickets) prepare(s store.TenantSnapshot, key store.AgentKey, name, loc, rev string) (object, error) {
	if !draftName.MatchString(name) || !config.ValidHTMLPath(loc) {
		return nil, errors.New("expected resource name and relative HTML path")
	}
	data, _ := json.Marshal(object{"kind": "resource", "name": name, "ui": true, "type": "file", "path": loc})
	for _, a := range s.Apps {
		if a.Name == name {
			if !a.Enabled || a.Type != "html" || config.FilePath(a) != loc {
				return nil, errors.New("resource type or path mismatch")
			}
			d, err := config.ReadDraft(s, true, "resource", name)
			if err != nil {
				return nil, err
			}
			data = []byte(d.YAML)
		}
	}
	raw, _, digest, err := store.GenerateToken()
	if err != nil {
		return nil, err
	}
	u.Lock()
	defer u.Unlock()
	if u.active == nil {
		u.active = map[string]uploadTicket{}
	}
	for k, v := range u.active {
		if time.Now().After(v.expires) {
			delete(u.active, k)
		}
	}
	if len(u.active) >= 256 {
		return nil, errors.New("too many outstanding uploads")
	}
	u.active[digest] = uploadTicket{time.Now().Add(5 * time.Minute), key.ID, s.Tenant.ID, s.Tenant.Slug, name, rev, string(data)}
	return object{"method": "PUT", "path": "/management/uploads/" + s.Tenant.Slug, "bearer": raw, "maxBytes": maxHTML}, nil
}
func (h *APIHandler) receiveUpload(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	if r.Header.Get("Origin") != "" || !strings.HasPrefix(auth, "Bearer ") {
		w.WriteHeader(403)
		return
	}
	digest := store.HashToken(strings.TrimPrefix(auth, "Bearer "))
	h.uploads.Lock()
	ticket, ok := h.uploads.active[digest]
	delete(h.uploads.active, digest)
	h.uploads.Unlock()
	if !ok || ticket.slug != chi.URLParam(r, "tenant") || time.Now().After(ticket.expires) {
		w.WriteHeader(401)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxHTML))
	if err != nil || !utf8.Valid(data) || len(bytes.TrimSpace(data)) == 0 {
		writeError(w, r, 400, "expected nonempty UTF-8 HTML up to 2 MiB")
		return
	}
	ws, err := h.Store.GetTenantByID(r.Context(), ticket.tenantID)
	if err != nil || ws.Status != store.TenantStatusActive {
		w.WriteHeader(403)
		return
	}
	keys, err := h.Store.AgentKeys(r.Context(), ticket.tenantID)
	if err == nil {
		for _, k := range keys {
			if k.ID == ticket.keyID {
				edit := config.Edit{BaseRevision: ticket.revision, YAML: ticket.yaml, Files: map[string]string{ticket.name: string(data)}, Actor: "agent:" + k.ID, Agent: true}
				result, err := config.ApplyDraft(r.Context(), h.Store, h.Cipher, ticket.tenantID, edit, false)
				respondDraft(w, r, result, err)
				return
			}
		}
	}
	w.WriteHeader(403)
}

func serveArchive(w http.ResponseWriter, r *http.Request, s store.TenantSnapshot) {
	yaml, err := config.ExportTenantYAML(s)
	if err != nil {
		writeError(w, r, 400, err.Error())
		return
	}
	files := map[string]string{"tools.yaml": string(yaml)}
	for _, a := range s.Apps {
		if !a.Enabled {
			continue
		}
		loc := path.Clean(config.FilePath(a))
		if !config.ValidHTMLPath(loc) || files[loc] != "" || a.Type != "html" || a.Content == "" {
			writeError(w, r, 400, "missing or conflicting HTML file: "+a.Name)
			return
		}
		files[loc] = a.Content
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=workspace.zip")
	zw := zip.NewWriter(w)
	defer zw.Close()
	for name, data := range files {
		f, err := zw.Create(name)
		if err != nil {
			return
		}
		if _, err = io.WriteString(f, data); err != nil {
			return
		}
	}
}

func readBundle(w http.ResponseWriter, r *http.Request, e *config.Edit) error {
	r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		return err
	}
	defer r.MultipartForm.RemoveAll()
	e.BaseRevision = r.FormValue("baseRevision")
	e.Mode = r.FormValue("mode")
	e.ConfirmDelete = r.FormValue("confirmDelete") == "true"
	e.YAML = r.FormValue("yaml")
	files := map[string]string{}
	left := 16 << 20
	add := func(name string, reader io.Reader) error {
		b, err := io.ReadAll(io.LimitReader(reader, int64(left+1)))
		left -= len(b)
		if err != nil || left < 0 || !utf8.Valid(b) || len(bytes.TrimSpace(b)) == 0 {
			return errors.New("invalid UTF-8 or oversized bundle")
		}
		if name == "tools.yaml" {
			if e.YAML != "" {
				return errors.New("duplicate tools.yaml")
			}
			e.YAML = string(b)
			return nil
		}
		if !config.ValidHTMLPath(name) || len(b) > maxHTML || files[path.Clean(name)] != "" {
			return errors.New("invalid or duplicate HTML file")
		}
		files[path.Clean(name)] = string(b)
		return nil
	}
	for _, header := range r.MultipartForm.File["files"] {
		f, err := header.Open()
		if err != nil {
			return err
		}
		defer f.Close()
		if !strings.HasSuffix(strings.ToLower(header.Filename), ".zip") {
			if err := add(header.Filename, f); err != nil {
				return err
			}
			continue
		}
		z, err := zip.NewReader(f, header.Size)
		if err != nil {
			return err
		}
		if len(z.File) > 128 {
			return errors.New("too many archive entries")
		}
		for _, entry := range z.File {
			if entry.FileInfo().IsDir() {
				continue
			}
			rc, err := entry.Open()
			if err != nil {
				return err
			}
			err = add(entry.Name, rc)
			rc.Close()
			if err != nil {
				return err
			}
		}
	}
	if edited := r.MultipartForm.Value["editedYaml"]; len(edited) > 0 {
		if len(edited) != 1 || strings.TrimSpace(edited[0]) == "" || len(edited[0]) > 16<<20 {
			return errors.New("invalid edited YAML")
		}
		e.YAML = edited[0]
	}
	var err error
	e.Files, err = config.ResolveFiles(e.YAML, files)
	return err
}
