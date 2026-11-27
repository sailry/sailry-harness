package node

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// The collection is immutable once Node starts accepting commands.
type profileModuleServices struct {
	mu       sync.RWMutex // Services may start recovery workers during open.
	byModule map[string]moduleapi.ModuleService
	order    []moduleapi.ModuleService
}

func (n *Node) openModuleServices() error {
	seen := make(map[string]bool)
	for _, m := range n.modules.Modules {
		id := m.ID()
		if seen[id] {
			return fmt.Errorf("duplicate native module %q", id)
		}
		seen[id] = true
		provider, ok := m.(moduleapi.ModuleServiceProvider)
		if !ok {
			continue
		}
		service, err := provider.OpenModuleService(moduleapi.WithCallEnvironment(n.ctx, nodeModuleHost{node: n}, ""), n.profile.Ownership.Path)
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
		n.profileServices.mu.Unlock()
		n.profileServices.order = append(n.profileServices.order, service)
	}
	return nil
}

func (n *Node) closeModuleServices() error {
	var err error
	for i := len(n.profileServices.order) - 1; i >= 0; i-- {
		err = errors.Join(err, n.profileServices.order[i].Close())
	}
	return err
}

func (host nodeModuleHost) ModuleService(module string) (moduleapi.ModuleService, bool) {
	host.node.profileServices.mu.RLock()
	defer host.node.profileServices.mu.RUnlock()
	service, ok := host.node.profileServices.byModule[module]
	return service, ok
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

func (nativeModuleHandler) HandlesCommand(kind string) bool { return kind == protocol.CallNativeModule }
func (h nativeModuleHandler) ExecuteCommand(ctx context.Context, host moduleapi.Host, caller protocol.NodeID, request protocol.Request) (protocol.Output, []protocol.Event, error) {
	call := request.Command.Data.(*protocol.NativeModuleCall)
	var path string
	if err := h.node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		path, err = moduleProjectPath(ctx, db, call.ProjectID)
		return err
	}); err != nil {
		return protocol.Output{}, nil, err
	}
	path, err := h.node.boundedProjectPath(path)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	ctx = moduleapi.WithCallEnvironment(ctx, host, path)
	data, err := h.node.profileServices.byModule[call.Module].Call(ctx, caller, request.ID, *call)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	result := protocol.NativeModuleResult{Output: data}
	if err := result.Validate(); err != nil {
		return protocol.Output{}, nil, err
	}
	result.Output = bytes.Clone(data)
	return protocol.Output{Kind: protocol.NativeModuleResultKind, Data: &result}, nil, nil
}
