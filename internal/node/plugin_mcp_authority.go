package node

import (
	"context"
	"maps"
	"reflect"

	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Recheck target and secret identity on every MCP use, including builds
// that support only local or manually configured servers.
type connectorMCPAuthority struct {
	info     protocol.PluginInfo
	settings store.ResolvedPluginSettings
	server   string
	target   protocol.PluginMcpServer
	base     mcp.Launch
	launch   mcp.Launch
	identity any
}

func (node *Node) validateMCPAuthorization(ctx context.Context, capture connectorMCPAuthority) error {
	info, settings, configuration, err := node.capturedPluginMCP(ctx, plugins.PackageReference(capture.info), true)
	if err != nil {
		return err
	}
	allowed, configured := settings.MCPAllowed[capture.server]
	if !info.Summary.Enabled || info.Summary.Compatibility.Kind != "compatible" || configured && !allowed {
		return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "MCP server is unavailable"}
	}
	server, exists := configuration.Servers[capture.server]
	if !exists || !reflect.DeepEqual(server, capture.target) || !reflect.DeepEqual(settings.Secrets, capture.settings.Secrets) {
		return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "MCP credentials or destination changed"}
	}
	launch := capture.base
	launch.Env, launch.Headers = maps.Clone(launch.Env), maps.Clone(launch.Headers)
	identity, err := node.authorizeMCP(ctx, info, capture.server, &launch)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(identity, capture.identity) || !reflect.DeepEqual(launch.Env, capture.launch.Env) || !reflect.DeepEqual(launch.Headers, capture.launch.Headers) {
		return &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "MCP credentials changed"}
	}
	return nil
}
