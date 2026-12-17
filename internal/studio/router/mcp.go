package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/render"
	"github.com/google/uuid"
	"github.com/googleapis/mcp-toolbox/internal/auth"
	"github.com/googleapis/mcp-toolbox/internal/group"
	"github.com/googleapis/mcp-toolbox/internal/log"
	"github.com/googleapis/mcp-toolbox/internal/server/mcp"
	"github.com/googleapis/mcp-toolbox/internal/server/mcp/jsonrpc"
	mcputil "github.com/googleapis/mcp-toolbox/internal/server/mcp/util"
	v20241105 "github.com/googleapis/mcp-toolbox/internal/server/mcp/v20241105"
	v20250326 "github.com/googleapis/mcp-toolbox/internal/server/mcp/v20250326"
	"github.com/googleapis/mcp-toolbox/internal/studio/runtime"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
	"github.com/googleapis/mcp-toolbox/internal/telemetry"
	"github.com/googleapis/mcp-toolbox/internal/util"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

type sseSession struct {
	writer     http.ResponseWriter
	flusher    http.Flusher
	done       chan struct{}
	eventQueue chan string
	lastActive time.Time
}

type sseManager struct {
	mu       sync.Mutex
	sessions map[string]*sseSession
}

func newSSEManager(ctx context.Context) *sseManager {
	m := &sseManager{sessions: make(map[string]*sseSession)}
	go func() {
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.mu.Lock()
				now := time.Now()
				for id, sess := range m.sessions {
					if now.Sub(sess.lastActive) > 10*time.Minute {
						delete(m.sessions, id)
					}
				}
				m.mu.Unlock()
			}
		}
	}()
	return m
}

func (m *sseManager) add(id string, s *sseSession) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s.lastActive = time.Now()
	m.sessions[id] = s
}

func (m *sseManager) get(id string) (*sseSession, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok || s == nil {
		return nil, false
	}
	s.lastActive = time.Now()
	return s, true
}

func (m *sseManager) remove(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, id)
}

// MCPHandler serves multi-tenant, per-endpoint MCP traffic under /mcp/{tenant}/{endpoint}.
type MCPHandler struct {
	Version               string
	MaxRequestBytes       int64
	EnableDraftSpecs      bool
	DisableExtensionCheck bool
	Store                 *store.Store
	RuntimeMgr            *runtime.TenantRuntimeManager
	Logger                log.Logger
	Instrumentation       *telemetry.Instrumentation
	SSE                   *sseManager
}

// NewMCPHandler constructs an MCPHandler with a background SSE cleanup loop tied to ctx.
func NewMCPHandler(
	ctx context.Context,
	version string,
	maxBytes int64,
	enableDraftSpecs bool,
	disableExtCheck bool,
	st *store.Store,
	rtMgr *runtime.TenantRuntimeManager,
	logger log.Logger,
	inst *telemetry.Instrumentation,
) *MCPHandler {
	if maxBytes <= 0 {
		maxBytes = 10 * 1024 * 1024
	}
	return &MCPHandler{
		Version:               version,
		MaxRequestBytes:       maxBytes,
		EnableDraftSpecs:      enableDraftSpecs,
		DisableExtensionCheck: disableExtCheck,
		Store:                 st,
		RuntimeMgr:            rtMgr,
		Logger:                logger,
		Instrumentation:       inst,
		SSE:                   newSSEManager(ctx),
	}
}

// Router builds the chi router mounted at /mcp.
func (h *MCPHandler) Router() chi.Router {
	r := chi.NewRouter()
	r.Use(middleware.StripSlashes)

	r.Route("/{tenant}/{endpoint}", func(r chi.Router) {
		r.Get("/sse", h.handleSSE)
		r.Get("/", h.handleMethodNotAllowed)
		r.Post("/", h.handlePost)
		r.Delete("/", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
	})
	return r
}

func (h *MCPHandler) handleMethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	render.Status(r, http.StatusMethodNotAllowed)
	render.JSON(w, r, jsonrpc.NewError(nil, jsonrpc.INVALID_REQUEST, "streaming GET is not supported on this endpoint; use POST or /sse", nil))
}

func (h *MCPHandler) authenticateAndAcquire(r *http.Request) (*runtime.TenantRuntime, runtime.EndpointRuntime, string, int, error) {
	workspaceSlug := chi.URLParam(r, "tenant")
	endpointSlug := chi.URLParam(r, "endpoint")

	ws, err := h.Store.GetTenantBySlug(r.Context(), workspaceSlug)
	if err != nil {
		return nil, runtime.EndpointRuntime{}, "", http.StatusNotFound, fmt.Errorf("workspace %q not found", workspaceSlug)
	}
	if ws.Status != store.TenantStatusActive {
		return nil, runtime.EndpointRuntime{}, "", http.StatusForbidden, fmt.Errorf("workspace %q is disabled", workspaceSlug)
	}
	rt, ok := h.RuntimeMgr.Acquire(ws.ID)
	if !ok || rt.WorkspaceID != ws.ID {
		return nil, runtime.EndpointRuntime{}, "", http.StatusNotFound, fmt.Errorf("workspace %q has no active published runtime", workspaceSlug)
	}

	ep, ok := rt.Endpoints[endpointSlug]
	if !ok {
		rt.Release()
		return nil, runtime.EndpointRuntime{}, "", http.StatusNotFound, fmt.Errorf("endpoint %q not found in workspace %q", endpointSlug, workspaceSlug)
	}

	actor := "anonymous"
	if ep.AuthMode == store.EndpointAuthToken {
		rawToken := extractBearerOrAPIKey(r.Header)
		if rawToken == "" {
			rt.Release()
			return nil, runtime.EndpointRuntime{}, "", http.StatusUnauthorized, errors.New("missing bearer token")
		}
		tok, valid, err := h.Store.ValidateEndpointToken(r.Context(), ws.ID, ep.ID, rawToken)
		if err != nil {
			rt.Release()
			return nil, runtime.EndpointRuntime{}, "", http.StatusInternalServerError, fmt.Errorf("validate token: %w", err)
		}
		if !valid {
			rt.Release()
			return nil, runtime.EndpointRuntime{}, "", http.StatusUnauthorized, errors.New("invalid or revoked endpoint token")
		}
		actor = "token:" + tok.TokenPrefix
	}

	return rt, ep, actor, http.StatusOK, nil
}

func (h *MCPHandler) handleSSE(w http.ResponseWriter, r *http.Request) {
	rt, ep, actor, status, authErr := h.authenticateAndAcquire(r)
	if authErr != nil {
		if status == http.StatusUnauthorized {
			w.Header().Set("WWW-Authenticate", `Bearer realm="toolbox-studio"`)
		}
		render.Status(r, status)
		render.JSON(w, r, jsonrpc.NewError(nil, jsonrpc.UNAUTHORIZED, authErr.Error(), nil))
		return
	}
	// Release immediately; SSE stays open and POST messages re-acquire the latest runtime.
	rt.Release()

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	sessionID := uuid.NewString()
	sess := &sseSession{
		writer:     w,
		flusher:    flusher,
		done:       make(chan struct{}),
		eventQueue: make(chan string, 100),
	}
	h.SSE.add(sessionID, sess)
	defer h.SSE.remove(sessionID)

	proto := r.Header.Get("X-Forwarded-Proto")
	if proto == "" {
		if r.TLS == nil {
			proto = "http"
		} else {
			proto = "https"
		}
	}
	q := r.URL.Query()
	q.Set("sessionId", sessionID)
	msgEndpoint := fmt.Sprintf("%s://%s/mcp/%s/%s?%s", proto, r.Host, rt.TenantSlug, ep.Slug, q.Encode())
	_, _ = fmt.Fprintf(w, "event: endpoint\ndata: %s\n\n", msgEndpoint)
	flusher.Flush()

	_ = h.Store.AppendAuditLog(r.Context(), store.AuditLog{
		TenantID:     rt.TenantID,
		EndpointSlug: ep.Slug,
		Actor:        actor,
		Action:       "mcp.sse.connect",
		TargetType:   "endpoint",
		TargetID:     ep.ID,
		Status:       "ok",
	})

	for {
		select {
		case evt := <-sess.eventQueue:
			_, _ = fmt.Fprint(w, evt)
			flusher.Flush()
		case <-r.Context().Done():
			close(sess.done)
			return
		}
	}
}

func (h *MCPHandler) handlePost(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	w.Header().Set("Content-Type", "application/json")

	rt, ep, actor, status, authErr := h.authenticateAndAcquire(r)
	if authErr != nil {
		if status == http.StatusUnauthorized {
			w.Header().Set("WWW-Authenticate", `Bearer realm="toolbox-studio"`)
		}
		rpcCode := jsonrpc.INVALID_REQUEST
		if status == http.StatusUnauthorized {
			rpcCode = jsonrpc.UNAUTHORIZED
		}
		render.Status(r, status)
		render.JSON(w, r, jsonrpc.NewError(nil, rpcCode, authErr.Error(), nil))
		return
	}
	defer rt.Release()

	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if ct != "" && !strings.Contains(ct, "application/json") {
		render.Status(r, http.StatusUnsupportedMediaType)
		render.JSON(w, r, jsonrpc.NewError(nil, jsonrpc.INVALID_REQUEST, "Content-Type must be application/json", nil))
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, h.MaxRequestBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, jsonrpc.NewError(nil, jsonrpc.PARSE_ERROR, err.Error(), nil))
		return
	}

	ctx := r.Context()
	ctx = util.WithLogger(ctx, h.Logger)
	ctx = util.WithInstrumentation(ctx, h.Instrumentation)
	ctx = util.WithToolboxVersionKey(ctx, h.Version)
	ctx = util.WithEnableDraftSpecs(ctx, h.EnableDraftSpecs)
	ctx = util.WithDisableExtensionCheck(ctx, h.DisableExtensionCheck)
	ctx = util.WithUserAgent(ctx, h.Version)
	ctx = util.WithRequestHeader(ctx, r.Header)

	if urlParams := extractURLParams(r); len(urlParams) > 0 {
		ctx = util.WithUrlParams(ctx, urlParams)
	}

	protocolVersion := ""
	var sess *sseSession
	if sid := r.URL.Query().Get("sessionId"); sid != "" {
		protocolVersion = v20241105.PROTOCOL_VERSION
		var ok bool
		sess, ok = h.SSE.get(sid)
		if !ok {
			render.Status(r, http.StatusBadRequest)
			render.JSON(w, r, jsonrpc.NewError(nil, jsonrpc.INVALID_REQUEST, "sse session not available", nil))
			return
		}
	}
	if r.Header.Get("Mcp-Session-Id") != "" {
		protocolVersion = v20250326.PROTOCOL_VERSION
	}
	if hv := r.Header.Get("Mcp-Protocol-Version"); hv != "" {
		protocolVersion = hv
	}

	ctx, span := h.Instrumentation.Tracer.Start(ctx, "toolbox/studio/mcp",
		trace.WithSpanKind(trace.SpanKindServer),
		trace.WithAttributes(
			attribute.String("tenant.slug", rt.TenantSlug),
			attribute.String("endpoint.slug", ep.Slug),
		),
	)
	defer span.End()

	netVer := fmt.Sprintf("%d.%d", r.ProtoMajor, r.ProtoMinor)
	ctx = util.WithGenAIMetricAttrs(ctx, &util.GenAIMetricAttrs{
		NetworkProtocolName:    "http",
		NetworkProtocolVersion: netVer,
	})

	negotiatedVer, res, procMethod, targetName, procErr := h.processMessage(ctx, body, rt, ep, protocolVersion, r.Header)
	if procErr != nil {
		span.SetStatus(codes.Error, procErr.Error())
	}

	if procMethod == "tools/call" || procMethod == "resources/read" {
		logStatus := "ok"
		if procErr != nil {
			logStatus = "error"
		}
		_ = h.Store.AppendAuditLog(context.Background(), store.AuditLog{
			TenantID:     rt.TenantID,
			EndpointSlug: ep.Slug,
			Actor:        actor,
			Action:       "mcp." + procMethod,
			TargetType:   procMethod,
			TargetID:     targetName,
			Status:       logStatus,
			DurationMs:   time.Since(start).Milliseconds(),
		})
	}

	if res == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	if negotiatedVer == v20250326.PROTOCOL_VERSION {
		w.Header().Set("Mcp-Session-Id", uuid.NewString())
	}

	if sess != nil {
		if eventData, err := json.Marshal(res); err == nil {
			select {
			case sess.eventQueue <- fmt.Sprintf("event: message\ndata: %s\n\n", eventData):
			case <-sess.done:
			default:
			}
		}
	}

	if rpcErr, ok := res.(jsonrpc.JSONRPCError); ok {
		mapJSONRPCStatus(w, r, rpcErr, procErr)
	}
	render.JSON(w, r, res)
}

func (h *MCPHandler) processMessage(
	ctx context.Context,
	body []byte,
	rt *runtime.TenantRuntime,
	ep runtime.EndpointRuntime,
	protocolVersion string,
	header http.Header,
) (string, any, string, string, error) {
	var base jsonrpc.BaseMessage
	if err := util.DecodeJSON(bytes.NewBuffer(body), &base); err != nil {
		var batch []any
		if json.Unmarshal(body, &batch) == nil {
			bErr := errors.New("not supporting batch requests")
			return "", jsonrpc.NewError(nil, jsonrpc.INVALID_REQUEST, bErr.Error(), nil), "", "", bErr
		}
		return "", jsonrpc.NewError(nil, jsonrpc.PARSE_ERROR, err.Error(), nil), "", "", err
	}

	if base.Method == "" {
		err := errors.New("method not found")
		return "", jsonrpc.NewError(base.Id, jsonrpc.METHOD_NOT_FOUND, err.Error(), nil), "", "", err
	}
	if base.Jsonrpc != jsonrpc.JSONRPC_VERSION {
		err := errors.New("invalid json-rpc version")
		return "", jsonrpc.NewError(base.Id, jsonrpc.INVALID_REQUEST, err.Error(), nil), base.Method, "", err
	}

	if base.Id == nil {
		err := mcp.NotificationHandler(ctx, body)
		return "", nil, base.Method, "", err
	}

	switch base.Method {
	case "initialize":
		var initReq struct {
			Params struct {
				ProtocolVersion string `json:"protocolVersion"`
			} `json:"params,omitempty"`
		}
		if err := json.Unmarshal(body, &initReq); err != nil {
			pErr := errors.New("fail to parse protocolVersion from initialize request")
			return "", jsonrpc.NewError(base.Id, jsonrpc.INVALID_REQUEST, pErr.Error(), nil), base.Method, "", pErr
		}
		ver := mcputil.GetLatestSupportedVersion(h.EnableDraftSpecs)
		if slices.Contains(mcputil.GetSupportedVersions(h.EnableDraftSpecs), initReq.Params.ProtocolVersion) {
			ver = initReq.Params.ProtocolVersion
		}
		res, err := mcp.ProcessMethod(ctx, ver, base.Id, base.Method, group.Group{}, nil, body, nil)
		return ver, res, base.Method, "", err

	case "resources/read":
		var req struct {
			Params struct {
				URI string `json:"uri"`
			} `json:"params"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			return "", jsonrpc.NewError(base.Id, jsonrpc.INVALID_REQUEST, err.Error(), nil), base.Method, "", err
		}
		uri := req.Params.URI
		if !isResourceAllowedForEndpoint(rt, ep, uri) {
			err := fmt.Errorf("resource %q is not accessible from endpoint %q", uri, ep.Slug)
			return "", jsonrpc.NewError(base.Id, jsonrpc.RESOURCE_NOT_FOUND, err.Error(), nil), base.Method, uri, err
		}
		res, err := mcp.ProcessMethod(ctx, protocolVersion, base.Id, base.Method, ep.Group, rt.PrimitiveMgr, body, header)
		return "", res, base.Method, uri, err

	case "groups/list", "groups/get":
		// Prevent a client connected to one endpoint from enumerating or reading sibling endpoints.
		err := fmt.Errorf("method %q is disabled on scoped studio endpoints", base.Method)
		return "", jsonrpc.NewError(base.Id, jsonrpc.METHOD_NOT_FOUND, err.Error(), nil), base.Method, "", err

	case "tools/call":
		var req struct {
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		_ = json.Unmarshal(body, &req)
		res, err := mcp.ProcessMethod(ctx, protocolVersion, base.Id, base.Method, ep.Group, rt.PrimitiveMgr, body, header)
		return "", res, base.Method, req.Params.Name, err

	default:
		res, err := mcp.ProcessMethod(ctx, protocolVersion, base.Id, base.Method, ep.Group, rt.PrimitiveMgr, body, header)
		return "", res, base.Method, "", err
	}
}

func isResourceAllowedForEndpoint(rt *runtime.TenantRuntime, ep runtime.EndpointRuntime, uri string) bool {
	if ep.AllowsUIResource(uri) {
		return true
	}
	for _, name := range ep.Group.ResourceNames {
		if res, ok := rt.PrimitiveMgr.GetResource(name); ok && res.GetURI() == uri {
			return true
		}
	}
	return false
}

func extractBearerOrAPIKey(h http.Header) string {
	authHeader := strings.TrimSpace(h.Get("Authorization"))
	if len(authHeader) > 7 && strings.EqualFold(authHeader[:7], "Bearer ") {
		return strings.TrimSpace(authHeader[7:])
	}
	if apiKey := strings.TrimSpace(h.Get("X-API-Key")); apiKey != "" {
		return apiKey
	}
	return ""
}

func extractURLParams(r *http.Request) map[string]string {
	q := r.URL.Query()
	out := make(map[string]string)
	for k, v := range q {
		if k == "sessionId" || len(v) == 0 {
			continue
		}
		out[k] = v[0]
	}
	return out
}

func mapJSONRPCStatus(w http.ResponseWriter, r *http.Request, rpcErr jsonrpc.JSONRPCError, procErr error) {
	switch rpcErr.Error.Code {
	case jsonrpc.INTERNAL_ERROR:
		render.Status(r, http.StatusInternalServerError)
	case jsonrpc.METHOD_NOT_FOUND:
		render.Status(r, http.StatusNotFound)
	case jsonrpc.RESOURCE_NOT_FOUND:
		render.Status(r, http.StatusNotFound)
	case jsonrpc.HEADER_MISMATCH, jsonrpc.UNSUPPORTED_PROTOCOL_VERSION:
		render.Status(r, http.StatusBadRequest)
	case jsonrpc.UNAUTHORIZED:
		render.Status(r, http.StatusUnauthorized)
	case jsonrpc.FORBIDDEN:
		render.Status(r, http.StatusForbidden)
	case jsonrpc.INVALID_REQUEST:
		var csErr *util.ClientServerError
		if errors.As(procErr, &csErr) {
			render.Status(r, csErr.Code)
			return
		}
		var mcpErr *auth.MCPAuthError
		if errors.As(procErr, &mcpErr) {
			render.Status(r, mcpErr.Code)
		}
	}
}
