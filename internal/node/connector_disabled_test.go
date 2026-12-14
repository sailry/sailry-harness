//go:build sailry_no_connectors

package node

import (
	"errors"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestDisabledConnectors(t *testing.T) {
	ctx := t.Context()
	n := nodeFixture(t)
	h := nodeModuleHost{node: n}
	rejected := func(err error) {
		t.Helper()
		var fault *protocol.Fault
		if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeUnavailable {
			t.Fatalf("expected unavailable, got %v", err)
		}
	}
	if n.auth.cli != nil || n.auth.consents != nil {
		t.Fatal("connector caches initialized")
	}
	for _, kind := range []string{"list_connections", "list_connector_types"} {
		a, err := n.Dispatch(ctx, n.ID(), protocol.NewRequest(n.ID(), protocol.Command{Kind: kind}))
		if a.Completion != nil {
			t.Fatalf("unexpected admission for %s", kind)
		}
		rejected(err)
	}
	for _, topic := range []protocol.Topic{{Kind: "connections"}, {Kind: "connector_login", Data: protocol.NewRequestID()}} {
		s, err := n.Subscribe(ctx, n.ID(), topic)
		if s != nil {
			_ = s.Close()
			t.Fatalf("unexpected subscription for %s", topic.Kind)
		}
		rejected(err)
	}
	_, err := h.ListConnectorAccounts(ctx)
	rejected(err)
	_, err = h.ConnectorHTTP(ctx, protocol.ConnectorAccountID{}, moduleapi.HTTPRequest{})
	rejected(err)
	if key, err := n.processCredential(ctx, "https://fixture.invalid", []protocol.ConnectorKind{protocol.ConnectorKindGitHub}); err != nil || key != nil {
		t.Fatalf("process credentials: %v, %v", key, err)
	}
	id := "required"
	_, err = n.authorizePluginHTTP(ctx, protocol.Request{}, protocol.PluginInfo{}, protocol.PluginHttpRequest{Connector: &id}, plugins.HTTPInput{})
	rejected(err)
	if _, err = n.authorizePluginHTTP(ctx, protocol.Request{}, protocol.PluginInfo{}, protocol.PluginHttpRequest{}, plugins.HTTPInput{}); err != nil {
		t.Fatal(err)
	}

	info := protocol.PluginInfo{Extension: &protocol.PluginExtension{Connectors: []protocol.PluginConnectorDeclaration{{
		ID: id, Auth: []protocol.PluginConnectorAuth{{Kind: "mcp_oauth", Data: protocol.PluginConnectorAuthMcpOauthPayload{Server: id}}},
	}}}}
	_, err = n.authorizeMCP(ctx, info, id, &mcp.Launch{})
	rejected(err)
	if _, err = n.authorizeMCP(ctx, info, "local", &mcp.Launch{}); err != nil {
		t.Fatalf("local MCP unavailable: %v", err)
	}
}
