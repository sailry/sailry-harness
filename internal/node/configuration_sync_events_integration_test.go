//go:build integration

package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestConfigurationSyncBroadcastWindow(t *testing.T) {
	for _, event := range []string{"plugin_values_changed", "credential_changed", "plugin_changed", "connections_changed"} {
		t.Run(event, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				peer := &syncPeerWorker{push: make(chan struct{}, 1)}
				w := &configurationSyncWorker{
					changed: make(chan struct{}, 1),
					workers: map[protocol.NodeID]*syncPeerWorker{{1}: peer},
				}
				n := &Node{ctx: ctx, syncRuntime: w}
				go n.watchConfigurationChanges()
				n.configurationSyncChanged([]protocol.Event{{Kind: event}})
				synctest.Wait()
				time.Sleep(time.Second)
				n.configurationSyncChanged([]protocol.Event{{Kind: event}})
				synctest.Wait()
				time.Sleep(time.Second - time.Nanosecond)
				synctest.Wait()
				if len(peer.push) != 0 {
					t.Fatal("a change was broadcast before its coalescing window elapsed")
				}
				time.Sleep(time.Nanosecond)
				synctest.Wait()
				select {
				case <-peer.push:
				default:
					t.Fatal("the executor was not scheduled two seconds after the first change")
				}
				time.Sleep(2 * time.Second)
				synctest.Wait()
				if len(peer.push) != 0 {
					t.Fatal("the second change produced a second broadcast")
				}
			})
		})
	}
}

func TestConfigurationSyncPushesCommittedEvents(t *testing.T) {
	ctx := t.Context()
	scope := link.NetworkScope{Bind: "127.0.0.1:0"}
	mod := fixtureSyncModule{"retained-mcp"}
	start := func() *Node {
		n, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "node"), Options{
			Network: &scope, MCP: fixtureMCPOptions(),
			Assembly: moduleapi.Assembly{Modules: []moduleapi.Module{mod}},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = n.Stop(context.Background()) })
		return n
	}
	source, executor := start(), start()
	p := installPluginFixture(t, source, mod.ID())
	ref := plugins.PackageReference(p)
	provider := forwardingProvider(t, source, "https://fixture.example.test/v1")
	pairDesktopFixture(t, ctx, source, executor.Link(), link.PairingExecutor)
	wait := func(t *testing.T, previous string, limit time.Duration) string {
		t.Helper()
		until := time.Now().Add(limit)
		for time.Now().Before(until) {
			local, err := source.readSyncPeer(ctx, executor.ID(), "executor")
			if err == nil && local.Status == "failed" {
				t.Fatal(local.Failure)
			}
			if err == nil && local.Status == "synced" && local.Config != "" && local.Config != previous {
				remote, err := executor.readSyncPeer(ctx, source.ID(), "source")
				if err == nil && remote.Status == "synced" && remote.Config == local.Config {
					return local.Config
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("executor did not apply and acknowledge the new fingerprint")
		return ""
	}
	last := wait(t, "", 30*time.Second)
	// The two-second notification window is followed by encrypted pull, commit and acknowledgement.
	const deadline = 2*time.Second + time.Second
	t.Run("plugin_pin", func(t *testing.T) {
		commandFixture(t, source, protocol.Command{Kind: "set_plugin_pinned", Data: &protocol.CommandSetPluginPinnedPayload{
			Name: p.Summary.Name, Pinned: true, ExpectedRevision: p.Summary.Revision,
		}})
		last = wait(t, last, deadline)
	})
	t.Run("plugin_values_changed", func(t *testing.T) {
		request := protocol.NewRequest(source.ID(), protocol.Command{Kind: "write_plugin_value", Data: &protocol.CommandWritePluginValuePayload{
			Key: "settings/display", Value: json.RawMessage(`"compact"`),
		}})
		scope := protocol.DefaultPluginContext()
		scope.Package = ref
		request.Plugin = &scope
		// Run the storage mutation that produces this event; the package fixture has no desktop write surface.
		var changes []protocol.Event
		err := source.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
			var err error
			_, changes, err = store.ExecutePluginStorageCommand(ctx, db, source.ID(), source.profile.Ownership.Path, source.ID(), request)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		source.pluginCommitted(changes, ctx, false)
		last = wait(t, last, deadline)
	})
	t.Run("credential_changed", func(t *testing.T) {
		// Isolate the credential event from the provider metadata event also emitted by save_provider.
		key := protocol.NewSecret("second-fixture-key")
		err := source.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
			_, _, err := store.ExecuteProviderCommand(ctx, db, source.ID(), protocol.NewRequest(source.ID(), protocol.Command{Kind: "save_provider", Data: &protocol.CommandSaveProviderPayload{
				Provider: provider, ExpectedRevision: provider.Revision, Secret: &key,
			}}), nil)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		source.pluginCommitted([]protocol.Event{{Kind: "credential_changed", Data: protocol.EventCredentialChangedPayload{Credential: *provider.Credential, Revision: 2}}}, ctx, false)
		last = wait(t, last, deadline)
	})
	t.Run("mcp_configuration", func(t *testing.T) {
		commandFixture(t, source, protocol.Command{Kind: "set_plugin_mcp_allowed", Data: &protocol.CommandSetPluginMcpAllowedPayload{Package: ref, Server: "server", Allowed: false}})
		wait(t, last, deadline)
	})
}
