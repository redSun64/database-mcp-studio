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
	"github.com/googleapis/mcp-toolbox/internal/studio/catalog"
	"github.com/googleapis/mcp-toolbox/internal/studio/runtime"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
	"github.com/googleapis/mcp-toolbox/internal/telemetry"
	"github.com/googleapis/mcp-toolbox/internal/util"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

type sseSession struct {
	writer       http.ResponseWriter
	flusher      http.Flusher
	done         chan struct{}
	closeOnce    sync.Once
	eventQueue   chan string
	lastActive   time.Time
	tenantID     string
	endpointSlug string
	actor        string
}

func (s *sseSession) close() {
	if s == nil {
		return
	}
	s.closeOnce.Do(func() { close(s.done) })
}

type sseManager struct {
	mu       sync.Mutex
	sessions map[string]*sseSession
	ttl      time.Duration
}

const (
	defaultSSESessionTTL = 10 * time.Minute
	maxSSESessions       = 1024
	maxStreamSessions    = 4096
)

func newSSEManager(ctx context.Context) *sseManager {
	m := &sseManager{sessions: make(map[string]*sseSession), ttl: defaultSSESessionTTL}
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				m.closeAll()
				return
			case <-ticker.C:
				m.expire(time.Now())
			}
		}
	}()
	return m
}

func (m *sseManager) add(id string, s *sseSession) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sessions == nil {
		m.sessions = make(map[string]*sseSession)
	}
	now := time.Now()
	ttl := m.ttl
	if ttl <= 0 {
		ttl = defaultSSESessionTTL
	}
	if len(m.sessions) >= maxSSESessions {
		for sid, existing := range m.sessions {
			if existing == nil || now.Sub(existing.lastActive) > ttl {
				delete(m.sessions, sid)
				if existing != nil {
					existing.close()
				}
			}
		}
		if len(m.sessions) >= maxSSESessions {
			return false
		}
	}
	s.lastActive = now
	m.sessions[id] = s
	return true
}

func (m *sseManager) get(id string) (*sseSession, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok || s == nil {
		return nil, false
	}
	ttl := m.ttl
	if ttl <= 0 {
		ttl = defaultSSESessionTTL
	}
	now := time.Now()
	if now.Sub(s.lastActive) > ttl {
		delete(m.sessions, id)
		s.close()
		return nil, false
	}
	s.lastActive = now
	return s, true
}

func (m *sseManager) remove(id string) {
	m.mu.Lock()
	s := m.sessions[id]
	delete(m.sessions, id)
	m.mu.Unlock()
	if s != nil {
		s.close()
	}
}

func (m *sseManager) expire(now time.Time) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	ttl := m.ttl
	if ttl <= 0 {
		ttl = defaultSSESessionTTL
	}
	for id, sess := range m.sessions {
		if sess == nil || now.Sub(sess.lastActive) > ttl {
			delete(m.sessions, id)
			if sess != nil {
				sess.close()
			}
		}
	}
}

func (m *sseManager) closeAll() {
	if m == nil {
		return
	}
	m.mu.Lock()
	sessions := m.sessions
	m.sessions = make(map[string]*sseSession)
	m.mu.Unlock()
	for _, sess := range sessions {
		if sess != nil {
			sess.close()
		}
	}
}

func (m *sseManager) closeTenant(tenantID string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	var closing []*sseSession
	for id, sess := range m.sessions {
		if sess != nil && sess.tenantID == tenantID {
			delete(m.sessions, id)
			closing = append(closing, sess)
		}
	}
	m.mu.Unlock()
	for _, sess := range closing {
		sess.close()
	}
}

type streamSession struct {
	tenantID        string
	endpointSlug    string
	actor           string
	protocolVersion string
	expiresAt       time.Time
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
	TrustProxyHeaders     bool
	streamMu              sync.Mutex
	streamSessions        map[string]streamSession
	streamSessionTTL      time.Duration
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
	handler := &MCPHandler{
		Version:               version,
		MaxRequestBytes:       maxBytes,
		EnableDraftSpecs:      enableDraftSpecs,
		DisableExtensionCheck: disableExtCheck,
		Store:                 st,
		RuntimeMgr:            rtMgr,
		Logger:                logger,
		Instrumentation:       inst,
		SSE:                   newSSEManager(ctx),
		streamSessions:        make(map[string]streamSession),
		streamSessionTTL:      defaultSSESessionTTL,
	}
	go handler.streamCleanup(ctx)
	return handler
}

func (h *MCPHandler) streamCleanup(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			h.purgeExpiredStreamSessions(time.Now())
		}
	}
}

func (h *MCPHandler) purgeExpiredStreamSessions(now time.Time) {
	h.streamMu.Lock()
	defer h.streamMu.Unlock()
	for sid, sess := range h.streamSessions {
		if !now.Before(sess.expiresAt) {
			delete(h.streamSessions, sid)
		}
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
		r.Delete("/", h.handleDelete)
	})
	return r
}

func supportsStreamSession(protocolVersion string) bool {
	switch protocolVersion {
	case "2025-03-26", "2025-06-18", "2025-11-25", "2026-07-28":
		return true
	default:
		return false
	}
}

func (h *MCPHandler) handleMethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	render.Status(r, http.StatusMethodNotAllowed)
	render.JSON(w, r, jsonrpc.NewError(nil, jsonrpc.INVALID_REQUEST, "streaming GET is not supported on this endpoint; use POST or /sse", nil))
}

func (h *MCPHandler) streamTTL() time.Duration {
	if h.streamSessionTTL > 0 {
		return h.streamSessionTTL
	}
	return defaultSSESessionTTL
}

func (h *MCPHandler) saveStreamSession(id, tenantID, endpointSlug, actor, protocolVersion string) {
	h.streamMu.Lock()
	defer h.streamMu.Unlock()
	if h.streamSessions == nil {
		h.streamSessions = make(map[string]streamSession)
	}
	now := time.Now()
	for sid, sess := range h.streamSessions {
		if !now.Before(sess.expiresAt) {
			delete(h.streamSessions, sid)
		}
	}
	for len(h.streamSessions) >= maxStreamSessions {
		var oldestID string
		var oldestExp time.Time
		first := true
		for sid, sess := range h.streamSessions {
			if first || sess.expiresAt.Before(oldestExp) {
				first = false
				oldestID = sid
				oldestExp = sess.expiresAt
			}
		}
		if oldestID == "" {
			break
		}
		delete(h.streamSessions, oldestID)
	}
	h.streamSessions[id] = streamSession{
		tenantID: tenantID, endpointSlug: endpointSlug, actor: actor, protocolVersion: protocolVersion,
		expiresAt: now.Add(h.streamTTL()),
	}
}

func (h *MCPHandler) validateStreamSession(id, tenantID, endpointSlug, actor string) (string, bool) {
	h.streamMu.Lock()
	defer h.streamMu.Unlock()
	sess, ok := h.streamSessions[id]
	if !ok {
		return "", false
	}
	if !time.Now().Before(sess.expiresAt) {
		delete(h.streamSessions, id)
		return "", false
	}
	if sess.tenantID != tenantID || sess.endpointSlug != endpointSlug || sess.actor != actor {
		return "", false
	}
	sess.expiresAt = time.Now().Add(h.streamTTL())
	h.streamSessions[id] = sess
	return sess.protocolVersion, true
}

func (h *MCPHandler) streamSessionBelongsToOther(id, tenantID, endpointSlug, actor string) bool {
	h.streamMu.Lock()
	defer h.streamMu.Unlock()
	sess, ok := h.streamSessions[id]
	if !ok || !time.Now().Before(sess.expiresAt) {
		return false
	}
	return sess.tenantID != tenantID || sess.endpointSlug != endpointSlug || sess.actor != actor
}

func (h *MCPHandler) handleDelete(w http.ResponseWriter, r *http.Request) {
	rt, ep, actor, status, authErr := h.authenticateAndAcquire(r)
	if authErr != nil {
		render.Status(r, status)
		render.JSON(w, r, jsonrpc.NewError(nil, jsonrpc.INVALID_REQUEST, authErr.Error(), nil))
		return
	}
	defer rt.Release()
	sid := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
	if sid == "" {
		// Closing an old SSE session by query parameter is also supported, but
		// only when the caller owns that endpoint-bound session.
		if qid := r.URL.Query().Get("sessionId"); qid != "" {
			sess, ok := h.SSE.get(qid)
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if sess.tenantID != rt.WorkspaceID || sess.endpointSlug != ep.Slug || sess.actor != actor {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			h.SSE.remove(qid)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if _, ok := h.validateStreamSession(sid, rt.WorkspaceID, ep.Slug, actor); !ok {
		status := http.StatusNotFound
		if h.streamSessionBelongsToOther(sid, rt.WorkspaceID, ep.Slug, actor) {
			status = http.StatusForbidden
		}
		w.WriteHeader(status)
		return
	}
	h.streamMu.Lock()
	delete(h.streamSessions, sid)
	h.streamMu.Unlock()
	w.WriteHeader(http.StatusOK)
}

// CloseTenantSessions terminates live SSE and Streamable HTTP sessions for a
// disabled workspace.
func (h *MCPHandler) CloseTenantSessions(tenantID string) {
	if h == nil {
		return
	}
	if h.SSE != nil {
		h.SSE.closeTenant(tenantID)
	}
	h.streamMu.Lock()
	for sid, sess := range h.streamSessions {
		if sess.tenantID == tenantID {
			delete(h.streamSessions, sid)
		}
	}
	h.streamMu.Unlock()
}

// CloseAllSessions terminates all client sessions during server shutdown.
func (h *MCPHandler) CloseAllSessions() {
	if h == nil {
		return
	}
	if h.SSE != nil {
		h.SSE.closeAll()
	}
	h.streamMu.Lock()
	h.streamSessions = make(map[string]streamSession)
	h.streamMu.Unlock()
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

	sessionID := uuid.NewString()
	sess := &sseSession{
		writer:       w,
		flusher:      flusher,
		done:         make(chan struct{}),
		eventQueue:   make(chan string, 100),
		tenantID:     rt.WorkspaceID,
		endpointSlug: ep.Slug,
		actor:        actor,
	}
	if !h.SSE.add(sessionID, sess) {
		http.Error(w, "too many active SSE sessions", http.StatusServiceUnavailable)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	defer h.SSE.remove(sessionID)
	defer sess.close()

	proto := "http"
	if r.TLS != nil {
		proto = "https"
	} else if h.TrustProxyHeaders {
		if forwarded := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); forwarded == "http" || forwarded == "https" {
			proto = forwarded
		}
	}
	host := r.Host
	if h.TrustProxyHeaders {
		if forwarded := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); forwarded != "" {
			host = forwarded
		}
	}
	q := r.URL.Query()
	q.Set("sessionId", sessionID)
	msgEndpoint := fmt.Sprintf("%s://%s/mcp/%s/%s?%s", proto, host, rt.TenantSlug, ep.Slug, q.Encode())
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
		case <-sess.done:
			return
		case <-r.Context().Done():
			sess.close()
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
	inboundSessionID := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
	if inboundSessionID != "" {
		sessionProto, ok := h.validateStreamSession(inboundSessionID, rt.WorkspaceID, ep.Slug, actor)
		if !ok {
			status := http.StatusNotFound
			if h.streamSessionBelongsToOther(inboundSessionID, rt.WorkspaceID, ep.Slug, actor) {
				status = http.StatusForbidden
			}
			render.Status(r, status)
			render.JSON(w, r, jsonrpc.NewError(nil, jsonrpc.INVALID_REQUEST, "mcp session not found, expired or not bound to this endpoint", nil))
			return
		}
		protocolVersion = sessionProto
	}
	if sid := r.URL.Query().Get("sessionId"); sid != "" {
		protocolVersion = v20241105.PROTOCOL_VERSION
		var ok bool
		sess, ok = h.SSE.get(sid)
		if !ok {
			render.Status(r, http.StatusBadRequest)
			render.JSON(w, r, jsonrpc.NewError(nil, jsonrpc.INVALID_REQUEST, "sse session not available or expired", nil))
			return
		}
		if sess.tenantID != rt.WorkspaceID || sess.endpointSlug != ep.Slug || sess.actor != actor {
			render.Status(r, http.StatusForbidden)
			render.JSON(w, r, jsonrpc.NewError(nil, jsonrpc.FORBIDDEN, "sse session does not belong to this endpoint or principal", nil))
			return
		}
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

	if supportsStreamSession(negotiatedVer) && procMethod == "initialize" {
		newSessionID := uuid.NewString()
		h.saveStreamSession(newSessionID, rt.WorkspaceID, ep.Slug, actor, negotiatedVer)
		w.Header().Set("Mcp-Session-Id", newSessionID)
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
		if authErr := authorizeRuntimeTool(rt, req.Params.Name); authErr != nil {
			res := jsonrpc.NewError(base.Id, jsonrpc.INVALID_PARAMS, authErr.Error(), nil)
			return "", res, base.Method, req.Params.Name, authErr
		}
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

// authorizeRuntimeTool re-validates product installation/availability, source
// policy and tool semantics at MCP call time so deployment dependency changes
// or unknown operations cannot bypass publication-time checks.
func authorizeRuntimeTool(rt *runtime.TenantRuntime, toolName string) error {
	meta, ok := rt.ToolMeta[toolName]
	if !ok {
		if _, exists := rt.PrimitiveMgr.GetTool(toolName); !exists {
			return fmt.Errorf("tool %q does not exist", toolName)
		}
		return fmt.Errorf("unknown tool operation for %q", toolName)
	}
	if !meta.Semantics.Known {
		return fmt.Errorf("unknown tool operation for %q", toolName)
	}
	if meta.SourceName == "" {
		return nil
	}
	srcMeta, ok := rt.SourceMeta[meta.SourceName]
	if !ok {
		return fmt.Errorf("source %q is not part of the published runtime", meta.SourceName)
	}
	product, ok := catalog.Get(srcMeta.ProductID)
	if !ok {
		return fmt.Errorf("unknown data source product %q", srcMeta.ProductID)
	}
	policy := catalog.ParsePolicy(srcMeta.PolicyJSON)
	return catalog.AuthorizeTool(product, policy, catalog.AdminPermissions("endpoint"), meta.Semantics, true)
}
