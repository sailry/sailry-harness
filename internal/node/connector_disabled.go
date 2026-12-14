//go:build sailry_no_connectors

package node

import (
	"context"
	"database/sql"

	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type connectorCachedCLI struct{}

func (*Node) prepareConnectorCommand(_ context.Context, _ protocol.NodeID, request protocol.Request) (protocol.Output, bool, error) {
	if connectorCommand(request.Command.Kind) {
		return protocol.Output{}, true, connectorsUnavailable()
	}
	return protocol.Output{}, false, nil
}
func connectorMutation(string) bool { return false }
func (*Node) mutateAuthCommand(_ context.Context, _ *sql.Conn, _ protocol.NodeID, request protocol.Request) (protocol.Output, []protocol.Event, bool, error) {
	if connectorCommand(request.Command.Kind) {
		return protocol.Output{}, nil, true, connectorsUnavailable()
	}
	return protocol.Output{}, nil, false, nil
}
func (*Node) connectorConnections(context.Context, bool) ([]protocol.PluginConnectorConnection, error) {
	return nil, connectorsUnavailable()
}
func (*Node) listConnectorAccounts(context.Context) ([]moduleapi.ConnectorAccountSummary, error) {
	return nil, connectorsUnavailable()
}
func (*Node) connectorHTTP(context.Context, protocol.ConnectorAccountID, moduleapi.HTTPRequest) (moduleapi.HTTPResponse, error) {
	return moduleapi.HTTPResponse{}, connectorsUnavailable()
}
func (*Node) connectorAccess(context.Context, store.ConnectorRecord, protocol.PluginConnectorDeclaration) (*protocol.Secret, error) {
	return nil, connectorsUnavailable()
}
func (*Node) refreshSyncCLIGrants(context.Context, protocol.NodeID) error { return nil }
func (*Node) processCredential(context.Context, string, []protocol.ConnectorKind) (*moduleapi.ProcessCredential, error) {
	return nil, nil
}

// Standalone plugin HTTP and MCP calls keep their ordinary checks and
// settings. Never fall back to an anonymous request for a required account.
func (*Node) authorizePluginHTTP(_ context.Context, _ protocol.Request, _ protocol.PluginInfo, input protocol.PluginHttpRequest, prepared plugins.HTTPInput) (plugins.HTTPInput, error) {
	if input.Connector != nil || input.Connection != nil {
		return plugins.HTTPInput{}, connectorsUnavailable()
	}
	return prepared, nil
}
func (*Node) authorizeMCP(_ context.Context, info protocol.PluginInfo, name string, _ *mcp.Launch) (any, error) {
	if connectorAvailability(info, store.ConnectorDeclarations(info), nil, name) != protocol.PluginMcpAvailabilityAvailable {
		return nil, connectorsUnavailable()
	}
	return []any{}, nil
}

func (*Node) runConnectorCLI(context.Context, protocol.PluginConnectorAuthLocalCliPayload, []string) ([]byte, error) {
	return nil, connectorsUnavailable()
}
