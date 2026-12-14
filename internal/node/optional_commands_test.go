//go:build sailry_no_browser || sailry_no_computer

package node

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestDisabledAutomation(t *testing.T) {
	n := nodeFixture(t)
	ctx := t.Context()
	h := nodeModuleHost{node: n}
	unavailable := func(err error) {
		t.Helper()
		var f *protocol.Fault
		if !errors.As(err, &f) || f.Code != protocol.ErrorCodeUnavailable {
			t.Fatalf("expected unavailable, got %v", err)
		}
	}
	reject := func(kind string, data any) {
		t.Helper()
		a, err := n.Dispatch(ctx, n.ID(), protocol.NewRequest(n.ID(), protocol.Command{Kind: kind, Data: data}))
		if a.Completion != nil {
			t.Fatalf("admitted %s", kind)
		}
		unavailable(err)
	}
	if !browserCompiled {
		if h.ExternalBrowserAvailable() || h.BrowserAvailable(nil) || n.externalBrowserReady() {
			t.Fatal("disabled browser reported available")
		}
		reject("read_external_browser_settings", nil)
		reject("save_external_browser_settings", protocol.ExternalBrowserSettings{Enabled: true})
		reject("use_external_browser", protocol.CommandUseExternalBrowserPayload{Session: protocol.NewSessionID(), Worktree: protocol.NewWorktreeID(), Action: protocol.ExternalBrowserActionSnapshot, Arguments: []byte("{}")})
		reject("use_browser", protocol.CommandUseBrowserPayload{Session: protocol.NewSessionID(), Worktree: protocol.NewWorktreeID(), Action: protocol.BrowserAction{Kind: "back", Data: protocol.DefaultBrowserActionBackPayload()}})
		sub, err := n.Subscribe(ctx, n.ID(), protocol.Topic{Kind: "browser"})
		if sub != nil {
			_ = sub.Close()
			t.Fatal("browser subscription started")
		}
		unavailable(err)
		if tools, err := n.externalBrowserTools(ctx, nil); err != nil || len(tools) > 0 {
			t.Fatalf("external tools: %v %v", tools, err)
		}
		if tools, err := n.browserTools(ctx, nil); err != nil || len(tools) > 0 {
			t.Fatalf("browser tools: %v %v", tools, err)
		}
		_, err = h.ExternalBrowserTool(nil, moduleapi.ExternalBrowserToolConfig{})
		unavailable(err)
		_, err = h.BrowserTool(nil, moduleapi.BrowserToolConfig{})
		unavailable(err)
	}
	if !computerCompiled {
		reject("read_computer_settings", nil)
		reject("save_computer_settings", protocol.ComputerSettings{Enabled: true})
		reject("read_computer_permissions", nil)
		reject("request_computer_permission", protocol.CommandRequestComputerPermissionPayload{Permission: protocol.ComputerPermissionScreenCapture})
		if enabled, err := h.ComputerEnabled(ctx); err != nil || enabled {
			t.Fatalf("computer enabled: %v %v", enabled, err)
		}
		tools, err := h.ConnectComputerMCP(ctx, nil, moduleapi.CatalogSpec{})
		if len(tools) != 0 {
			t.Fatal("computer tools available")
		}
		unavailable(err)
		server := protocol.PluginMcpServer{Kind: "stdio", Data: &protocol.PluginMcpServerStdioPayload{Command: "${SAILRY_COMPUTER_USE}"}}
		_, err = n.prepareMCPLaunch(ctx, protocol.PluginInfo{}, store.ResolvedPluginSettings{}, "desktop", server)
		unavailable(err)
		if _, err := os.Stat(filepath.Join(n.profile.Ownership.Path, "modules", "computer")); !os.IsNotExist(err) {
			t.Fatalf("unexpected helper home: %v", err)
		}
	}
}
