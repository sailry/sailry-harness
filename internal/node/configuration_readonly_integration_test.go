//go:build integration

package node

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	memorynode "github.com/sailry/sailry-harness/modules/memory/node"
)

type settingsServiceFixture struct{ profileEventServiceFixture }

func (*settingsServiceFixture) RegisteredCommands() map[string]moduleapi.CommandPolicy {
	return map[string]moduleapi.CommandPolicy{"set_preferences": {ConfigurationWrite: true}, "update_task": {}}
}

func TestConfigurationSyncReadOnlyFollowsPrincipalAndNodeMode(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	scope := link.NetworkScope{Bind: "127.0.0.1:0"}
	start := func(headless bool) *Node {
		svc := &settingsServiceFixture{}
		svc.serviceTestModule = "fixture/settings"
		svc.allowProfile = true
		svc.close = func() error { return nil }
		svc.open = func(context.Context, string) (moduleapi.ModuleService, error) { return svc, nil }
		ordinary := &profileEventServiceFixture{allowProfile: true}
		ordinary.serviceTestModule = "fixture/ordinary"
		ordinary.close = func() error { return nil }
		ordinary.open = func(context.Context, string) (moduleapi.ModuleService, error) { return ordinary, nil }
		assembly := moduleapi.Assembly{Modules: []moduleapi.Module{svc, ordinary, memorynode.Module()}}
		n, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "node"), Options{Assembly: assembly, Network: &scope, Headless: headless, MCP: fixtureMCPOptions()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = n.Stop(context.Background()) })
		return n
	}
	desk, dual, host := start(false), start(false), start(true)
	pairDesktopFixture(t, ctx, desk, dual.Link(), link.PairingExecutor)
	for _, f := range []struct {
		node     *Node
		actor    protocol.NodeID
		readOnly bool
	}{
		{desk, desk.ID(), false}, {dual, dual.ID(), false}, {dual, desk.ID(), true}, {host, host.ID(), true},
	} {
		check := func(command protocol.Command, wantWrite bool) {
			t.Helper()
			_, err := f.node.authorizeCommand(ctx, f.actor, protocol.NewRequest(f.node.ID(), command))
			var fault *protocol.Fault
			if f.readOnly && wantWrite {
				if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodePermissionDenied || fault.Message != "change executor settings on the paired desktop" {
					t.Fatalf("%s (%v): expected configuration denial, got %v", command.Kind, command.Data, err)
				}
			} else if err != nil {
				t.Fatalf("%s (%v): unexpected authorization failure: %v", command.Kind, command.Data, err)
			}
		}
		for _, kind := range []string{"put_role", "save_provider", "import_configuration", "install_plugin", "start_connector_login", "save_plugin_mcp", "save_memory_settings"} {
			check(protocol.Command{Kind: kind}, true)
		}
		for _, kind := range []string{"list_providers", "read_project_catalog", "list_project_task_work", "read_memory_catalog", "write_plugin_value", "save_network_settings", "save_power_settings"} {
			check(protocol.Command{Kind: kind}, false)
		}
		for _, action := range []struct {
			module, name string
			write        bool
		}{{"fixture/settings", "set_preferences", true}, {"fixture/settings", "update_task", false}, {"fixture/ordinary", "set_preferences", false}} {
			check(protocol.Command{Kind: protocol.CallNativeModule, Data: &protocol.NativeModuleCall{Module: action.module, Action: action.name, Scope: protocol.NativeModuleScopeProfile, ReadOnly: true}}, action.write)
		}
	}
}
