package node

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"

	"github.com/sailry/sailry-harness/internal/kernel"
	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type profileModuleServiceEntry struct {
	moduleID string
	service  moduleapi.ModuleService
}

// The collection is immutable once Node starts accepting commands.
type profileModuleServices struct {
	mu       sync.RWMutex // Services may start recovery workers during open.
	byModule map[string]moduleapi.ModuleService
	byTopic  map[string]moduleapi.TopicHandler
	order    []profileModuleServiceEntry
}

// A native module may depend on other modules, register scoped contributions,
// or start work after its profile service is available. Existing modules only
// need their ModuleServiceProvider implementation.
func orderNativeModules(modules []moduleapi.Module) ([]moduleapi.Module, error) {
	byID := make(map[string]moduleapi.Module, len(modules))
	graph := make([]kernel.Module, 0, len(modules))
	wakeOwners := map[string]string{}
	for _, m := range modules {
		if m == nil {
			return nil, errors.New("nil native module")
		}
		id := m.ID()
		if _, ok := byID[id]; ok {
			return nil, fmt.Errorf("duplicate native module %q", id)
		}
		byID[id] = m
		def := kernel.Module{ID: id}
		if declaration, ok := m.(interface{ Depends() []string }); ok {
			def.Requires = declaration.Depends()
		}
		graph = append(graph, def)
		if wake, ok := m.(moduleapi.WakeProvider); ok {
			ns := wake.WakeNamespace()
			if err := store.ValidateDispatchName(ns); err != nil {
				return nil, fmt.Errorf("invalid wake namespace %q for native module %q: %w", ns, id, err)
			}
			if owner, ok := wakeOwners[ns]; ok {
				return nil, fmt.Errorf("duplicate wake namespace %q in %s and %s", ns, owner, id)
			}
			wakeOwners[ns] = id
		}
	}
	ordered, err := kernel.Order(graph)
	if err != nil {
		return nil, err
	}
	result := make([]moduleapi.Module, 0, len(ordered))
	for _, def := range ordered {
		result = append(result, byID[def.ID])
	}
	return result, nil
}

func (n *Node) openModuleServices() error {
	defs := make([]kernel.Module, 0, len(n.modules.Modules))
	topics := map[string]string{}
	for _, m := range n.modules.Modules {
		def := kernel.Module{ID: m.ID()}
		if d, ok := m.(interface{ Depends() []string }); ok {
			def.Requires = d.Depends()
		}
		if v, ok := m.(interface{ ValidateModule(*kernel.Kit) error }); ok {
			def.Validate = v.ValidateModule
		}
		if r, ok := m.(interface{ RegisterModule(*kernel.Scope) error }); ok {
			def.Register = r.RegisterModule
		}
		def.Boot = func(scope *kernel.Scope) error {
			if provider, ok := m.(moduleapi.ModuleServiceProvider); ok {
				service, err := provider.OpenModuleService(moduleapi.WithCallEnvironment(scope.Context(), n.moduleHostFor(m), ""), n.profile.Ownership.Path)
				if err != nil {
					return fmt.Errorf("open native module %q: %w", m.ID(), err)
				}
				if service == nil {
					return fmt.Errorf("native module %q opened a nil service", m.ID())
				}
				scope.Defer(service.Close)
				handler, _ := service.(moduleapi.TopicHandler)
				var kinds []string
				if handler != nil {
					kinds = handler.RegisteredTopics()
					for _, topic := range kinds {
						if topic == "" {
							return fmt.Errorf("empty subscription topic in %s", m.ID())
						}
						if owner, exists := topics[topic]; exists {
							return fmt.Errorf("duplicate subscription topic %q in %s and %s", topic, owner, m.ID())
						}
						topics[topic] = m.ID()
					}
				}
				n.profileServices.mu.Lock()
				if n.profileServices.byModule == nil {
					n.profileServices.byModule = make(map[string]moduleapi.ModuleService)
					n.profileServices.byTopic = make(map[string]moduleapi.TopicHandler)
				}
				for _, topic := range kinds {
					n.profileServices.byTopic[topic] = handler
				}
				n.profileServices.byModule[m.ID()] = service
				n.profileServices.order = append(n.profileServices.order, profileModuleServiceEntry{moduleID: m.ID(), service: service})
				n.profileServices.mu.Unlock()
			}
			if boot, ok := m.(interface{ BootModule(*kernel.Scope) error }); ok {
				return boot.BootModule(scope)
			}
			return nil
		}
		defs = append(defs, def)
	}
	var err error
	n.lifecycle, err = kernel.StartWithEvents(n.ctx, n.domainEvents, defs...)
	return err
}

func (n *Node) closeModuleServices() error {
	if n.lifecycle == nil {
		return nil
	}
	return n.lifecycle.Close()
}

func (host nodeModuleHost) ModuleService(module string) (moduleapi.ModuleService, bool) {
	host.node.profileServices.mu.RLock()
	defer host.node.profileServices.mu.RUnlock()
	service, ok := host.node.profileServices.byModule[module]
	return service, ok
}

func (n *Node) notifyProjectTaskWorkReported(ctx context.Context, work protocol.ProjectTaskWork) bool {
	if work.ExecutionNode != nil && *work.ExecutionNode == n.ID() && !userFromContext(ctx).Local {
		return true
	}
	n.profileServices.mu.RLock()
	entries := append([]profileModuleServiceEntry(nil), n.profileServices.order...)
	n.profileServices.mu.RUnlock()
	handled := false
	for _, entry := range entries {
		if observer, ok := entry.service.(moduleapi.ProjectTaskWorkObserver); ok {
			obsCtx := moduleapi.WithCallEnvironment(ctx, n.moduleHostByID(entry.moduleID), "")
			if observer.OnProjectTaskWorkReported(obsCtx, work) {
				handled = true
			}
		}
	}
	return handled
}

func (n *Node) hasProjectTaskObserver() bool {
	n.profileServices.mu.RLock()
	defer n.profileServices.mu.RUnlock()
	return slices.ContainsFunc(n.profileServices.order, func(entry profileModuleServiceEntry) bool {
		_, ok := entry.service.(moduleapi.ProjectTaskWorkObserver)
		return ok
	})
}

func (n *Node) notifyClaimTaskChanged(ctx context.Context, id protocol.RequestID) {
	if n.hasProjectTaskObserver() {
		if err := n.observeOwnerTaskWork(ctx, &id); err != nil && ctx.Err() == nil {
			slog.Warn("read claimed project task receipt", "task", id, "error", err)
		}
	}
}

// The queue can commit a task start or failure without a subsequent model
// report. On startup the same read recovers receipts committed before a crash.
func (n *Node) observeOwnerTaskWork(ctx context.Context, task *protocol.RequestID) error {
	var owner protocol.User
	if err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) (err error) {
		owner, err = store.LocalUser(ctx, db)
		return err
	}); err != nil {
		return err
	}
	ctx = store.WithUser(ctx, owner)
	input := protocol.ListProjectTaskWorkInput{Task: task}
	for {
		var page protocol.ProjectTaskWorkPage
		if err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) (err error) {
			page, err = store.ListProjectTaskWork(ctx, db, input, nil)
			return err
		}); err != nil {
			return err
		}
		for _, work := range page.Tasks {
			n.notifyProjectTaskWorkReported(ctx, work)
		}
		if page.NextBefore == nil {
			return nil
		}
		input.Before = page.NextBefore
	}
}

// Local controllers also need a live project before invoking an opaque service.
func moduleProjectPath(ctx context.Context, db *sql.Conn, id protocol.ProjectID) (string, error) {
	if err := store.CheckProjectAccess(ctx, db, id, false); err != nil {
		return "", err
	}
	var path string
	err := db.QueryRowContext(ctx, `SELECT path FROM projects WHERE id=?1 AND NOT EXISTS (SELECT 1 FROM removed_projects WHERE project=?1)`, id.String()).Scan(&path)
	if errors.Is(err, sql.ErrNoRows) {
		return "", permissionDenied()
	}
	return path, err
}

type nativeModuleHandler struct{ node *Node }

var nativeModuleCommands = map[string]moduleapi.CommandPolicy{
	protocol.CallNativeModule: {},
}

func (nativeModuleHandler) RegisteredCommands() map[string]moduleapi.CommandPolicy {
	return nativeModuleCommands
}
func (h nativeModuleHandler) ExecuteCommand(ctx context.Context, host moduleapi.Host, caller protocol.NodeID, request protocol.Request) (protocol.Output, []protocol.Event, error) {
	call := request.Command.Data.(*protocol.NativeModuleCall)
	svc, ok := host.(interface {
		ModuleService(string) (moduleapi.ModuleService, bool)
	})
	if !ok {
		return protocol.Output{}, nil, permissionDenied()
	}
	service, found := svc.ModuleService(call.Module)
	if !found || service == nil {
		return protocol.Output{}, nil, permissionDenied()
	}
	var path string
	switch call.Scope {
	case "":
		if call.ProjectID == (protocol.ProjectID{}) {
			return protocol.Output{}, nil, permissionDenied()
		}
	case protocol.NativeModuleScopeProfile:
		profileSvc, allowed := service.(moduleapi.ProfileModuleService)
		if !allowed || !profileSvc.AllowProfileScope() {
			return protocol.Output{}, nil, permissionDenied()
		}
	default:
		return protocol.Output{}, nil, permissionDenied()
	}
	if call.ProjectID != (protocol.ProjectID{}) {
		if err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			path, err = moduleProjectPath(ctx, db, call.ProjectID)
			return err
		}); err != nil {
			return protocol.Output{}, nil, err
		}
		var err error
		path, err = h.node.boundedProjectPath(path)
		if err != nil {
			return protocol.Output{}, nil, err
		}
	}
	ctx = moduleapi.WithCallEnvironment(ctx, h.node.moduleHostByID(call.Module), path)
	var data []byte
	var events []protocol.Event
	var err error
	if eventSvc, ok := service.(moduleapi.EventModuleService); ok {
		data, events, err = eventSvc.CallWithEvents(ctx, caller, request.ID, *call)
	} else {
		data, err = service.Call(ctx, caller, request.ID, *call)
	}
	if err != nil {
		return protocol.Output{}, nil, err
	}
	result := protocol.NativeModuleResult{Output: bytes.Clone(data)}
	if err := result.Validate(); err != nil {
		return protocol.Output{}, nil, &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: err.Error()}
	}
	return protocol.Output{Kind: protocol.NativeModuleResultKind, Data: &result}, events, nil
}

// moduleRoutes records native contributions alongside the shared event bus.
func (n *Node) moduleRoutes() []kernel.Route {
	var routes []kernel.Route
	for _, m := range n.modules.Modules {
		add := func(kind, name string) { routes = append(routes, kernel.Route{Kind: kind, Name: name, Owner: m.ID()}) }
		if h, ok := m.(moduleapi.CommandHandler); ok {
			for kind := range h.RegisteredCommands() {
				add("command", kind)
			}
		}
		if w, ok := m.(moduleapi.WakeProvider); ok {
			add("wake", w.WakeNamespace())
		}
		// Only report contracts declared by assembled modules. Registration
		// does not authorize an inference request or probe model availability.
		if n.moduleActive(m) {
			if feature, ok := m.(moduleapi.AICapabilityProvider); ok {
				add("provider", "AICapabilityProvider")
				for _, k := range feature.AICapabilities() {
					add("capability", string(k))
				}
			} else if feature, ok := m.(moduleapi.OCRProvider); ok && feature.ProvidesOCR() {
				add("capability", string(protocol.AIOCR))
			}
			if _, ok := m.(moduleapi.AISpecProvider); ok {
				add("provider", "AISpecProvider")
			}
			if a, ok := m.(moduleapi.AIAdapter); ok {
				add("provider", "AIAdapter")
				if manifest, _, valid := aiManifest(m.ID(), a); valid {
					for _, k := range manifest.Capabilities {
						if n.hasAICapability(k) {
							add("driver", string(k))
						}
					}
				}
			}
		}
		if _, ok := m.(moduleapi.OCRPageProvider); ok {
			add("provider", "OCRPageProvider")
		}
		if _, ok := m.(moduleapi.TranscriptionProvider); ok {
			add("provider", "TranscriptionProvider")
		}
		if _, ok := m.(moduleapi.EmbeddingProvider); ok {
			add("provider", "EmbeddingProvider")
		}
		if _, ok := m.(moduleapi.DecisionProvider); ok {
			add("provider", "DecisionProvider")
		}
		if _, ok := m.(contract.TurnBackend); ok {
			add("provider", "TurnBackend")
		}
		if service, ok := (nodeModuleHost{node: n}).ModuleService(m.ID()); ok {
			if h, ok := service.(moduleapi.TopicHandler); ok {
				for _, name := range h.RegisteredTopics() {
					add("topic", name)
				}
			}
		}
	}
	return routes
}
