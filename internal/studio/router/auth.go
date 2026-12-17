package router

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
)

const (
	sessionCookieName = "studio_session"
	csrfCookieName    = "studio_csrf"
	csrfHeaderName    = "X-CSRF-Token"
	principalKey      = "studio.auth.principal"
)

// Principal is the authenticated identity for one Studio API request.
type Principal struct {
	Kind        string // admin, legacy_admin, workspace_key
	User        store.User
	SessionID   string
	APIKey      store.WorkspaceAPIKey
	WorkspaceID string
	Actor       string
}

func principalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey).(Principal)
	return p, ok
}

func actorFromContext(ctx context.Context) string {
	if p, ok := principalFromContext(ctx); ok {
		return p.Actor
	}
	return ""
}

// LoginLimiter enforces per-IP/username login throttling in memory.
type LoginLimiter struct {
	mu       sync.Mutex
	attempts map[string]*loginAttempt
}

type loginAttempt struct {
	failures int
	resetAt  time.Time
}

func NewLoginLimiter() *LoginLimiter {
	return &LoginLimiter{attempts: make(map[string]*loginAttempt)}
}

func (l *LoginLimiter) RetryAfter(key string, now time.Time) time.Duration {
	return l.RetryAfterLimit(key, 5, now)
}

func (l *LoginLimiter) RetryAfterLimit(key string, limit int, now time.Time) time.Duration {
	if l == nil {
		return 0
	}
	if limit <= 0 {
		limit = 5
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.attempts[key]
	if !ok {
		return 0
	}
	if now.After(a.resetAt) {
		delete(l.attempts, key)
		return 0
	}
	if a.failures >= limit {
		return a.resetAt.Sub(now)
	}
	return 0
}

func (l *LoginLimiter) RecordFailure(key string, now time.Time) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.attempts[key]
	if !ok || now.After(a.resetAt) {
		a = &loginAttempt{resetAt: now.Add(10 * time.Minute)}
		l.attempts[key] = a
	}
	a.failures++
	l.pruneLocked(now)
}

// pruneLocked bounds memory used by the in-memory limiter. Expired entries are
// removed first; if an attacker floods unique keys, the soonest-expiring
// entries are evicted to keep the map bounded.
func (l *LoginLimiter) pruneLocked(now time.Time) {
	const maxEntries = 4096
	if len(l.attempts) <= maxEntries {
		return
	}
	for key, attempt := range l.attempts {
		if now.After(attempt.resetAt) {
			delete(l.attempts, key)
		}
	}
	for len(l.attempts) > maxEntries {
		var oldestKey string
		var oldest time.Time
		first := true
		for key, attempt := range l.attempts {
			if first || attempt.resetAt.Before(oldest) {
				first = false
				oldest = attempt.resetAt
				oldestKey = key
			}
		}
		if oldestKey == "" {
			break
		}
		delete(l.attempts, oldestKey)
	}
}

func (l *LoginLimiter) Reset(key string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	delete(l.attempts, key)
	l.mu.Unlock()
}

func requestIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func isInternalProxyIP(ip net.IP) bool {
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
}

func (h *APIHandler) clientIP(r *http.Request) string {
	if h != nil && h.TrustProxyHeaders {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			var fallback string
			for i := len(parts) - 1; i >= 0; i-- {
				candidate := strings.TrimSpace(parts[i])
				ip := net.ParseIP(candidate)
				if ip == nil {
					continue
				}
				if fallback == "" {
					fallback = ip.String()
				}
				if !isInternalProxyIP(ip) {
					return ip.String()
				}
			}
			if fallback != "" {
				return fallback
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			if ip := net.ParseIP(xri); ip != nil {
				return ip.String()
			}
		}
	}
	return requestIP(r)
}

func (h *APIHandler) isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return h.TrustProxyHeaders && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func normalizeOrigin(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false
	}
	return strings.ToLower(u.Scheme + "://" + u.Host), true
}

func (h *APIHandler) originAllowed(r *http.Request, origin string) bool {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return true
	}
	normalized, ok := normalizeOrigin(origin)
	if !ok {
		return false
	}
	for _, allowed := range h.TrustedOrigins {
		if a, ok := normalizeOrigin(allowed); ok && a == normalized {
			return true
		}
	}
	// Same-origin browser requests. Origin cannot be forged by a cross-site page.
	scheme := "http"
	if h.isHTTPS(r) {
		scheme = "https"
	}
	if r.Host != "" {
		if same, ok := normalizeOrigin(scheme + "://" + r.Host); ok && same == normalized {
			return true
		}
	}
	return false
}

func cookieValue(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(c.Value)
}

func (h *APIHandler) setAuthCookies(w http.ResponseWriter, r *http.Request, sessionToken, csrfToken string, expires time.Time) {
	secure := h.isHTTPS(r)
	maxAge := int(time.Until(expires).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sessionToken,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		Expires:  expires,
		MaxAge:   maxAge,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookieName,
		Value:    csrfToken,
		Path:     "/",
		HttpOnly: false,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		Expires:  expires,
		MaxAge:   maxAge,
	})
}

func (h *APIHandler) clearAuthCookies(w http.ResponseWriter, r *http.Request) {
	secure := h.isHTTPS(r)
	for _, name := range []string{sessionCookieName, csrfCookieName} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			Expires:  time.Unix(0, 0),
			HttpOnly: name == sessionCookieName,
			Secure:   secure,
			SameSite: http.SameSiteLaxMode,
		})
	}
}

func randomCSRFToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// authMiddleware authenticates every Studio management API request.
// It accepts a browser session cookie, a scoped workspace API key, or an explicitly configured
// deprecated legacy admin bearer token. Anonymous requests are never allowed.
func (h *APIHandler) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.LoginLimiter == nil {
			h.LoginLimiter = NewLoginLimiter()
		}
		rawBearer := extractBearerOrAPIKey(r.Header)
		if rawBearer != "" {
			if h.AdminToken != "" && subtle.ConstantTimeCompare([]byte(rawBearer), []byte(h.AdminToken)) == 1 {
				ctx := context.WithValue(r.Context(), principalKey, Principal{Kind: "legacy_admin", Actor: "legacy-admin"})
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
			if strings.HasPrefix(rawBearer, "wak_") {
				key, err := h.Store.AuthenticateWorkspaceAPIKey(r.Context(), rawBearer)
				if err != nil {
					writeError(w, r, http.StatusUnauthorized, "invalid or expired workspace API key")
					return
				}
				ws, err := h.Store.GetTenantByID(r.Context(), key.WorkspaceID)
				if err != nil || ws.Status != store.TenantStatusActive {
					writeError(w, r, http.StatusUnauthorized, "workspace is disabled or unavailable")
					return
				}
				ctx := context.WithValue(r.Context(), principalKey, Principal{
					Kind: "workspace_key", APIKey: key, WorkspaceID: key.WorkspaceID, Actor: "api-key:" + key.TokenPrefix,
				})
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
			writeError(w, r, http.StatusUnauthorized, "unauthorized studio request")
			return
		}

		rawSession := cookieValue(r, sessionCookieName)
		if rawSession == "" {
			writeError(w, r, http.StatusUnauthorized, "authentication required")
			return
		}
		now := time.Now().UTC()
		sess, user, err := h.Store.ValidateSession(r.Context(), store.HashToken(rawSession), now, h.SessionIdle)
		if err != nil {
			h.clearAuthCookies(w, r)
			writeError(w, r, http.StatusUnauthorized, "authentication required")
			return
		}
		if isWriteMethod(r.Method) {
			if !h.originAllowed(r, r.Header.Get("Origin")) {
				writeError(w, r, http.StatusForbidden, "untrusted origin")
				return
			}
			csrfCookie := cookieValue(r, csrfCookieName)
			csrfHeader := strings.TrimSpace(r.Header.Get(csrfHeaderName))
			if csrfCookie == "" || csrfHeader == "" || subtle.ConstantTimeCompare([]byte(csrfCookie), []byte(csrfHeader)) != 1 {
				writeError(w, r, http.StatusForbidden, "invalid or missing CSRF token")
				return
			}
		}
		ctx := context.WithValue(r.Context(), principalKey, Principal{
			Kind: "admin", User: user, SessionID: sess.ID, Actor: user.Username,
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func isWriteMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	default:
		return true
	}
}

func requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := principalFromContext(r.Context())
		if !ok || (p.Kind != "admin" && p.Kind != "legacy_admin") {
			writeError(w, r, http.StatusForbidden, "super admin authentication required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *APIHandler) workspaceAccessMiddleware(param string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			slug := chi.URLParam(r, param)
			ws, err := h.Store.GetTenantBySlug(r.Context(), slug)
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					writeError(w, r, http.StatusNotFound, "workspace not found")
					return
				}
				writeError(w, r, http.StatusInternalServerError, err.Error())
				return
			}
			p, _ := principalFromContext(r.Context())
			if p.Kind == "workspace_key" {
				if p.WorkspaceID != ws.ID {
					writeError(w, r, http.StatusForbidden, "API key does not belong to this workspace")
					return
				}
				if ws.Status != store.TenantStatusActive {
					writeError(w, r, http.StatusForbidden, "workspace is disabled")
					return
				}
				scope, ok := workspaceKeyScope(r)
				if !ok || !p.APIKey.HasScope(scope) {
					writeError(w, r, http.StatusForbidden, "API key scope does not allow this operation")
					return
				}
			} else if isWriteMethod(r.Method) && ws.Status != store.TenantStatusActive && !strings.HasSuffix(strings.TrimSuffix(r.URL.Path, "/"), "/enable") {
				writeError(w, r, http.StatusForbidden, "workspace is disabled")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// workspaceKeyScope maps REST operations allowed for a Coding Agent API key to scopes.
// This is an explicit allowlist: unknown routes, methods and administrative
// endpoints are denied by default. GET requests never inherit workspace:read.
func workspaceKeyScope(r *http.Request) (string, bool) {
	suffix, ok := workspaceRouteSuffix(r)
	if !ok {
		return "", false
	}
	preview := strings.EqualFold(r.URL.Query().Get("preview"), "true")
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		switch suffix {
		case "", "/", "/sources", "/tools", "/apps", "/endpoints":
			return store.ScopeWorkspaceRead, true
		case "/draft", "/export-yaml":
			return store.ScopeDraftRead, true
		}
		if workspaceSchemaPath.MatchString(suffix) {
			return store.ScopeSchemaRead, true
		}
		return "", false
	case http.MethodPost:
		switch suffix {
		case "/tools/debug":
			return store.ScopeToolDebug, true
		case "/draft":
			if preview {
				return store.ScopeDraftPreview, true
			}
			return store.ScopeDraftWrite, true
		}
		return "", false
	default:
		return "", false
	}
}

var workspaceSchemaPath = regexp.MustCompile(`^/sources/[^/]+/schema$`)

func workspaceRouteSuffix(r *http.Request) (string, bool) {
	slugParam, slug := "workspace", chi.URLParam(r, "workspace")
	if slug == "" {
		slugParam, slug = "tenant", chi.URLParam(r, "tenant")
	}
	if slug == "" {
		return "", false
	}
	marker := "/" + slugParam + "s/" + slug
	idx := strings.Index(r.URL.Path, marker)
	if idx < 0 {
		return "", false
	}
	return strings.TrimSuffix(r.URL.Path[idx+len(marker):], "/"), true
}

func publicUser(u store.User) object {
	return object{
		"id": u.ID, "username": u.Username, "role": u.Role, "enabled": u.Enabled,
		"mustChangePassword": u.MustChangePassword, "lastLoginAt": u.LastLoginAt,
		"createdAt": u.CreatedAt,
	}
}

func (h *APIHandler) login(w http.ResponseWriter, r *http.Request) {
	if !h.originAllowed(r, r.Header.Get("Origin")) {
		writeError(w, r, http.StatusForbidden, "untrusted origin")
		return
	}
	if h.LoginLimiter == nil {
		h.LoginLimiter = NewLoginLimiter()
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid login request")
		return
	}
	now := time.Now().UTC()
	usernameKey := strings.ToLower(strings.TrimSpace(req.Username))
	ip := h.clientIP(r)
	pairKey := "pair|" + ip + "|" + usernameKey
	accountKey := "account|" + usernameKey
	ipKey := "ip|" + ip
	limiterKeys := []string{pairKey, accountKey, ipKey}
	for _, check := range []struct {
		key   string
		limit int
	}{
		{key: pairKey, limit: 5},
		{key: accountKey, limit: 20},
		{key: ipKey, limit: 20},
	} {
		if retry := h.LoginLimiter.RetryAfterLimit(check.key, check.limit, now); retry > 0 {
			w.Header().Set("Retry-After", strconvSeconds(retry))
			writeError(w, r, http.StatusTooManyRequests, "too many login attempts; try again later")
			return
		}
	}
	user, err := h.Store.AuthenticateAdmin(r.Context(), req.Username, req.Password)
	if err != nil {
		if errors.Is(err, store.ErrInvalidCredentials) {
			for _, key := range limiterKeys {
				h.LoginLimiter.RecordFailure(key, now)
			}
			writeError(w, r, http.StatusUnauthorized, "invalid username or password")
			return
		}
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	for _, key := range limiterKeys {
		h.LoginLimiter.Reset(key)
	}
	// Rotate any pre-existing browser session on successful login.
	if old := cookieValue(r, sessionCookieName); old != "" {
		_ = h.Store.RevokeSessionByTokenHash(r.Context(), store.HashToken(old))
	}
	rawToken, tokenHash, err := store.GenerateSessionToken()
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	ttl := h.SessionTTL
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	expires := now.Add(ttl)
	sess, err := h.Store.CreateSession(r.Context(), user.ID, tokenHash, expires)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	csrf, err := randomCSRFToken()
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	h.setAuthCookies(w, r, rawToken, csrf, expires)
	h.audit(r, store.AuditLog{ActorUserID: user.ID, Actor: user.Username, Action: "auth.login", TargetType: "session", TargetID: sess.ID, Status: "ok"})
	render.JSON(w, r, object{"user": publicUser(user), "csrfToken": csrf, "expiresAt": expires})
}

func strconvSeconds(d time.Duration) string {
	sec := int(d.Seconds())
	if sec < 1 {
		sec = 1
	}
	return strconv.Itoa(sec)
}

func (h *APIHandler) audit(r *http.Request, entry store.AuditLog) {
	if h.Store == nil {
		return
	}
	entry.RequestIP = h.clientIP(r)
	entry.UserAgent = r.UserAgent()
	if p, ok := principalFromContext(r.Context()); ok {
		if p.Kind == "admin" && entry.ActorUserID == "" {
			entry.ActorUserID = p.User.ID
			if entry.Actor == "" {
				entry.Actor = p.User.Username
			}
		}
		if entry.Actor == "" && p.Actor != "" {
			entry.Actor = p.Actor
		}
	}
	_ = h.Store.AppendAuditLog(r.Context(), entry)
}

func (h *APIHandler) logout(w http.ResponseWriter, r *http.Request) {
	if raw := cookieValue(r, sessionCookieName); raw != "" {
		_ = h.Store.RevokeSessionByTokenHash(r.Context(), store.HashToken(raw))
	}
	h.audit(r, store.AuditLog{Action: "auth.logout", TargetType: "session", Status: "ok"})
	h.clearAuthCookies(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func (h *APIHandler) authMe(w http.ResponseWriter, r *http.Request) {
	p, _ := principalFromContext(r.Context())
	switch p.Kind {
	case "admin":
		render.JSON(w, r, object{"user": publicUser(p.User), "csrfToken": cookieValue(r, csrfCookieName)})
	case "legacy_admin":
		render.JSON(w, r, object{"user": object{"id": "legacy-admin", "username": "legacy-admin", "role": store.UserRoleSuperAdmin, "enabled": true}, "legacy": true})
	default:
		writeError(w, r, http.StatusForbidden, "admin session required")
	}
}

func (h *APIHandler) changePassword(w http.ResponseWriter, r *http.Request) {
	p, ok := principalFromContext(r.Context())
	if !ok || p.Kind != "admin" {
		writeError(w, r, http.StatusForbidden, "admin session required")
		return
	}
	var req struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid password request")
		return
	}
	err := h.Store.ChangePassword(r.Context(), p.User.ID, req.CurrentPassword, req.NewPassword)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrInvalidCredentials):
			writeError(w, r, http.StatusUnauthorized, "current password is incorrect")
		case errors.Is(err, store.ErrInvalid):
			writeError(w, r, http.StatusBadRequest, err.Error())
		default:
			writeError(w, r, http.StatusInternalServerError, err.Error())
		}
		return
	}
	h.audit(r, store.AuditLog{ActorUserID: p.User.ID, Actor: p.User.Username, Action: "auth.change_password", TargetType: "user", TargetID: p.User.ID, Status: "ok"})
	h.clearAuthCookies(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func (h *APIHandler) listSessions(w http.ResponseWriter, r *http.Request) {
	p, ok := principalFromContext(r.Context())
	if !ok || p.Kind != "admin" {
		writeError(w, r, http.StatusForbidden, "admin session required")
		return
	}
	now := time.Now().UTC()
	sessions, err := h.Store.ListActiveSessions(r.Context(), p.User.ID, now)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	items := make([]object, 0, len(sessions))
	for _, s := range sessions {
		items = append(items, object{
			"id": s.ID, "createdAt": s.CreatedAt, "lastSeenAt": s.LastSeenAt,
			"expiresAt": s.ExpiresAt, "current": s.ID == p.SessionID,
		})
	}
	render.JSON(w, r, object{"items": items})
}

func (h *APIHandler) revokeSession(w http.ResponseWriter, r *http.Request) {
	p, ok := principalFromContext(r.Context())
	if !ok || p.Kind != "admin" {
		writeError(w, r, http.StatusForbidden, "admin session required")
		return
	}
	if err := h.Store.RevokeSessionByID(r.Context(), p.User.ID, chi.URLParam(r, "id")); err != nil {
		writeStoreErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
