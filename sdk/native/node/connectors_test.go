package node_test

import (
	"context"
	"net/http"
	"testing"

	sdknode "github.com/sailry/sailry-harness/sdk/native/node"
	sdkprotocol "github.com/sailry/sailry-harness/sdk/native/protocol"
	"github.com/sailry/sailry-harness/sdk/sdktest"
)

// TestConnectorSDKSurfaceCompiles verifies downstream products can discover
// connector accounts and invoke Host.ConnectorHTTP using only sdk/native/*
// imports without touching internal/*.
func TestConnectorSDKSurfaceCompiles(t *testing.T) {
	t.Parallel()

	var _ func(sdknode.Host, context.Context) ([]sdknode.ConnectorAccountSummary, error) = sdknode.Host.ListConnectorAccounts
	var _ func(sdknode.Host, context.Context, sdkprotocol.ConnectorAccountID, sdknode.HTTPRequest) (sdknode.HTTPResponse, error) = sdknode.Host.ConnectorHTTP
	var _ func(sdktest.Access, http.RoundTripper) func() = sdktest.Access.SetConnectorHTTPTransport
	var _ func(sdktest.Access, context.Context, sdkprotocol.ConnectorKind, string, string, string) (sdkprotocol.ConnectorAccountID, error) = sdktest.Access.ConnectBuiltInSecretAccount

	id := sdkprotocol.NewConnectorAccountID()
	if parsed, err := sdkprotocol.ParseConnectorAccountID(id.String()); err != nil || parsed != id {
		t.Fatalf("ParseConnectorAccountID round-trip failed: %v, %v", parsed, err)
	}
	summary := sdkprotocol.DefaultConnectorAccountSummary()
	summary.ID = id
	summary.Kind = sdkprotocol.ConnectorKindGitHub
	summary.Method = sdkprotocol.PluginConnectorKindSecret
	summary.State = sdkprotocol.PluginConnectorStateConnected
	if summary.Kind != "github" || sdkprotocol.ConnectorKindSentry != "sentry" {
		t.Fatalf("unexpected connector kind constants: %q, %q", summary.Kind, sdkprotocol.ConnectorKindSentry)
	}
	if sdknode.ConnectorHTTPDefaultTimeout <= 0 || sdknode.ConnectorHTTPMaxTimeout < sdknode.ConnectorHTTPDefaultTimeout ||
		sdknode.ConnectorHTTPMaxRequestBytes != 1<<20 || sdknode.ConnectorHTTPMaxResponseBytes != 2<<20 {
		t.Fatal("unexpected connector HTTP limit constants")
	}
}
