//go:build integration

package node

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestConfigurationSyncReconcilesOfflineRoleProviderAndMCP(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	scope := link.NetworkScope{Bind: "127.0.0.1:0"}
	environment := process.NewEnvironment([]string{"PATH=" + t.TempDir()})
	start := func(dir string) *Node {
		n, err := StartWithOptions(ctx, dir, Options{Network: &scope, Environment: &environment, MCP: fixtureMCPOptions()})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	source := start(filepath.Join(t.TempDir(), "desktop"))
	defer source.Stop(context.Background())
	hostDir := filepath.Join(t.TempDir(), "executor")
	host := start(hostDir)
	defer func() { _ = host.Stop(context.Background()) }()
	role := protocol.DefaultRoleProfile()
	role.Key, role.Name, role.ID, role.Instructions = "reviewer", "Reviewer", protocol.NewRoleID(), "Initial prompt"
	saveRole := func() {
		role = commandFixture(t, source, protocol.Command{Kind: "put_role", Data: protocol.CommandPutRolePayload{Role: role, ExpectedRevision: role.Revision}}).Data.(protocol.RoleProfile)
	}
	saveRole()
	pairDesktopFixture(t, ctx, source, host.Link(), link.PairingExecutor)
	wait := func(previous string) store.ConfigurationSyncPeer {
		t.Helper()
		var last store.ConfigurationSyncPeer
		for ctx.Err() == nil {
			last, _ = host.readSyncPeer(ctx, source.ID(), "source")
			if last.Status == "synced" && last.Config != "" && last.Config != previous {
				return last
			}
			if last.Status == "failed" {
				t.Fatalf("sync failed: %s", last.Failure)
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for reconnect, status=%q", last.Status)
		return last
	}
	initial := wait("")
	if err := host.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	role.Instructions = "Updated while offline"
	saveRole()
	provider := forwardingProvider(t, source, "https://offline-provider.example.test/v1")
	packageInfo := installPluginFixture(t, source, "retained-mcp")
	const serverName = "mcp-offline"
	const missing = "npx-fixture-unavailable"
	commandFixture(t, source, protocol.Command{Kind: "install_mcp", Data: protocol.CommandInstallMcpPayload{Name: serverName, Definition: protocol.PluginMcpDefinition{Kind: "stdio", Data: &protocol.PluginMcpDefinitionStdioPayload{Command: missing, Args: []string{"serve"}, Env: []string{}}}}})

	host = start(hostDir)
	reconnected := wait(initial.Config)
	if initial.User.ID != reconnected.User.ID || initial.Packages == reconnected.Packages {
		t.Fatal("reconnect did not retain its user and replace its package fingerprint")
	}
	actor := store.WithUser(ctx, reconnected.User)
	providerList := dispatchFixture(t, host, source.ID(), protocol.NewRequest(host.ID(), protocol.Command{Kind: "list_providers"}))
	if providerList.Fault != nil {
		t.Fatal(providerList.Fault)
	}
	providers, ok := dispatchPayload[[]protocol.ConversationProvider](providerList.Output.Data)
	if !ok || !slices.ContainsFunc(providers, func(p protocol.ConversationProvider) bool { return p.Name == provider.Name }) {
		t.Fatal("offline provider was lost")
	}
	var info *protocol.PluginInfo
	if err := host.profile.Store.Node.Read(actor, func(db *sql.Conn) error {
		roles, err := store.ReadRoles(actor, db)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(roles, func(r protocol.RoleProfile) bool { return r.Key == role.Key && r.Instructions == role.Instructions }) {
			t.Fatal("offline role edit was lost")
		}
		p, err := store.ReadPlugin(actor, db, packageInfo.Summary.Name)
		if err != nil {
			return err
		}
		if p == nil || p.Summary.Digest != packageInfo.Summary.Digest {
			t.Fatal("offline plugin was lost")
		}
		info, err = store.ReadPlugin(actor, db, serverName)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if info == nil || info.McpSource == nil {
		t.Fatal("the standalone MCP definition was lost")
	}
	if err := host.projectPluginMCP(actor, info); err != nil {
		t.Fatal(err)
	}
	if len(info.Mcp) != 1 || info.Mcp[0].Availability != protocol.PluginMcpAvailabilityUnavailable || info.Mcp[0].Runtime == nil || info.Mcp[0].Runtime.Fault == nil || !strings.Contains(info.Mcp[0].Runtime.Fault.Message, missing) {
		t.Fatal("the unavailable MCP runtime did not identify the missing command", info.Mcp)
	}
	if err := host.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		local, err := store.ReadPlugin(ctx, db, serverName)
		if local != nil {
			t.Fatal("MCP was installed for the wrong user")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
