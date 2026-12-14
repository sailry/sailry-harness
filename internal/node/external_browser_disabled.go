//go:build sailry_no_browser

package node

import (
	"context"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const browserCompiled = false

type externalBrowserOptions struct{}
type externalBrowserState struct{}

func (*Node) initExternalBrowser(context.Context, Options) {}
func (*Node) shutdownExternalBrowser()                     {}
func (*Node) externalBrowserReady() bool                   { return false }
func (*Node) externalBrowserEvents([]protocol.Event)       {}
func (*Node) externalBrowserTools(context.Context, *store.AgentInvocation) ([]engine.Tool, error) {
	return nil, nil
}
func (*Node) dispatchExternalBrowser(context.Context, protocol.NodeID, protocol.Request, []byte) (link.Admission, error) {
	return link.Admission{}, browserUnavailable()
}
func (nodeModuleHost) ExternalBrowserAvailable() bool                       { return false }
func (nodeModuleHost) ExternalBrowserEnabled(context.Context) (bool, error) { return false, nil }
func (nodeModuleHost) checkExternalBrowserEnabled(context.Context) error    { return browserUnavailable() }
func (nodeModuleHost) ExternalBrowserCloseOnCancel(context.Context, protocol.SessionID) func() error {
	return func() error { return nil }
}
func (nodeModuleHost) ExternalBrowserTool(*store.AgentInvocation, moduleapi.ExternalBrowserToolConfig) (engine.Tool, error) {
	return engine.Tool{}, browserUnavailable()
}
