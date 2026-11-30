package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (node *Node) invokePackageHostCallback(ctx context.Context, pkg, handler string, input any) (json.RawMessage, error) {
	if node == nil || node.plugins == nil || node.plugins.manager == nil || pkg == "" || handler == "" {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "plugin host callback runtime unavailable"}
	}
	var (
		user protocol.User
		info protocol.PluginInfo
	)
	if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		users, err := store.ListUsers(ctx, db)
		if err != nil {
			return err
		}
		foundUser := false
		for _, candidate := range users {
			if candidate.Local {
				user = candidate
				foundUser = true
				break
			}
		}
		if !foundUser {
			return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "local user is unavailable"}
		}
		infos, err := store.ReadPluginInfos(store.WithUser(ctx, user), db)
		if err != nil {
			return err
		}
		for _, candidate := range infos {
			if candidate.Summary.Name == pkg && candidate.Summary.Enabled && candidate.Summary.Compatibility.Kind == "compatible" {
				info = candidate
				return nil
			}
		}
		return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "plugin is unavailable or disabled"}
	}); err != nil {
		return nil, err
	}
	if info.Extension == nil || info.Extension.Host == nil {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "plugin has no host callbacks"}
	}
	hostManifest := info.Extension.Host
	if !slices.Contains(hostManifest.Handlers, handler) {
		return nil, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "plugin callback is not declared"}
	}
	pkgRef := plugins.PackageReference(info)
	files, err := node.plugins.manager.ReadBundle(ctx, pkgRef, hostManifest.Entry, hostManifest.Resources)
	if err != nil {
		return nil, err
	}
	runCtx := store.WithCapturedUser(store.WithUser(ctx, user), user.ID)
	operation, cancel := context.WithCancel(runCtx)
	defer cancel()

	invID := protocol.NewRequestID()
	scope := protocol.DefaultPluginContext()
	scope.Package = pkgRef
	scope.Invocation = &invID

	invocation := &pluginInvocation{
		caller:      node.ID(),
		request:     protocol.NewRequestID(),
		user:        user,
		storageUser: user.ID,
		info:        info,
		scope:       scope,
		cancel:      cancel,
	}
	node.plugins.mu.Lock()
	if len(node.plugins.invocations) >= 64 {
		node.plugins.mu.Unlock()
		return nil, &protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "plugin callback workers are busy"}
	}
	node.plugins.invocations[invID] = invocation
	node.plugins.mu.Unlock()
	defer func() {
		node.plugins.mu.Lock()
		delete(node.plugins.invocations, invID)
		node.plugins.mu.Unlock()
	}()

	operation = node.plugins.memory.Context(operation, scope.Package, "callback", pluginMemoryUser(operation))
	return plugins.RunCallback(
		operation,
		plugins.ScriptBundle{Entry: hostManifest.Entry, Files: files},
		handler,
		input,
		plugins.ScriptEnvironment{Context: scope, Target: node.ID(), Deadline: time.Now().Add(time.Minute)},
		false,
		func(callCtx context.Context, command protocol.Request) (protocol.Output, error) {
			return node.dispatchCallbackResult(callCtx, command)
		},
	)
}

func (h nodeModuleHost) EnabledWorkSourcePlugins(ctx context.Context) ([]moduleapi.WorkSourcePlugin, error) {
	out := []moduleapi.WorkSourcePlugin{}
	err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		infos, err := store.ReadPluginInfos(ctx, db)
		if err != nil {
			return err
		}
		for _, info := range infos {
			if !info.Summary.Enabled || info.Summary.Compatibility.Kind != "compatible" || info.Extension == nil {
				continue
			}
			if !slices.Contains(info.Extension.Actions, protocol.PluginActionWorkSources) {
				continue
			}
			var decl *protocol.PluginWorkSourceDeclaration
			if info.Extension.WorkSource != nil {
				cp := *info.Extension.WorkSource
				decl = &cp
			}
			out = append(out, moduleapi.WorkSourcePlugin{
				Package:           info.Summary.Name,
				Declaration:       decl,
				HasWebSocket:      info.Extension.WebSocket != nil && slices.Contains(info.Extension.Actions, protocol.PluginActionNetworkWebSocket),
				AllowOwnerCommand: slices.Contains(info.Extension.Actions, protocol.PluginActionWorkSourcesOwnerCommand),
			})
		}
		return nil
	})
	return out, err
}

func (h nodeModuleHost) ReconcilePluginWebSockets(ctx context.Context, specs []moduleapi.PluginWebSocketSpec) error {
	if h.node == nil || h.node.plugins == nil || h.node.plugins.ws == nil {
		return nil
	}
	byPkg := map[string]protocol.PluginWebSocketDeclaration{}
	if err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		infos, err := store.ReadPluginInfos(ctx, db)
		if err != nil {
			return err
		}
		for _, info := range infos {
			if info.Summary.Enabled && info.Summary.Compatibility.Kind == "compatible" &&
				info.Extension != nil && info.Extension.WebSocket != nil &&
				slices.Contains(info.Extension.Actions, protocol.PluginActionNetworkWebSocket) {
				byPkg[info.Summary.Name] = *info.Extension.WebSocket
			}
		}
		return nil
	}); err != nil {
		return err
	}
	desired := make([]plugins.WSDesiredConnection, 0, len(specs))
	for _, spec := range specs {
		decl, ok := byPkg[spec.Package]
		if !ok || strings.TrimSpace(spec.ConnectionKey) == "" {
			continue
		}
		desired = append(desired, plugins.WSDesiredConnection{
			Key:         plugins.WSConnectionKey{Package: spec.Package, ConnectionKey: spec.ConnectionKey},
			Declaration: decl,
			Input:       spec.Input,
		})
	}
	h.node.plugins.ws.Reconcile(desired)
	return nil
}

func (h nodeModuleHost) PluginWebSocketStatuses() []moduleapi.PluginWebSocketStatus {
	if h.node == nil || h.node.plugins == nil || h.node.plugins.ws == nil {
		return nil
	}
	states := h.node.plugins.ws.States()
	out := make([]moduleapi.PluginWebSocketStatus, 0, len(states))
	for key, st := range states {
		out = append(out, moduleapi.PluginWebSocketStatus{
			Package:       key.Package,
			ConnectionKey: key.ConnectionKey,
			Connected:     st.Connected,
			LastError:     st.LastError,
			UpdatedAt:     st.UpdatedAt,
		})
	}
	slices.SortFunc(out, func(a, b moduleapi.PluginWebSocketStatus) int {
		if c := strings.Compare(a.Package, b.Package); c != 0 {
			return c
		}
		return strings.Compare(a.ConnectionKey, b.ConnectionKey)
	})
	return out
}

func (h nodeModuleHost) Events() *moduleapi.EventBus {
	if h.node == nil || h.node.plugins == nil {
		return nil
	}
	return h.node.plugins.events
}

func (h nodeModuleHost) NotifyPluginWorkSourceDelivery(ctx context.Context, pkg, sourceID string) error {
	return h.node.notifyPluginWorkSourceDelivery(ctx, pkg, sourceID)
}

func (node *Node) notifyPluginWorkSourceDelivery(ctx context.Context, pkg, sourceID string) error {
	if node == nil || pkg == "" || sourceID == "" {
		return nil
	}
	var handler string
	if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		infos, err := store.ReadPluginInfos(ctx, db)
		if err != nil {
			return err
		}
		for _, info := range infos {
			if info.Summary.Name == pkg && info.Summary.Enabled && info.Summary.Compatibility.Kind == "compatible" &&
				info.Extension != nil && info.Extension.WorkSource != nil &&
				slices.Contains(info.Extension.Actions, protocol.PluginActionWorkSources) {
				handler = info.Extension.WorkSource.DeliveryHandler
				return nil
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if handler == "" {
		return nil
	}
	go func() {
		callCtx, cancel := context.WithTimeout(context.WithoutCancel(node.ctx), 30*time.Second)
		defer cancel()
		if _, err := node.invokePackageHostCallback(callCtx, pkg, handler, map[string]string{"source_id": sourceID}); err != nil {
			slog.Warn("plugin work source delivery wake failed", "package", pkg, "source_id", sourceID, "err", err)
		}
	}()
	return nil
}

func (h nodeModuleHost) NotifyProjectTaskWorkChanged(ctx context.Context) error {
	if h.node == nil || h.moduleID == "" {
		return &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "module identity is required"}
	}
	if err := requireLocalOrInternalCaller(ctx); err != nil {
		return err
	}
	return h.node.notifyProjectTaskWorkChanged(ctx)
}

func (node *Node) notifyProjectTaskWorkChanged(ctx context.Context) error {
	if node == nil || node.profile == nil {
		return nil
	}
	return node.publishWrite(ctx, func(*sql.Conn) ([]protocol.Event, error) {
		return []protocol.Event{{Kind: "project_task_work_changed", Data: protocol.EventProjectTaskWorkChangedPayload{}}}, nil
	})
}
