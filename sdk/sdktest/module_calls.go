package sdktest

import (
	"context"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	native "github.com/sailry/sailry-harness/sdk/native/node/api"
)

// WithModuleCallEnvironment returns ctx as a ModuleService.Call receives it
// from the Node, so a module's service can be called with a test Host.
func WithModuleCallEnvironment(ctx context.Context, host native.Host, projectPath string) context.Context {
	return moduleapi.WithCallEnvironment(ctx, host, projectPath)
}
