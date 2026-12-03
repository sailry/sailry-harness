//go:build integration

package node

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestConfigurationSyncMirrorsIntoPairedUserIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	scope := link.NetworkScope{Bind: "127.0.0.1:0"}
	environment := process.NewEnvironment([]string{"PATH=/usr/bin:/bin"})
	start := func(name string) *Node {
		node, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), name), Options{Network: &scope, Environment: &environment, MCP: fixtureMCPOptions()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := node.Stop(context.Background()); err != nil {
				t.Error(err)
			}
		})
		return node
	}
	source, target := start("source"), start("target")
	if err := target.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		_, err := store.CreateUser(ctx, db, "Existing administrator")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	provider := forwardingProvider(t, source, "https://configuration.invalid/v1")
	pairDesktopFixture(t, ctx, source, target.Link(), link.PairingExecutor)
	address, err := target.Link().Address(ctx)
	if err != nil {
		t.Fatal(err)
	}
	connect := func(transport link.Transport) *client.Client {
		controller := client.New(transport)
		t.Cleanup(func() { _ = controller.Close() })
		if err := controller.Start(ctx); err != nil {
			t.Fatal(err)
		}
		return controller
	}
	local := connect(link.NewLocal(source.ID(), source.ID(), source))
	remote := connect(source.Link().Remote(address))
	wait := func(label string, ready func() bool) {
		t.Helper()
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		for !ready() {
			select {
			case <-ctx.Done():
				t.Fatalf("%s: %v", label, context.Cause(ctx))
			case <-ticker.C:
			}
		}
	}
	var follower protocol.ConfigurationFollowStatus
	wait("paired user", func() bool {
		var err error
		follower, err = remote.ReadConfigurationFollow(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return follower.User != nil && follower.Source != nil && *follower.Source == source.ID()
	})
	list := func(controller *client.Client) []protocol.ConversationProvider {
		t.Helper()
		output, err := controller.Do(ctx, protocol.Command{Kind: "list_providers"})
		if err != nil {
			t.Fatal(err)
		}
		values, ok := dispatchPayload[[]protocol.ConversationProvider](output.Data)
		if !ok {
			t.Fatal("provider listing has an invalid payload")
		}
		return values
	}
	wait("provider synchronization", func() bool {
		status, err := local.ReadConfigurationFollow(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, report := range status.Targets {
			if report.Host != target.ID() {
				continue
			}
			if report.Status == "failed" {
				t.Fatalf("initial sync failed: %v", report.Error)
			}
			if report.Status == "synced" && len(report.ConfigurationFingerprint) == 64 && len(report.PluginFingerprint) == 64 {
				return true
			}
		}
		return false
	})
	values := list(remote)
	if len(values) != 1 || values[0].Name != provider.Name || values[0].Credential == nil || values[0].Credential.Node != target.ID() {
		t.Fatalf("executor provider/credential ownership = %+v", values)
	}
	if got := list(connect(link.NewLocal(target.ID(), target.ID(), target))); len(got) != 0 {
		t.Fatalf("executor local account contains mirrored providers: %+v", got)
	}
	_, err = local.Do(ctx, protocol.Command{Kind: "remove_provider", Data: &protocol.CommandRemoveProviderPayload{Provider: provider.ID, ExpectedRevision: provider.Revision}})
	if err != nil {
		t.Fatal(err)
	}
	wait("provider deletion broadcast", func() bool { return len(list(remote)) == 0 })
}
