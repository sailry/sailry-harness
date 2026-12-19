package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
	memorynode "github.com/sailry/sailry-harness/modules/memory/node"
)

type fixtureSyncModule struct{ serviceTestModule }

func (fixtureSyncModule) ExportConfiguration(ctx context.Context, reader moduleapi.ConfigurationReader) (json.RawMessage, error) {
	values, err := reader.Values("settings/")
	if err != nil {
		return nil, err
	}
	return json.Marshal(values)
}
func (fixtureSyncModule) ApplyConfiguration(ctx context.Context, writer moduleapi.ConfigurationWriter, data json.RawMessage) error {
	var settings map[string]moduleapi.ConfigurationValue
	if len(data) != 0 {
		if err := json.Unmarshal(data, &settings); err != nil {
			return err
		}
	}
	return writer.Replace("settings/", settings)
}

func TestModuleConfigurationSyncParticipation(t *testing.T) {
	ctx := t.Context()
	mod := fixtureSyncModule{"fixture"}
	assembly := moduleapi.Assembly{Modules: []moduleapi.Module{mod, memorynode.Module()}}
	source, target := serviceTestNode(t, assembly), serviceTestNode(t, assembly)
	var doc store.ConfigurationDocument
	fixture := map[string]moduleapi.ConfigurationValue{"settings/preference": {Value: json.RawMessage(`"compact"`)}}
	commandFixture(t, source, protocol.Command{
		Kind: "save_memory_entry",
		Data: &protocol.CommandSaveMemoryEntryPayload{
			Title: "Synced Preference",
			Kind:  "user",
			Body:  "Prefer concise diagnostics.",
		},
	})
	if err := source.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		writer := store.NewModuleConfigurationStore(ctx, db, mod.ID())
		if err := writer.Replace("settings/", fixture); err != nil {
			return err
		}
		if !writer.Changed() {
			return errors.New("expected writer.Changed() after inserting module value")
		}
		unchanged := store.NewModuleConfigurationStore(ctx, db, mod.ID())
		if err := unchanged.Replace("settings/", fixture); err != nil {
			return err
		}
		if unchanged.Changed() {
			return errors.New("unexpected writer.Changed() for identical module values")
		}
		var err error
		doc, err = source.exportSyncDocument(ctx, db)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(doc.Modules) != 2 || len(doc.Modules[mod.ID()]) == 0 || len(doc.Modules["memory"]) == 0 {
		t.Fatal("registered section missing")
	}
	var user protocol.User
	if err := target.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		if err := store.PairPeerIdentity(ctx, db, target.ID(), source.ID(), "controller", true); err != nil {
			return err
		}
		var err error
		user, err = store.CallerUser(ctx, db, target.ID(), source.ID())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	owned := store.WithUser(ctx, user)
	if err := target.profile.Store.Node.Write(owned, func(db *sql.Conn) error {
		applied, err := target.applySyncDocument(owned, db, doc, store.ConfigurationTargets{})
		if err != nil {
			return err
		}
		events, err := target.followKnowledgeStorage(owned, db, protocol.Request{}, applied.Events)
		if err != nil {
			return err
		}
		for _, wantKind := range []string{"plugin_values_changed", "memory_changed", "knowledge_collections_changed"} {
			if !slices.ContainsFunc(events, func(ev protocol.Event) bool { return ev.Kind == wantKind }) {
				return errors.New("missing sync event " + wantKind)
			}
		}
		again, err := target.applySyncDocument(owned, db, doc, store.ConfigurationTargets{})
		if err != nil {
			return err
		}
		for _, unexpected := range []string{"plugin_values_changed", "memory_changed"} {
			if slices.ContainsFunc(again.Events, func(ev protocol.Event) bool { return ev.Kind == unexpected }) {
				return errors.New("unchanged sync re-emitted " + unexpected)
			}
		}
		ownedValues, err := store.NewModuleConfigurationStore(owned, db, mod.ID()).Values("settings/")
		if err != nil || string(ownedValues["settings/preference"].Value) != `"compact"` {
			return errors.New("module did not receive its owner's setting")
		}
		other, err := store.NewModuleConfigurationStore(ctx, db, mod.ID()).Values("settings/")
		if err != nil || len(other) != 0 {
			return errors.New("module configuration was written to another user")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSyncFailureKeepsOnlyKnownConfigurationReasons(t *testing.T) {
	known := protocol.NewConfigurationFault(protocol.ConfigurationPluginUnavailable, "private plugin name")
	message := syncFailureMessage(known)
	if message != syncApplyFailure+" (plugin_unavailable)" || publicSyncFailure(message) != message {
		t.Fatalf("lost configuration reason: %q", message)
	}
	unknown := protocol.NewConfigurationFault("private", "private account")
	if syncFailureMessage(unknown) != syncApplyFailure+" (not_configured)" || publicSyncFailure(syncApplyFailure+" (private)") != syncApplyFailure {
		t.Fatal("exposed an unknown configuration reason")
	}
}
