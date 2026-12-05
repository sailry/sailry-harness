package store

import (
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// TestLegacyNodeDatabasePreservesConversationsAndModels verifies that a
// pre-expulsion v0.2.6 node.turso database containing real conversations,
// turns, providers, model settings, and retired Code-domain tables
// (code_index_settings) opens cleanly under the current Harness store with
// 100% lossless preservation of user conversations and model configurations.
func TestLegacyNodeDatabasePreservesConversationsAndModels(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	fixture := newV026CompactionFixture(t)

	// Insert the provider row into providers and a legacy code_index_settings row
	// simulating a real pre-expulsion user database.
	var provider protocol.ConversationProvider
	if err := json.Unmarshal(fixture.provider, &provider); err != nil {
		t.Fatal(err)
	}
	providerBody, err := json.Marshal(providerConfiguration{ID: provider.ID, Provider: &provider, Listed: true})
	if err != nil {
		t.Fatal(err)
	}
	schemaExecute(t, fixture.db, "INSERT INTO providers(id,user,shared,body) VALUES(?1,?2,0,?3)", fixture.session.Config.Provider.String(), fixture.owner.String(), providerBody)
	schemaExecute(t, fixture.db, "INSERT OR REPLACE INTO code_index_settings(singleton,body) VALUES(1,?1)", []byte(`{"enabled":true}`))
	turnID := fixture.addRun(t, fixture.owner, protocol.ConversationStatusCompleted, 50)
	fixture.close(t)

	// Open with the current Harness Store (which runs schema verification,
	// removeRetainedTables for code_index_settings, and all current migrations).
	opened, err := Open(ctx, fixture.profile, fixture.node)
	if err != nil {
		t.Fatalf("Open legacy v0.2.6 database: %v", err)
	}
	t.Cleanup(func() {
		if err := opened.Close(); err != nil {
			t.Error(err)
		}
	})

	userCtx := WithUser(ctx, protocol.User{ID: fixture.owner, Local: true, Administrator: true, State: "active"})
	var snap protocol.Snapshot
	var history protocol.ConversationHistory
	if err := opened.Node.Read(userCtx, func(db *sql.Conn) error {
		var err error
		snap, err = Snapshot(userCtx, db, fixture.node)
		if err != nil {
			return err
		}
		history, err = ReadConversation(userCtx, db, fixture.session.ID, nil, 10)
		return err
	}); err != nil {
		t.Fatalf("read upgraded database: %v", err)
	}

	// Verify provider & model configuration preserved losslessly.
	foundProvider := false
	for _, p := range snap.Providers {
		if p.ID == fixture.session.Config.Provider {
			foundProvider = true
			if p.Name != "Fixture" || p.DefaultModel != "fixture" || len(p.Models) != 1 || p.Models[0].ID != "fixture" {
				t.Fatalf("provider config corrupted: %+v", p)
			}
		}
	}
	if !foundProvider {
		t.Fatalf("saved provider %s missing after upgrade: %+v", fixture.session.Config.Provider, snap.Providers)
	}

	// Verify session & turn preserved losslessly.
	foundSession := false
	for _, s := range snap.Sessions {
		if s.ID == fixture.session.ID {
			foundSession = true
			if s.Config.Provider != fixture.session.Config.Provider || s.Config.Model != fixture.session.Config.Model {
				t.Fatalf("session model config corrupted: %+v", s.Config)
			}
		}
	}
	if !foundSession {
		t.Fatalf("saved session %s missing after upgrade", fixture.session.ID)
	}
	if len(history.Page.Runs) != 1 || history.Page.Runs[0].Turn != turnID || history.Page.Runs[0].Status != protocol.ConversationStatusCompleted || history.Page.Runs[0].Input == nil {
		t.Fatalf("saved turn/input corrupted after upgrade: %+v", history.Page.Runs)
	}
}
