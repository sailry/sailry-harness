package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type pluginProductModule string

func (module pluginProductModule) ID() string             { return string(module) }
func (pluginProductModule) ReplacesPlugins() []string     { return nil }
func (pluginProductModule) Catalog() []moduleapi.ToolMeta { return nil }
func (pluginProductModule) ToolsForTurn(context.Context, moduleapi.Host, *store.AgentInvocation) ([]engine.Tool, error) {
	return nil, nil
}

type catalogProductModule struct{ pluginProductModule }

func (catalogProductModule) Catalog() []moduleapi.ToolMeta {
	return []moduleapi.ToolMeta{{Name: "read_file"}}
}

type replacingProductModule struct {
	id       string
	replaces []string
}

func (m replacingProductModule) ID() string                { return m.id }
func (m replacingProductModule) ReplacesPlugins() []string { return m.replaces }
func (replacingProductModule) Catalog() []moduleapi.ToolMeta {
	return nil
}
func (replacingProductModule) ToolsForTurn(context.Context, moduleapi.Host, *store.AgentInvocation) ([]engine.Tool, error) {
	return nil, nil
}

func TestPluginProductUsesAvailableModuleServices(t *testing.T) {
	t.Parallel()
	assembly := moduleapi.Assembly{Modules: []moduleapi.Module{
		catalogProductModule{"files"}, pluginProductModule("ssh"), pluginProductModule("databases"),
		pluginProductModule("git"), pluginProductModule("worktrees"), pluginProductModule("terminal"), pluginProductModule("no-runtime"),
	}}
	owner := &Node{productID: "code", ctx: context.Background(), modules: assembly}
	runtime := owner.pluginRuntime()
	if runtime.ProductID != "code" || !slices.Equal(runtime.Modules, []string{"files"}) {
		t.Fatalf("uninitialized services were declared available: %+v", runtime)
	}
	foreign := plugins.WithRuntime(t.Context(), plugins.Runtime{ProductID: "harness", Modules: []string{"ssh"}})
	ctx := owner.commandContext(commandJob{scope: foreign})
	if actual := plugins.RuntimeFromContext(ctx); actual.ProductID != "code" || !slices.Equal(actual.Modules, []string{"files"}) {
		t.Fatalf("admitted command inherited caller runtime: %+v", actual)
	}
}

// Over 1 s: starts Nodes and verifies the selected embedded package captures.
func TestPluginProductDefaultsAndBackgroundAdmission(t *testing.T) {
	t.Parallel()
	for _, scenario := range []struct {
		name     string
		defaults []plugins.DefaultPackage
		want     int
	}{
		{"platform nil", nil, 0},
		{"explicit empty", []plugins.DefaultPackage{}, 0},
		{"incompatible default", []plugins.DefaultPackage{{Name: "files", Enabled: true}, {Name: "ssh", Enabled: true}}, 1},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			assembly := moduleapi.Assembly{BundledDefaults: scenario.defaults, BundledPackages: pluginFixtureBundles(), Modules: []moduleapi.Module{catalogProductModule{"files"}, pluginProductModule("ssh")}}
			owner, err := StartWithOptions(t.Context(), filepath.Join(t.TempDir(), "profile"), Options{ProductID: "code", Assembly: assembly, MCP: fixtureMCPOptions()})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := owner.Stop(context.Background()); err != nil {
					t.Error(err)
				}
			})
			snapshot, err := owner.Snapshot(t.Context())
			if err != nil || len(snapshot.Plugins) != scenario.want {
				t.Fatalf("defaults=%+v inventory=%+v err=%v", scenario.defaults, snapshot.Plugins, err)
			}
			foreign := plugins.WithRuntime(t.Context(), plugins.Runtime{ProductID: "harness", Modules: []string{"files", "ssh"}})
			request := protocol.NewRequest(owner.ID(), protocol.Command{Kind: "install_bundled_plugin", Data: protocol.CommandInstallBundledPluginPayload{Name: "ssh"}})
			accepted, err := owner.Dispatch(foreign, owner.ID(), request)
			if err != nil {
				t.Fatal(err)
			}
			select {
			case result := <-accepted.Completion:
				if result.Fault == nil {
					t.Fatal("background installation used the caller's unavailable SSH service")
				}
			case <-t.Context().Done():
				t.Fatal(t.Context().Err())
			}
			if runtime := plugins.RuntimeFromContext(owner.ctx); runtime.ProductID != "code" || !slices.Equal(runtime.Modules, []string{"files"}) {
				t.Fatalf("Node background context lost actual runtime: %+v", runtime)
			}
		})
	}
}

func TestPluginProductPreservesRemovedDefaultInventory(t *testing.T) {
	t.Parallel()
	owner, err := StartWithOptions(t.Context(), filepath.Join(t.TempDir(), "profile"), Options{ProductID: "harness", Assembly: moduleapi.Assembly{BundledDefaults: []plugins.DefaultPackage{}, BundledPackages: pluginFixtureBundles()}, MCP: fixtureMCPOptions()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := owner.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	legacy := t.Context()
	info, err := owner.plugins.manager.InstallBundled(legacy, "ssh")
	if err != nil {
		t.Fatal(err)
	}
	var user protocol.User
	if err := owner.profile.Store.Node.Write(legacy, func(db *sql.Conn) error {
		var err error
		user, err = store.LocalUser(legacy, db)
		if err != nil {
			return err
		}
		info, err = store.InstallPlugin(legacy, db, info, 0, true)
		if err != nil {
			return err
		}
		_, err = store.WritePluginValue(legacy, db, plugins.PackageReference(info), "preserved", json.RawMessage(`"keep"`), 0, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := owner.InitializeUserPlugins(t.Context(), user); err != nil {
		t.Fatal(err)
	}
	if err := owner.profile.Store.Node.Read(owner.ctx, func(db *sql.Conn) error {
		current, err := store.ReadPlugin(owner.ctx, db, "ssh")
		if err != nil || current == nil || current.Summary.Digest != info.Summary.Digest || current.Summary.Revision != info.Summary.Revision ||
			current.Summary.SettingsRevision != info.Summary.SettingsRevision || !current.Summary.Enabled || current.Summary.Compatibility.Kind != "unsupported" {
			return fmt.Errorf("removed default changed saved choice: %+v %v", current, err)
		}
		value, err := store.ReadPluginValue(legacy, db, plugins.PackageReference(info), "preserved")
		if err != nil || !value.Present || string(value.Value) != `"keep"` {
			return fmt.Errorf("removed default lost data: %+v %v", value, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestStartupAutoUninstallsPluginSupersededByNativeModule(t *testing.T) {
	t.Parallel()
	profileDir := filepath.Join(t.TempDir(), "profile")

	// 1. Start without any replacing native module and install the "files" plugin.
	initial, err := StartWithOptions(t.Context(), profileDir, Options{
		ProductID: "code",
		Assembly: moduleapi.Assembly{
			BundledDefaults: []plugins.DefaultPackage{{Name: "files", Enabled: true}},
			BundledPackages: pluginFixtureBundles(),
			Modules:         []moduleapi.Module{catalogProductModule{"files"}},
		},
		MCP: fixtureMCPOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	snap1, err := initial.Snapshot(t.Context())
	if err != nil || len(snap1.Plugins) != 1 || snap1.Plugins[0].Name != "files" {
		t.Fatalf("expected files plugin installed initially, got %+v (err=%v)", snap1.Plugins, err)
	}
	replaces := []string{"files"}
	for _, item := range []struct{ name, origin, updates string }{
		{"market-fixture", "online", "official"},
		{"directory-fixture", "directory", ""},
		{"upload-fixture", "archive", ""},
		{"repository-fixture", "online", "online"},
	} {
		replaces = append(replaces, item.name)
		info := trustPackageFixture(t, initial, item.name, "1.0.0", "")
		origin := protocol.PluginOrigin{Kind: item.origin}
		if item.origin == "online" {
			repo := "https://example.test/fixtures/repository.git"
			if item.updates == "official" {
				repo = plugins.OfficialRepository + ".git"
			}
			origin.Data = protocol.PluginOriginOnlinePayload{Source: protocol.PluginSkillsResolved{Repository: repo, GitRef: "main", Commit: strings.Repeat("a", 40)}, Path: item.name}
		}
		info.Origin = &origin
		switch item.updates {
		case "official":
			info.UpdateSource = &protocol.PluginOrigin{Kind: "official"}
		case "online":
			info.UpdateSource = &origin
		}
		recordTrustPackage(t, initial, initial.pluginContext(t.Context()), info, 0)
	}
	if err := initial.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Restart with a native module claiming all package names.
	restarted, err := StartWithOptions(t.Context(), profileDir, Options{
		ProductID: "code",
		Assembly: moduleapi.Assembly{
			BundledDefaults: []plugins.DefaultPackage{},
			BundledPackages: pluginFixtureBundles(),
			Modules:         []moduleapi.Module{replacingProductModule{id: "files", replaces: replaces}},
		},
		MCP: fixtureMCPOptions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := restarted.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	snap2, err := restarted.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, info := range snap2.Plugins {
		names = append(names, info.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"directory-fixture", "repository-fixture", "upload-fixture"}) {
		t.Fatalf("packages retained after native replacement = %v", names)
	}
}

func TestReplicaPluginInventoryKeepsDesktopSelection(t *testing.T) {
	ctx := t.Context()
	node := systemNodeFixture(t, Options{ProductID: "code", MCP: fixtureMCPOptions(), Assembly: moduleapi.Assembly{
		BundledDefaults: []plugins.DefaultPackage{{Name: "files", Enabled: true}},
		BundledPackages: pluginFixtureBundles(),
		Modules:         []moduleapi.Module{replacingProductModule{id: "files", replaces: []string{"selected-fixture"}}},
	}})
	peer := protocol.NodeID{72}
	var user protocol.User
	if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		if err := store.PairPeerIdentity(ctx, db, node.ID(), peer, link.DirectionController, true); err != nil {
			return err
		}
		var err error
		user, err = store.CallerUser(ctx, db, node.ID(), peer)
		if err != nil {
			return err
		}
		return store.GrantConfigurationSync(ctx, db, node.ID(), peer, link.DirectionController)
	}); err != nil {
		t.Fatal(err)
	}
	actor := store.WithUser(ctx, user)
	info := trustPackageFixture(t, node, "selected-fixture", "1.0.0", "")
	info.Origin = &protocol.PluginOrigin{Kind: "bundled"}
	recordTrustPackage(t, node, actor, info, 0)
	if err := node.InitializeUserPlugins(ctx, user); err != nil {
		t.Fatal(err)
	}
	if err := node.profile.Store.Node.Read(actor, func(db *sql.Conn) error {
		installed, err := store.ReadPlugins(actor, db)
		if err == nil && (len(installed) != 1 || installed[0].Name != info.Summary.Name) {
			return fmt.Errorf("executor initialization changed the mirrored inventory: %+v", installed)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
