package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/go-chi/render"
	"github.com/googleapis/mcp-toolbox/internal/log"
	"github.com/googleapis/mcp-toolbox/internal/server/mcp"
	"github.com/googleapis/mcp-toolbox/internal/studio/crypto"
	"github.com/googleapis/mcp-toolbox/internal/studio/router"
	"github.com/googleapis/mcp-toolbox/internal/studio/runtime"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
	"github.com/googleapis/mcp-toolbox/internal/telemetry"
	"github.com/googleapis/mcp-toolbox/web"
)

// ServerConfig configures the Toolbox Studio server.
type ServerConfig struct {
	Version               string
	Address               string
	Port                  int
	DBDriver              string
	DBDSN                 string
	MasterKey             string
	MasterKeyPrevious     []string // Previous master keys used only to decrypt historical ciphertext during rotation.
	DevMode               bool     // Explicit opt-in to the local development fallback master key.
	AdminToken            string   // Deprecated: optional explicit legacy admin bearer token.
	AllowedOrigins        []string
	TrustProxyHeaders     bool
	SessionTTL            time.Duration
	SessionIdle           time.Duration
	HttpMaxRequestBytes   int64
	EnableDraftSpecs      bool
	DisableExtensionCheck bool
	DisableExt            []string
}

// StudioServer orchestrates Studio metadata storage, per-tenant runtimes, and HTTP serving.
type StudioServer struct {
	cfg        ServerConfig
	store      *store.Store
	cipher     *crypto.Cipher
	runtimeMgr *runtime.TenantRuntimeManager
	root       chi.Router
	httpSrv    *http.Server
	listener   net.Listener
	logger     log.Logger
	cancelSSE  context.CancelFunc
	mcpHandler *router.MCPHandler
}

// NewServer initializes StudioServer, runs database migrations, and hydrates published tenants.
func NewServer(ctx context.Context, cfg ServerConfig, logger log.Logger, inst *telemetry.Instrumentation) (*StudioServer, error) {
	if cfg.Address == "" {
		cfg.Address = "127.0.0.1"
	}
	if cfg.Port == 0 {
		cfg.Port = 8080
	}
	if cfg.MasterKey == "" {
		cfg.MasterKey = os.Getenv("TOOLBOX_STUDIO_MASTER_KEY")
	}
	if !cfg.DevMode {
		switch strings.ToLower(strings.TrimSpace(os.Getenv("TOOLBOX_STUDIO_DEV_MODE"))) {
		case "1", "true", "yes":
			cfg.DevMode = true
		}
	}
	if strings.TrimSpace(cfg.MasterKey) == "" {
		if !cfg.DevMode {
			return nil, errors.New("TOOLBOX_STUDIO_MASTER_KEY must be configured; set TOOLBOX_STUDIO_DEV_MODE=true only for explicit local development")
		}
		cfg.MasterKey = "dev-insecure-master-key-change-me"
		if logger != nil {
			logger.WarnContext(ctx, "TOOLBOX_STUDIO_MASTER_KEY not set; explicit development mode is using an insecure fallback key")
		}
	}
	if cfg.MasterKey == "dev-insecure-master-key-change-me" && !cfg.DevMode {
		return nil, errors.New("the built-in insecure development master key is forbidden unless TOOLBOX_STUDIO_DEV_MODE=true is explicitly enabled")
	}
	if len(cfg.MasterKeyPrevious) == 0 {
		if raw := strings.TrimSpace(os.Getenv("TOOLBOX_STUDIO_MASTER_KEY_PREVIOUS")); raw != "" {
			for _, item := range strings.Split(raw, ",") {
				if key := strings.TrimSpace(item); key != "" {
					cfg.MasterKeyPrevious = append(cfg.MasterKeyPrevious, key)
				}
			}
		}
	}
	if cfg.AdminToken == "" {
		cfg.AdminToken = os.Getenv("TOOLBOX_STUDIO_ADMIN_TOKEN")
	}
	if cfg.AdminToken != "" && logger != nil {
		logger.WarnContext(ctx, "legacy admin token compatibility mode is DEPRECATED; use super-admin login sessions and workspace API keys instead")
	}
	managementToken := os.Getenv("TOOLBOX_STUDIO_MANAGEMENT_TOKEN")
	managementTenant := os.Getenv("TOOLBOX_STUDIO_MANAGEMENT_TENANT")
	if managementToken != "" || managementTenant != "" {
		if len(strings.TrimSpace(managementToken)) < 32 || (cfg.AdminToken != "" && managementToken == cfg.AdminToken) ||
			store.ValidateSlug(managementTenant) != nil || !net.ParseIP(cfg.Address).IsLoopback() {
			return nil, errors.New("management MCP requires loopback IP, a valid tenant and a separate management token of at least 32 characters")
		}
	}
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = 7 * 24 * time.Hour
	}
	if cfg.SessionIdle <= 0 {
		cfg.SessionIdle = 30 * time.Minute
	}
	if v := strings.TrimSpace(os.Getenv("TOOLBOX_STUDIO_TRUST_PROXY_HEADERS")); v != "" {
		switch strings.ToLower(v) {
		case "1", "true", "yes":
			cfg.TrustProxyHeaders = true
		}
	}
	cfg.AllowedOrigins = trustedOrigins(cfg.AllowedOrigins, cfg.Address, cfg.Port)
	if inst == nil {
		var err error
		inst, err = telemetry.CreateTelemetryInstrumentation(cfg.Version)
		if err != nil {
			return nil, fmt.Errorf("init telemetry instrumentation: %w", err)
		}
	}

	cipher, err := crypto.NewCipherWithPrevious(cfg.MasterKey, cfg.MasterKeyPrevious)
	if err != nil {
		return nil, fmt.Errorf("init cipher: %w", err)
	}

	db, err := store.Open(ctx, store.DBConfig{
		Driver: cfg.DBDriver,
		DSN:    cfg.DBDSN,
	})
	if err != nil {
		return nil, err
	}
	st := store.New(db)

	// Process-global MCP protocol initialization.
	mcp.InitializeProtocols(mcp.ProtocolOptions{
		DisableExt: cfg.DisableExt,
	})

	rtMgr := runtime.NewManager(cipher, logger, inst)

	// Hydrate all previously published active tenant runtimes on startup.
	deps, err := st.ListLatestPublishedDeployments(ctx)
	if err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("load published deployments: %w", err)
	}
	for _, dep := range deps {
		var snap store.TenantSnapshot
		if err := json.Unmarshal([]byte(dep.SnapshotJSON), &snap); err != nil {
			if logger != nil {
				logger.WarnContext(ctx, fmt.Sprintf("skipping corrupt deployment %s: %v", dep.ID, err))
			}
			continue
		}
		if _, err := rtMgr.Publish(ctx, snap, dep.Version); err != nil && logger != nil {
			logger.WarnContext(ctx, fmt.Sprintf("failed hydrating tenant %q v%d: %v", snap.Tenant.Slug, dep.Version, err))
		}
	}

	sseCtx, cancelSSE := context.WithCancel(context.Background())

	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(securityHeadersMiddleware(cfg.TrustProxyHeaders))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   cfg.AllowedOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowCredentials: true,
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-API-Key", "X-CSRF-Token", "X-Studio-Version", "Mcp-Session-Id", "MCP-Protocol-Version"},
		ExposedHeaders:   []string{"Mcp-Session-Id"},
		MaxAge:           300,
	}))

	mcpHandler := router.NewMCPHandler(
		sseCtx,
		cfg.Version,
		cfg.HttpMaxRequestBytes,
		cfg.EnableDraftSpecs,
		cfg.DisableExtensionCheck,
		st,
		rtMgr,
		logger,
		inst,
	)
	mcpHandler.TrustProxyHeaders = cfg.TrustProxyHeaders
	// A disabled server may listen on all interfaces. Show a loopback example
	// rather than constructing an agent URL from the browser's Host header.
	agentHost := cfg.Address
	if !net.ParseIP(agentHost).IsLoopback() {
		agentHost = "127.0.0.1"
	}
	apiHandler := &router.APIHandler{
		// Agent key issuance is protected by requireAdmin (browser session or
		// deprecated admin token). Remote deployments using browser sessions
		// must still be able to create workspace Agent Keys.
		AgentEnabled:        true,
		ManagementTenant:    managementTenant,
		ManagementURL:       "http://" + net.JoinHostPort(agentHost, strconv.Itoa(cfg.Port)) + router.ManagementPath,
		AdminToken:          cfg.AdminToken,
		TrustedOrigins:      cfg.AllowedOrigins,
		TrustProxyHeaders:   cfg.TrustProxyHeaders,
		SessionTTL:          cfg.SessionTTL,
		SessionIdle:         cfg.SessionIdle,
		LoginLimiter:        router.NewLoginLimiter(),
		Store:               st,
		Cipher:              cipher,
		RuntimeMgr:          rtMgr,
		Logger:              logger,
		Instrumentation:     inst,
		OnWorkspaceDisabled: mcpHandler.CloseTenantSessions,
	}

	if managementToken != "" {
		r.Method(http.MethodPost, router.ManagementPath, router.ManagementMCP(st, managementTenant, managementToken))
		r.Get(router.ManagementPath, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Allow", "POST")
			w.WriteHeader(http.StatusMethodNotAllowed)
		})
	} else {
		r.HandleFunc(router.ManagementPath, http.NotFound)
	}
	apiHandler.RegisterAgents(r)
	r.Mount("/mcp", mcpHandler.Router())
	r.Mount("/api/v1", apiHandler.Router())
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		render.JSON(w, r, map[string]string{"status": "ok", "mode": "studio"})
	})
	if distFS, err := web.StudioDistFS(); err == nil {
		r.Get("/*", newSPAHandler(distFS))
	} else {
		r.Get("/", func(w http.ResponseWriter, r *http.Request) {
			render.JSON(w, r, map[string]string{"service": "toolbox-studio", "status": "ok"})
		})
	}

	addr := net.JoinHostPort(cfg.Address, strconv.Itoa(cfg.Port))
	return &StudioServer{
		cfg:        cfg,
		store:      st,
		cipher:     cipher,
		runtimeMgr: rtMgr,
		root:       r,
		httpSrv: &http.Server{
			Addr:              addr,
			Handler:           r,
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       60 * time.Second,
			IdleTimeout:       120 * time.Second,
			MaxHeaderBytes:    1 << 20,
			// WriteTimeout is intentionally unset: SSE and streamable MCP
			// responses can remain open for long-lived sessions.
		},
		logger:     logger,
		cancelSSE:  cancelSSE,
		mcpHandler: mcpHandler,
	}, nil
}

// Handler returns the root HTTP handler (useful for httptest in unit/integration tests).
func (s *StudioServer) Handler() http.Handler {
	return s.root
}

// Store returns the underlying metadata store.
func (s *StudioServer) Store() *store.Store {
	return s.store
}

// RuntimeManager returns the multi-tenant runtime manager.
func (s *StudioServer) RuntimeManager() *runtime.TenantRuntimeManager {
	return s.runtimeMgr
}

// Listen opens the TCP listener for the Studio server.
func (s *StudioServer) Listen(ctx context.Context) error {
	lc := net.ListenConfig{KeepAlive: 30 * time.Second}
	ln, err := lc.Listen(ctx, "tcp", s.httpSrv.Addr)
	if err != nil {
		return err
	}
	s.listener = ln
	return nil
}

// Addr returns the bound listener address after Listen.
func (s *StudioServer) Addr() string {
	if s.listener == nil {
		return ""
	}
	return s.listener.Addr().String()
}

// Serve begins serving HTTP requests on the open listener.
func (s *StudioServer) Serve() error {
	if s.listener == nil {
		return errors.New("listener not started")
	}
	return s.httpSrv.Serve(s.listener)
}

// Shutdown gracefully stops HTTP serving, drains tenant runtimes, and closes DB storage.
func (s *StudioServer) Shutdown(ctx context.Context) error {
	if s.cancelSSE != nil {
		s.cancelSSE()
	}
	if s.mcpHandler != nil {
		s.mcpHandler.CloseAllSessions()
	}
	var errs []error
	if s.httpSrv != nil {
		if err := s.httpSrv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs = append(errs, err)
		}
	}
	if s.runtimeMgr != nil {
		if err := s.runtimeMgr.Shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if s.store != nil {
		if err := s.store.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func trustedOrigins(configured []string, address string, port int) []string {
	out := make([]string, 0, len(configured)+4)
	seen := map[string]bool{}
	add := func(raw string) {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || u.Scheme == "" || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return
		}
		normalized := strings.ToLower(u.Scheme + "://" + u.Host)
		if normalized == "*" || seen[normalized] {
			return
		}
		seen[normalized] = true
		out = append(out, normalized)
	}
	for _, raw := range configured {
		if strings.TrimSpace(raw) == "*" {
			continue // Wildcard is never paired with credentials.
		}
		add(raw)
	}
	if len(out) == 0 {
		host := net.ParseIP(address)
		if host == nil || host.IsLoopback() {
			h := "127.0.0.1"
			if address != "" && (address == "localhost" || host != nil) {
				h = address
			}
			if h == "::" || h == "0.0.0.0" {
				h = "127.0.0.1"
			}
			add("http://" + net.JoinHostPort(h, strconv.Itoa(port)))
			add("http://" + net.JoinHostPort("localhost", strconv.Itoa(port)))
		}
	}
	return out
}

func newSPAHandler(distFS fs.FS) http.HandlerFunc {
	fileServer := http.FileServer(http.FS(distFS))
	return func(w http.ResponseWriter, r *http.Request) {
		clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if clean == "" || clean == "." {
			serveEmbeddedIndex(w, r, distFS)
			return
		}
		if f, err := distFS.Open(clean); err == nil {
			info, statErr := f.Stat()
			_ = f.Close()
			if statErr == nil && !info.IsDir() {
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		serveEmbeddedIndex(w, r, distFS)
	}
}

func serveEmbeddedIndex(w http.ResponseWriter, r *http.Request, distFS fs.FS) {
	b, err := fs.ReadFile(distFS, "index.html")
	if err != nil {
		http.Error(w, "studio ui not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

func securityHeadersMiddleware(trustProxyHeaders bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "no-referrer")
			if r.TLS != nil || (trustProxyHeaders && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")) {
				h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}
