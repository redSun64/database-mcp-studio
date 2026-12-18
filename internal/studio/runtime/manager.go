package runtime

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/googleapis/mcp-toolbox/internal/group"
	"github.com/googleapis/mcp-toolbox/internal/log"
	"github.com/googleapis/mcp-toolbox/internal/server"
	"github.com/googleapis/mcp-toolbox/internal/server/primitives"
	"github.com/googleapis/mcp-toolbox/internal/sources"
	studioconfig "github.com/googleapis/mcp-toolbox/internal/studio/config"
	"github.com/googleapis/mcp-toolbox/internal/studio/crypto"
	"github.com/googleapis/mcp-toolbox/internal/studio/store"
	"github.com/googleapis/mcp-toolbox/internal/telemetry"
	"github.com/googleapis/mcp-toolbox/internal/util"
	"github.com/googleapis/mcp-toolbox/internal/studio/catalog"
)

const defaultDrainTimeout = 30 * time.Second

// EndpointRuntime represents an active published MCP Endpoint within a TenantRuntime.
type EndpointRuntime struct {
	ID             string
	Slug           string
	Name           string
	AuthMode       string
	Group          group.Group
	AllowedTools   map[string]struct{}
	AllowedUINames map[string]struct{}
	AllowedUIURIs  map[string]struct{}
}

// AllowsUIResource reports whether the given URI is explicitly bound to this Endpoint.
func (e EndpointRuntime) AllowsUIResource(uri string) bool {
	_, ok := e.AllowedUIURIs[uri]
	return ok
}

// SourceRuntimeMeta stores the product/policy identity for call-time checks.
type SourceRuntimeMeta struct {
	ProductID  string
	PolicyJSON string
}

// ToolRuntimeMeta links a published tool to its source and operation semantics.
type ToolRuntimeMeta struct {
	SourceName string
	Semantics  catalog.ToolSemantics
}

// TenantRuntime is an immutable, reference-counted runtime snapshot for one workspace.
type TenantRuntime struct {
	WorkspaceID  string
	TenantID     string
	TenantSlug   string
	Version      int
	PrimitiveMgr *primitives.PrimitiveManager
	Sources      map[string]sources.Source
	Endpoints    map[string]EndpointRuntime
	SourceMeta   map[string]SourceRuntimeMeta
	ToolMeta     map[string]ToolRuntimeMeta

	mu        sync.Mutex
	refs      int64
	retired   bool
	drained   chan struct{}
	closeOnce sync.Once
}

func newTenantRuntime(
	tenantID, tenantSlug string,
	version int,
	pm *primitives.PrimitiveManager,
	srcs map[string]sources.Source,
	endpoints map[string]EndpointRuntime,
) *TenantRuntime {
	return &TenantRuntime{
		WorkspaceID:  tenantID,
		TenantID:     tenantID,
		TenantSlug:   tenantSlug,
		Version:      version,
		PrimitiveMgr: pm,
		Sources:      srcs,
		Endpoints:    endpoints,
		drained:      make(chan struct{}),
	}
}

// Acquire increments the in-flight request counter unless the runtime is retired.
func (r *TenantRuntime) Acquire() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.retired {
		return false
	}
	r.refs++
	return true
}

// Release decrements the in-flight request counter and signals drain completion if retired.
func (r *TenantRuntime) Release() {
	r.mu.Lock()
	r.refs--
	shouldClose := r.retired && r.refs == 0
	r.mu.Unlock()
	if shouldClose {
		r.closeOnce.Do(func() { close(r.drained) })
	}
}

// InFlight returns the current number of active requests using this snapshot.
func (r *TenantRuntime) InFlight() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.refs
}

// RetireAndClose prevents new acquisitions, waits up to timeout for active requests to drain,
// and closes all underlying source connection pools.
func (r *TenantRuntime) RetireAndClose(timeout time.Duration) error {
	r.mu.Lock()
	r.retired = true
	noRefs := r.refs == 0
	r.mu.Unlock()

	if noRefs {
		r.closeOnce.Do(func() { close(r.drained) })
	} else {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case <-r.drained:
		case <-timer.C:
		}
	}
	return CloseAllSources(r.Sources)
}

// TenantRuntimeManager manages isolated per-workspace PrimitiveManagers and handles atomic hot-swaps.
type TenantRuntimeManager struct {
	mu              sync.RWMutex
	runtimes        map[string]*TenantRuntime // keyed by workspace (tenant) ID
	cipher          *crypto.Cipher
	logger          log.Logger
	instrumentation *telemetry.Instrumentation
	drainTimeout    time.Duration
}

// NewManager creates a TenantRuntimeManager.
func NewManager(cipher *crypto.Cipher, logger log.Logger, instrumentation *telemetry.Instrumentation) *TenantRuntimeManager {
	return &TenantRuntimeManager{
		runtimes:        make(map[string]*TenantRuntime),
		cipher:          cipher,
		logger:          logger,
		instrumentation: instrumentation,
		drainTimeout:    defaultDrainTimeout,
	}
}

// Publish builds, validates and activates a new TenantRuntime from snap. If
// validation or source initialization fails the previously active runtime is
// left untouched.
func (m *TenantRuntimeManager) Publish(ctx context.Context, snap store.TenantSnapshot, version int) (*TenantRuntime, error) {
	next, err := m.Build(ctx, snap)
	if err != nil {
		return nil, err
	}
	m.Activate(next, version)
	return next, nil
}

// Build creates and validates a candidate runtime without changing the active
// runtime. Callers must either Activate it or call Discard on failure paths.
func (m *TenantRuntimeManager) Build(ctx context.Context, snap store.TenantSnapshot) (*TenantRuntime, error) {
	if snap.Tenant.ID == "" {
		return nil, fmt.Errorf("workspace ID is required")
	}
	if snap.Tenant.Status != "" && snap.Tenant.Status != store.TenantStatusActive {
		return nil, fmt.Errorf("workspace %q is not active (status=%s)", snap.Tenant.Slug, snap.Tenant.Status)
	}

	initCtx := util.WithLogger(ctx, m.logger)
	initCtx = util.WithInstrumentation(initCtx, m.instrumentation)

	srvCfg, epMetas, err := studioconfig.BuildServerConfig(initCtx, snap, m.cipher)
	if err != nil {
		return nil, fmt.Errorf("build config: %w", err)
	}

	sourcesMap, authServicesMap, embeddingModelsMap, toolsMap, promptsMap, resourcesMap, resourceTemplatesMap, groupsMap, err := server.InitializeConfigs(initCtx, srvCfg)
	if err != nil {
		_ = CloseAllSources(sourcesMap)
		return nil, fmt.Errorf("initialize primitives: %w", err)
	}
	if err := applyRuntimeSourcePolicies(initCtx, snap, sourcesMap); err != nil {
		_ = CloseAllSources(sourcesMap)
		return nil, fmt.Errorf("apply source policies: %w", err)
	}

	endpoints := make(map[string]EndpointRuntime, len(epMetas))
	for slug, meta := range epMetas {
		g, ok := groupsMap[slug]
		if !ok {
			_ = CloseAllSources(sourcesMap)
			return nil, fmt.Errorf("missing initialized group for endpoint %q", slug)
		}
		endpoints[slug] = EndpointRuntime{
			ID:             meta.ID,
			Slug:           meta.Slug,
			Name:           meta.Name,
			AuthMode:       meta.AuthMode,
			Group:          g,
			AllowedTools:   meta.AllowedTools,
			AllowedUINames: meta.AllowedUINames,
			AllowedUIURIs:  meta.AllowedUIURIs,
		}
	}

	sourceMeta := make(map[string]SourceRuntimeMeta, len(snap.Sources))
	for _, s := range snap.Sources {
		if !s.Enabled {
			continue
		}
		productID := s.ProductID
		if productID == "" {
			productID = s.Type
		}
		sourceMeta[s.Name] = SourceRuntimeMeta{ProductID: productID, PolicyJSON: s.PolicyJSON}
	}
	toolMeta := make(map[string]ToolRuntimeMeta, len(toolsMap))
	prebuiltNames := map[string]string{}
	for _, ep := range snap.Endpoints {
		bindings, _ := studioconfig.DecodePrebuiltBindings(ep.PrebuiltToolsJSON)
		for _, binding := range bindings {
			prebuiltNames[binding.EffectiveName()] = binding.ToolName
		}
	}
	for name, tc := range srvCfg.ToolConfigs {
		if tc == nil {
			continue
		}
		sem := catalog.ToolPolicy(tc.ToolConfigType())
		if pbName, isPrebuilt := prebuiltNames[name]; isPrebuilt {
			sem = catalog.PrebuiltToolPolicy(pbName, tc.ToolConfigType())
		}
		toolMeta[name] = ToolRuntimeMeta{SourceName: tc.GetSourceName(), Semantics: sem}
	}

	pm := primitives.NewPrimitiveManager(
		sourcesMap,
		authServicesMap,
		embeddingModelsMap,
		toolsMap,
		promptsMap,
		resourcesMap,
		resourceTemplatesMap,
		groupsMap,
	)

	runtime := newTenantRuntime(snap.Tenant.ID, snap.Tenant.Slug, 0, pm, sourcesMap, endpoints)
	runtime.SourceMeta = sourceMeta
	runtime.ToolMeta = toolMeta
	return runtime, nil
}

// Activate atomically swaps a prepared candidate into service and retires the
// previous runtime asynchronously. It never fails after Build succeeded.
func (m *TenantRuntimeManager) Activate(next *TenantRuntime, version int) *TenantRuntime {
	if next == nil {
		return nil
	}
	next.Version = version
	m.mu.Lock()
	prev := m.runtimes[next.TenantID]
	m.runtimes[next.TenantID] = next
	m.mu.Unlock()

	if prev != nil && prev != next {
		go func(old *TenantRuntime) {
			if err := old.RetireAndClose(m.drainTimeout); err != nil && m.logger != nil {
				m.logger.WarnContext(context.Background(), fmt.Sprintf("error closing retired runtime for tenant %q v%d: %v", old.TenantSlug, old.Version, err))
			}
		}(prev)
	}
	return next
}

// Discard closes a candidate runtime that was built but never activated.
func (m *TenantRuntimeManager) Discard(rt *TenantRuntime) {
	if rt == nil {
		return
	}
	_ = rt.RetireAndClose(0)
}

// Acquire returns a reference-counted handle to the active runtime for workspaceID.
// Callers MUST call Release() on the returned runtime when done.
func (m *TenantRuntimeManager) Acquire(workspaceID string) (*TenantRuntime, bool) {
	for attempt := 0; attempt < 3; attempt++ {
		m.mu.RLock()
		rt, ok := m.runtimes[workspaceID]
		if !ok {
			// Compatibility fallback for legacy callers that pass the workspace slug.
			for _, candidate := range m.runtimes {
				if candidate != nil && candidate.TenantSlug == workspaceID {
					rt, ok = candidate, true
					break
				}
			}
		}
		m.mu.RUnlock()
		if !ok || rt == nil {
			return nil, false
		}
		if rt.Acquire() {
			return rt, true
		}
	}
	return nil, false
}

// RetireTenant removes and closes a workspace's active runtime if present.
func (m *TenantRuntimeManager) RetireTenant(workspaceID string) error {
	m.mu.Lock()
	rt := m.runtimes[workspaceID]
	if rt != nil {
		delete(m.runtimes, workspaceID)
	} else {
		for key, candidate := range m.runtimes {
			if candidate != nil && candidate.TenantSlug == workspaceID {
				rt = candidate
				delete(m.runtimes, key)
				break
			}
		}
	}
	m.mu.Unlock()
	if rt == nil {
		return nil
	}
	return rt.RetireAndClose(m.drainTimeout)
}

// Shutdown drains and closes all tenant runtimes.
func (m *TenantRuntimeManager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	all := make([]*TenantRuntime, 0, len(m.runtimes))
	for k, rt := range m.runtimes {
		all = append(all, rt)
		delete(m.runtimes, k)
	}
	m.mu.Unlock()

	timeout := m.drainTimeout
	if deadline, ok := ctx.Deadline(); ok {
		if rem := time.Until(deadline); rem > 0 && rem < timeout {
			timeout = rem
		}
	}

	var errs []error
	for _, rt := range all {
		if err := rt.RetireAndClose(timeout); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
