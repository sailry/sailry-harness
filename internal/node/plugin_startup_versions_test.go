package node

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRetiredProgressKeepsCapturedPackage(t *testing.T) {
	t.Parallel()
	node := bundledFixtureNode(t)
	ctx := t.Context()
	info, err := node.plugins.manager.InstallBundled(ctx, "progress")
	if err != nil {
		t.Fatal(err)
	}
	var user protocol.User
	var reference protocol.PluginReference
	if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		user, err = store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		saved, err := store.InstallPlugin(ctx, db, info, 0, true)
		reference = plugins.PackageReference(saved)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := node.InitializeUserPlugins(ctx, user); err != nil {
		t.Fatal(err)
	}
	if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		current, err := store.ReadPlugin(ctx, db, "progress")
		if err != nil || current != nil {
			return fmt.Errorf("progress remained installed after retirement: %v, %v", current != nil, err)
		}
		captured, err := store.ResolvePluginInfo(ctx, db, reference)
		if err != nil || captured.Summary.Digest != reference.Digest {
			return fmt.Errorf("retirement lost the captured progress manifest: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRetiredMarketplaceInstallations(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name, origin string
		retired      bool
	}{
		{"goals", "bundled", true},
		{"goals", "official", true},
		{"activity-board", "official", true},
		{"goals", "directory", false},
		{"activity-board", "online", false},
		{"progress", "official", false}, // Only the bundled version was retired.
	} {
		t.Run(row.name+"/"+row.origin, func(t *testing.T) {
			node := bundledFixtureNode(t)
			ctx := node.pluginContext(t.Context())
			info := trustPackageFixture(t, node, row.name, "0.1.0", "")
			switch row.origin {
			case "bundled":
				info.Origin = &protocol.PluginOrigin{Kind: "bundled"}
			case "official", "online":
				repo := "https://example.test/other.git"
				if row.origin == "official" {
					repo = plugins.OfficialRepository + ".git"
				}
				info.Origin = &protocol.PluginOrigin{Kind: "online", Data: protocol.PluginOriginOnlinePayload{
					Source: protocol.PluginSkillsResolved{Repository: repo, GitRef: "main", Commit: strings.Repeat("a", 40)},
					Path:   row.name,
				}}
				info.UpdateSource = info.Origin
				if row.origin == "official" {
					info.UpdateSource = &protocol.PluginOrigin{Kind: "official"}
				}
			}
			saved := recordTrustPackage(t, node, ctx, info, 0)
			ref := plugins.PackageReference(saved)
			var user protocol.User
			if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
				var err error
				user, err = store.LocalUser(ctx, db)
				if err != nil {
					return err
				}
				_, err = store.WritePluginValue(ctx, db, ref, "history", []byte(`["saved"]`), 0, nil)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := node.InitializeUserPlugins(ctx, user); err != nil {
					t.Fatal(err)
				}
			}
			if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
				current, err := store.ReadPlugin(ctx, db, row.name)
				if err != nil {
					return err
				}
				if (current == nil) != row.retired || current != nil && !reflect.DeepEqual(current.Summary, saved.Summary) {
					return fmt.Errorf("unexpected inventory after retirement for %s from %s", row.name, row.origin)
				}
				value, err := store.ReadPluginValue(ctx, db, ref, "history")
				if err != nil || string(value.Value) != `["saved"]` {
					return fmt.Errorf("history no longer resolves for captured %s: %v", row.name, err)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPinnedBundledVersionSurvivesInitialization(t *testing.T) {
	t.Parallel()
	node := bundledFixtureNode(t,
		plugins.DefaultPackage{Name: "reminders", Enabled: true},
		plugins.DefaultPackage{Name: "brief", Enabled: true},
	)
	ctx := t.Context()
	const name = "reminders"
	const removedName = "brief"
	source := t.TempDir()
	manifest := `{"$schema":"` + plugins.ManifestSchema + `","name":"` + name + `","version":"0.0.0"}`
	if err := os.WriteFile(filepath.Join(source, "plugin.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	older, err := node.plugins.manager.Install(ctx, source, "", name)
	if err != nil {
		t.Fatal(err)
	}
	older.Origin = &protocol.PluginOrigin{Kind: "bundled"}
	older.UpdateSource = &protocol.PluginOrigin{Kind: "official"}
	var user protocol.User
	var bundled, pinned protocol.PluginInfo
	if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		user, err = store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		current, err := store.ReadPlugin(ctx, db, name)
		if err != nil || current == nil {
			return fmt.Errorf("bundled package: %+v %v", current, err)
		}
		bundled = *current
		if !plugins.IsNewer(older.Summary.Version, bundled.Summary.Version) {
			return fmt.Errorf("fixture is not older than the bundled version: %+v", bundled.Summary)
		}
		disabled, err := store.SetPluginEnabled(ctx, db, name, current.Summary.Revision, false)
		if err != nil {
			return err
		}
		older, err = store.InstallPlugin(ctx, db, older, disabled.Summary.Revision, false)
		if err != nil {
			return err
		}
		pinned, err = store.SetPluginPinned(ctx, db, name, older.Summary.Revision, true)
		if err != nil {
			return err
		}
		removed, err := store.ReadPlugin(ctx, db, removedName)
		if err != nil || removed == nil {
			return fmt.Errorf("removal fixture: %+v %v", removed, err)
		}
		_, err = store.RemovePlugin(ctx, db, removedName, removed.Summary.Revision)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := node.InitializeUserPlugins(ctx, user); err != nil {
		t.Fatal(err)
	}
	var following protocol.PluginInfo
	if err := node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		current, err := store.ReadPlugin(ctx, db, name)
		if err != nil || current == nil || !reflect.DeepEqual(current.Summary, pinned.Summary) {
			return fmt.Errorf("initialization changed the pinned package: %+v %v", current, err)
		}
		removed, err := store.ReadPlugin(ctx, db, removedName)
		if err != nil || removed != nil {
			return fmt.Errorf("initialization restored a removed package: %+v %v", removed, err)
		}
		following, err = store.SetPluginPinned(ctx, db, name, current.Summary.Revision, false)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := node.InitializeUserPlugins(ctx, user); err != nil {
		t.Fatal(err)
	}
	if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		current, err := store.ReadPlugin(ctx, db, name)
		if err != nil || current == nil || current.Summary.Digest != bundled.Summary.Digest || current.Summary.Pinned || current.Summary.Enabled || current.Summary.Revision != following.Summary.Revision+1 {
			return fmt.Errorf("following did not resume the bundled upgrade: %+v %v", current, err)
		}
		removed, err := store.ReadPlugin(ctx, db, removedName)
		if err != nil || removed != nil {
			return fmt.Errorf("following restored a removed package: %+v %v", removed, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
