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
	order    []profileModuleServiceEntry
}

func (n *Node) openModuleServices() error {
	seen := make(map[string]bool)
	seenWake := make(map[string]bool)
	for _, m := range n.modules.Modules {
		id := m.ID()
		if seen[id] {
			return fmt.Errorf("duplicate native module %q", id)
		}
		seen[id] = true
		if wake, ok := m.(moduleapi.WakeProvider); ok {
			ns := wake.WakeNamespace()
			if err := store.ValidateDispatchName(ns); err != nil {
				return fmt.Errorf("invalid wake namespace %q for native module %q: %w", ns, id, err)
			}
			if seenWake[ns] {
				return fmt.Errorf("duplicate wake namespace %q", ns)
			}
			seenWake[ns] = true
		}
		provider, ok := m.(moduleapi.ModuleServiceProvider)
		if !ok {
			continue
		}
		service, err := provider.OpenModuleService(moduleapi.WithCallEnvironment(n.ctx, n.moduleHostFor(m), ""), n.profile.Ownership.Path)
		if err != nil {
			return fmt.Errorf("open native module %q: %w", id, err)
		}
		if service == nil {
			return fmt.Errorf("native module %q opened a nil service", id)
		}
		n.profileServices.mu.Lock()
		if n.profileServices.byModule == nil {
			n.profileServices.byModule = make(map[string]moduleapi.ModuleService)
		}
		n.profileServices.byModule[id] = service
		n.profileServices.order = append(n.profileServices.order, profileModuleServiceEntry{moduleID: id, service: service})
		n.profileServices.mu.Unlock()
	}
	return nil
}

func (n *Node) closeModuleServices() error {
	var err error
	for i := len(n.profileServices.order) - 1; i >= 0; i-- {
		err = errors.Join(err, n.profileServices.order[i].service.Close())
	}
	return err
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
