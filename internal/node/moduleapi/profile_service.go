package moduleapi

import (
	"context"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// ModuleServiceProvider opens one service per Node profile. The context is
// canceled when the Node stops or opening its remaining services fails.
type ModuleServiceProvider interface {
	OpenModuleService(ctx context.Context, profilePath string) (ModuleService, error)
}

// ModuleService serves project-authorized controller calls and owns its workers.
// Calls can run concurrently. A service must scope its records by call.ProjectID
// and close its workers before returning from Close.
type ModuleService interface {
	Call(ctx context.Context, caller protocol.NodeID, requestID protocol.RequestID, call protocol.NativeModuleCall) (json.RawMessage, error)
	Close() error
}

// ProfileModuleService is an optional capability for native ModuleServices that
// legitimately serve authenticated user/profile-scoped calls without a single
// project (for example a cross-project task board). Project-only modules must
// not implement this interface and stay fail-closed on empty ProjectID.
type ProfileModuleService interface {
	ModuleService
	AllowProfileScope() bool
}

// EventModuleService is an optional capability for ModuleServices that emit
// protocol events (such as board invalidation or notices) committed atomically
// with the durable module command admission.
type EventModuleService interface {
	ModuleService
	CallWithEvents(ctx context.Context, caller protocol.NodeID, requestID protocol.RequestID, call protocol.NativeModuleCall) (json.RawMessage, []protocol.Event, error)
}

type callEnvironmentKey struct{}
type callEnvironment struct {
	host Host
	path string
}

func WithCallEnvironment(ctx context.Context, host Host, projectPath string) context.Context {
	return context.WithValue(ctx, callEnvironmentKey{}, callEnvironment{host, projectPath})
}

func ModuleCallEnvironment(ctx context.Context) (Host, string, bool) {
	env, ok := ctx.Value(callEnvironmentKey{}).(callEnvironment)
	return env.host, env.path, ok
}

// ServiceFor returns the Node-owned service for a native tool's execution host.
func ServiceFor(host Host, module string) (ModuleService, bool) {
	h, ok := host.(interface {
		ModuleService(string) (ModuleService, bool)
	})
	if !ok {
		return nil, false
	}
	return h.ModuleService(module)
}
