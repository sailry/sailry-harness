package store

import (
	"database/sql"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSuggestionSettings(t *testing.T) {
	t.Parallel()
	_, node, storage := schemaFixture(t)
	ctx := t.Context()
	key := protocol.NewSecret("suggestion-fixture-key")
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		initial, err := ReadSuggestionSettings(ctx, db)
		if err != nil {
			return err
		}
		if initial != protocol.DefaultConversationSuggestionSettings() || !initial.Enabled || initial.Model != nil {
			t.Fatalf("a user who never saved has %+v, want suggestions on with the conversation model", initial)
		}
		if snapshot, err := Snapshot(ctx, db, node); err != nil || snapshot.SuggestionSettingsRevision != 0 {
			t.Fatalf("snapshot revision before a save = %d, %v", snapshot.SuggestionSettingsRevision, err)
		}
		output, _, err := ExecuteProviderCommand(ctx, db, node, protocol.NewRequest(node, protocol.Command{Kind: "save_provider", Data: &protocol.CommandSaveProviderPayload{Provider: providerFixture(), Secret: &key}}), nil)
		if err != nil {
			return err
		}
		provider := output.Data.(protocol.ConversationProvider)

		off, events, err := SaveSuggestionSettings(ctx, db, protocol.ConversationSuggestionSettings{Revision: 0, Enabled: false})
		if err != nil {
			return err
		}
		if off.Revision != 1 || off.Enabled || len(events) != 1 || events[0].Kind != "suggestion_settings_changed" {
			t.Fatalf("saved %+v with %+v", off, events)
		}
		if _, _, err = SaveSuggestionSettings(ctx, db, protocol.ConversationSuggestionSettings{Revision: 0, Enabled: true}); !providerFixtureFault(err, protocol.ErrorCodeRevisionConflict) {
			t.Fatalf("a stale save = %v, want a revision conflict", err)
		}
		missing := protocol.ConversationSuggestionModel{Provider: protocol.NewProviderID(), Model: "fixture"}
		if _, _, err = SaveSuggestionSettings(ctx, db, protocol.ConversationSuggestionSettings{Revision: 1, Enabled: true, Model: &missing}); !providerFixtureFault(err, protocol.ErrorCodeNotConfigured) {
			t.Fatalf("an unknown provider = %v, want not configured", err)
		}
		unlisted := protocol.ConversationSuggestionModel{Provider: provider.ID, Model: "other"}
		if _, _, err = SaveSuggestionSettings(ctx, db, protocol.ConversationSuggestionSettings{Revision: 1, Enabled: true, Model: &unlisted}); !providerFixtureFault(err, protocol.ErrorCodeNotConfigured) {
			t.Fatalf("a model the provider does not list = %v, want not configured", err)
		}
		if _, _, err = SaveSuggestionSettings(ctx, db, protocol.ConversationSuggestionSettings{Revision: 1, Enabled: true, Model: &protocol.ConversationSuggestionModel{Model: "fixture"}}); !providerFixtureFault(err, protocol.ErrorCodeInvalidRequest) {
			t.Fatalf("a model without its provider = %v, want invalid", err)
		}

		choice := protocol.ConversationSuggestionModel{Provider: provider.ID, Model: "fixture"}
		saved, _, err := SaveSuggestionSettings(ctx, db, protocol.ConversationSuggestionSettings{Revision: 1, Enabled: true, Model: &choice})
		if err != nil {
			return err
		}
		read, err := ReadSuggestionSettings(ctx, db)
		if err != nil {
			return err
		}
		if read.Revision != 2 || !read.Enabled || read.Model == nil || *read.Model != choice || saved.Revision != read.Revision {
			t.Fatalf("read %+v after saving %+v", read, saved)
		}
		if snapshot, err := Snapshot(ctx, db, node); err != nil || snapshot.SuggestionSettingsRevision != 2 {
			t.Fatalf("snapshot revision = %d, %v", snapshot.SuggestionSettingsRevision, err)
		}
		binding, ok, err := SuggestionBinding(ctx, db, node, choice, protocol.NewSessionID())
		if err != nil || !ok || binding.Provider.ID != provider.ID || binding.Config.Model != "fixture" || binding.Secret == nil || binding.Secret.Expose() != key.Expose() {
			t.Fatalf("bound %+v, %v, %v", binding.Config, ok, err)
		}

		// A kept choice saves while its provider is disabled; it just cannot run.
		disabled := provider
		disabled.Enabled = false
		if _, _, err = ExecuteProviderCommand(ctx, db, node, protocol.NewRequest(node, protocol.Command{Kind: "put_provider", Data: &protocol.CommandPutProviderPayload{Provider: disabled, ExpectedRevision: disabled.Revision}}), nil); err != nil {
			return err
		}
		if _, ok, err = SuggestionBinding(ctx, db, node, choice, protocol.NewSessionID()); err != nil || ok {
			t.Fatalf("a disabled provider bound: %v, %v", ok, err)
		}
		kept, _, err := SaveSuggestionSettings(ctx, db, protocol.ConversationSuggestionSettings{Revision: 2, Enabled: false, Model: &choice})
		if err != nil || kept.Enabled || kept.Model == nil {
			t.Fatalf("keeping an unavailable choice = %+v, %v", kept, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
