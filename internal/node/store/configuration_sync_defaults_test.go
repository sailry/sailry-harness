package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestConfigurationMirrorModelDefaultsFollowThePairedUser(t *testing.T) {
	ctx := t.Context()
	target, executor, desktop, remote := controllerCacheFixture(t)
	_, _, source := schemaFixture(t)
	channel := providerFixture()
	second := channel.Models[0]
	second.ID = "second"
	channel.Models = append(channel.Models, second)
	var other context.Context
	if err := target.Node.Write(ctx, func(db *sql.Conn) error {
		id := protocol.NodeID{62}
		if err := PairPeerIdentity(ctx, db, executor, id, "controller", true); err != nil {
			return err
		}
		user, err := CallerUser(ctx, db, executor, id)
		other = WithUser(ctx, user)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	save := func(storage *Store, actor context.Context, node protocol.NodeID, key string) protocol.ConversationProvider {
		t.Helper()
		var provider protocol.ConversationProvider
		err := storage.Node.Write(actor, func(db *sql.Conn) error {
			secret := protocol.NewSecret(key)
			out, _, err := ExecuteProviderCommand(actor, db, node, protocol.Request{Command: protocol.Command{Kind: "save_provider", Data: &protocol.CommandSaveProviderPayload{Provider: channel, Secret: &secret}}}, nil)
			if err != nil {
				return err
			}
			provider = out.Data.(protocol.ConversationProvider)
			config := protocol.DefaultSessionConfig()
			config.Provider, config.Model, config.Credential = provider.ID, provider.DefaultModel, provider.Credential
			config.Mode, config.Permission = protocol.WorkModeCode, protocol.PermissionAsk
			config.Options["fixture"] = map[string]json.RawMessage{"choice": json.RawMessage(`"selected"`)}
			config.Resource = &protocol.ConnectionResource{Kind: "ssh", Data: protocol.NewSshID()}
			config.Assistant, config.Silent = &protocol.PluginConversationBinding{ID: "fixture"}, true
			_, err = SaveDefaults(actor, db, node, protocol.Defaults{Config: &config})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return provider
	}
	original := save(source, ctx, desktop, "desktop-fixture")
	otherProvider := save(target, other, executor, "other-fixture")
	export := func() ConfigurationDocument {
		t.Helper()
		var doc ConfigurationDocument
		if err := source.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			doc, err = ExportConfigurationSync(ctx, db, desktop)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return doc
	}
	apply := func(doc ConfigurationDocument, changed bool) protocol.Defaults {
		t.Helper()
		var defaults protocol.Defaults
		if err := target.Node.Write(remote, func(db *sql.Conn) error {
			result, err := ApplyConfigurationSync(remote, db, executor, doc, ConfigurationTargets{})
			if err != nil {
				return err
			}
			if slices.ContainsFunc(result.Events, func(e protocol.Event) bool { return e.Kind == "defaults_changed" }) != changed {
				t.Errorf("defaults_changed event, want %t", changed)
			}
			defaults, err = ReadDefaults(remote, db)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return defaults
	}
	doc := export()
	if c := doc.Defaults; c == nil || c.Model != original.DefaultModel || c.Credential != nil || c.Resource != nil || c.Assistant != nil || c.Silent {
		t.Fatal("export did not isolate the personal model defaults")
	}
	initial := apply(doc, true)
	c := initial.Config
	if c == nil || c.Provider == otherProvider.ID || c.Credential == nil || c.Credential.Node != executor ||
		*c.Credential == *otherProvider.Credential || c.Credential.ID == original.Credential.ID || string(c.Options["fixture"]["choice"]) != `"selected"` {
		t.Fatal("executor did not bind the defaults to its user's imported channel and credential")
	}
	if err := target.Node.Read(remote, func(db *sql.Conn) error {
		selected := protocol.RoleModel{Provider: original.ID, Model: second.ID}
		inherited, err := routedTaskModelConfig(remote, db, protocol.DefaultSessionConfig(), selected)
		if err != nil {
			return err
		}
		if inherited.Provider != c.Provider || inherited.Model != second.ID || inherited.Credential == nil || *inherited.Credential != *c.Credential {
			t.Error("routed source model did not resolve to the paired user's mirrored channel")
		}
		selected.Provider = protocol.NewProviderID()
		work, err := startProjectWorkConfig(remote, db, protocol.DefaultConversationStart(), protocol.DefaultRoleSnapshot(), &selected)
		if err == nil && (work.Model != c.Model || work.Provider != c.Provider) {
			t.Error("the source turn overrode the executor's configured default model")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if again := apply(doc, false); again.Revision != initial.Revision {
		t.Fatal("retry changed the default revision")
	}
	if err := source.Node.Write(ctx, func(db *sql.Conn) error {
		current, err := ReadDefaults(ctx, db)
		if err != nil {
			return err
		}
		current.Config.Model = second.ID
		_, err = SaveDefaults(ctx, db, desktop, current)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	next := export()
	firstFP, firstPackages, err := doc.SyncFingerprints()
	if err != nil {
		t.Fatal(err)
	}
	nextFP, nextPackages, err := next.SyncFingerprints()
	if err != nil || firstFP == nextFP || firstPackages != nextPackages {
		t.Fatal("a model-only change did not change just the configuration fingerprint", err)
	}
	updated := apply(next, true)
	if updated.Config == nil || updated.Config.Model != second.ID || updated.Config.Provider != c.Provider || *updated.Config.Credential != *c.Credential {
		t.Fatal("updated default lost its user-local provider or credential")
	}
	if err := source.Node.Write(ctx, func(db *sql.Conn) error {
		_, _, err := ExecuteProviderCommand(ctx, db, desktop, protocol.Request{Command: protocol.Command{Kind: "remove_provider", Data: &protocol.CommandRemoveProviderPayload{Provider: original.ID, ExpectedRevision: original.Revision}}}, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	removed := export()
	if removed.Defaults != nil || apply(removed, true).Config != nil || apply(removed, false).Config != nil {
		t.Fatal("removing the selected desktop channel did not clear its replica")
	}
	if err := target.Node.Read(other, func(db *sql.Conn) error {
		unchanged, err := ReadDefaults(other, db)
		if err == nil && (unchanged.Config == nil || unchanged.Config.Provider != otherProvider.ID || *unchanged.Config.Credential != *otherProvider.Credential) {
			t.Error("another desktop's default changed")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
