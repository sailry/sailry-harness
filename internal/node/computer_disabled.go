//go:build sailry_no_computer

package node

import (
	"context"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/computerlaunch"
	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const computerCompiled = false

type computerState struct{}

func computerCommand(string) bool { return false }
func (*Node) dispatchComputer(context.Context, protocol.NodeID, protocol.Request) (link.Admission, error) {
	return link.Admission{}, computerUnavailable()
}
func (*Node) nativeComputerAvailable() (bool, string)                                         { return false, computerUnavailable().Message }
func (*Node) shutdownComputerOverlay()                                                        {}
func (*Node) stopNativeComputerOverlay()                                                      {}
func (*Node) retainComputerOverlay(string, ...context.Context)                                {}
func (*Node) startComputer(protocol.PluginInfo, protocol.PluginMcpServer, *mcp.Configuration) {}
func computerServer(server protocol.PluginMcpServer) bool {
	stdio, ok := server.Data.(*protocol.PluginMcpServerStdioPayload)
	return ok && stdio != nil && stdio.Command == computerlaunch.Token
}
func (nodeModuleHost) ComputerEnabled(context.Context) (bool, error) { return false, nil }
func (nodeModuleHost) checkComputerEnabled(context.Context) error    { return computerUnavailable() }
func (nodeModuleHost) ConnectComputerMCP(context.Context, *store.AgentInvocation, moduleapi.CatalogSpec) ([]engine.Tool, error) {
	return nil, computerUnavailable()
}
