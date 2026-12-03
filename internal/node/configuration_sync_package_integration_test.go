//go:build integration

package node

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestConfigurationSyncSharesVerifiedPackageAcrossUsers(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	scope := link.NetworkScope{Bind: "127.0.0.1:0"}
	start := func() *Node {
		n, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{Network: &scope, MCP: fixtureMCPOptions()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := n.Stop(context.Background()); err != nil {
				t.Error(err)
			}
		})
		return n
	}
	first, second, executor := start(), start(), start()
	p := installPluginFixture(t, first, "retained-mcp")
	installPluginFixture(t, second, p.Summary.Name)
	for _, source := range []*Node{first, second} {
		pairDesktopFixture(t, ctx, source, executor.Link(), link.PairingExecutor)
	}
	wait := func(source *Node, want bool) store.ConfigurationSyncPeer {
		t.Helper()
		var last store.ConfigurationSyncPeer
		for ctx.Err() == nil {
			last, _ = executor.readSyncPeer(ctx, source.ID(), "source")
			if last.Status == "failed" {
				t.Fatalf("package sync failed: %s", last.Failure)
			}
			if last.Status == "synced" {
				owned := store.WithUser(ctx, last.User)
				var current *protocol.PluginInfo
				err := executor.profile.Store.Node.Read(owned, func(db *sql.Conn) error {
					var err error
					current, err = store.ReadPlugin(owned, db, p.Summary.Name)
					return err
				})
				if err != nil {
					t.Fatal(err)
				}
				if want == (current != nil) {
					if current != nil && current.Summary.Digest != p.Summary.Digest {
						t.Fatal("installed package digest changed")
					}
					return last
				}
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for package=%t, state=%s, failure=%s", want, last.Status, last.Failure)
		return last
	}
	a, b := wait(first, true), wait(second, true)
	lease := leasePluginProgramFixture(t, executor, a.User.ID, p.Summary.Name)
	if a.User.ID == b.User.ID {
		t.Fatal("the two controllers share an executor user")
	}
	if err := executor.plugins.manager.VerifyPackage(ctx, plugins.PackageReference(p)); err != nil {
		t.Fatal(err)
	}
	if err := executor.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var count int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM plugin_packages WHERE digest=?", p.Summary.Digest).Scan(&count); err != nil {
			return err
		}
		if count != 1 {
			return errors.New("expected one shared package")
		}
		local, err := store.ReadPlugin(ctx, db, p.Summary.Name)
		if local != nil {
			return errors.New("executor's local user gained an installation")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// Failure before the inventory transaction must preserve the last complete mirror.
	var doc store.ConfigurationDocument
	if err := first.profile.Store.Node.Read(ctx, func(db *sql.Conn) error { var err error; doc, err = first.exportSyncDocument(ctx, db); return err }); err != nil {
		t.Fatal(err)
	}
	doc.Plugins[0].Signature[0] ^= 1
	if _, err := executor.stageSyncPackages(store.WithUser(ctx, a.User), a, doc); err == nil {
		t.Fatal("invalid package attestation accepted")
	}
	wait(first, true)
	if err := first.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		_, err := store.RemovePlugin(ctx, db, p.Summary.Name, p.Summary.Revision)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	first.configurationSyncChanged([]protocol.Event{{Kind: "plugin_removed", Data: protocol.EventPluginRemovedPayload{Name: p.Summary.Name}}})
	wait(first, false)
	wait(second, true)
	select {
	case <-lease.Process.Done():
		t.Fatal("removing a mirrored package stopped its admitted program")
	default:
	}
	if err := executor.plugins.manager.VerifyPackage(ctx, plugins.PackageReference(p)); err != nil {
		t.Fatal(err)
	}
}

func TestConfigurationSyncInstallsDocumentLargerThanOneFrame(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	scope := link.NetworkScope{Bind: "127.0.0.1:0"}
	mod := fixtureSyncModule{"fixture"}
	options := Options{Network: &scope, MCP: fixtureMCPOptions(), Assembly: moduleapi.Assembly{Modules: []moduleapi.Module{mod}}}
	source := systemNodeFixture(t, options)
	options.Headless = true
	executor := systemNodeFixture(t, options)
	settings := map[string]moduleapi.ConfigurationValue{}
	value := []byte(`"` + strings.Repeat("p", plugins.MaxValueBytes-2) + `"`)
	for i := 0; i <= protocol.MAX_FRAME_BYTES/len(value); i++ {
		settings[fmt.Sprintf("settings/%02d", i)] = moduleapi.ConfigurationValue{Value: value}
	}
	if err := source.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		return store.NewModuleConfigurationStore(ctx, db, mod.ID()).Replace("settings/", settings)
	}); err != nil {
		t.Fatal(err)
	}
	pairDesktopFixture(t, ctx, source, executor.Link(), link.PairingExecutor)
	var peer store.ConfigurationSyncPeer
	for ctx.Err() == nil {
		peer, _ = executor.readSyncPeer(ctx, source.ID(), "source")
		if peer.Status == "synced" && peer.Config != "" {
			break
		}
		ack, _ := source.readSyncPeer(ctx, executor.ID(), "executor")
		if ack.Status == "failed" {
			t.Fatal(ack.Failure)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := ctx.Err(); err != nil {
		t.Fatal("large document did not reach executor", err)
	}
	reply, err := source.readSyncDocument(ctx, executor.ID(), true)
	if err != nil || len(reply.Document) <= protocol.MAX_FRAME_BYTES {
		t.Fatal("expected a document larger than one frame", err)
	}
	reply.Configuration = strings.Repeat("0", 64)
	if _, err := executor.installSyncDocument(ctx, peer, reply); err == nil {
		t.Fatal("executor accepted a mismatched configuration fingerprint")
	}
	current, err := executor.readSyncPeer(ctx, source.ID(), "source")
	if err != nil || current.Config != peer.Config {
		t.Fatal("failed snapshot changed the installed fingerprint", err)
	}
	actor := store.WithUser(ctx, peer.User)
	if err := executor.profile.Store.Node.Read(actor, func(db *sql.Conn) error {
		installed, err := store.NewModuleConfigurationStore(actor, db, mod.ID()).Values("settings/")
		if err != nil {
			return err
		}
		if len(installed) != len(settings) {
			return fmt.Errorf("installed %d of %d records", len(installed), len(settings))
		}
		for key, want := range settings {
			if !bytes.Equal(want.Value, installed[key].Value) {
				return fmt.Errorf("incorrect installed value for %s", key)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
