package memorynode

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type memorySyncStoreFixture struct {
	values map[string]moduleapi.ConfigurationValue
	roles  map[string]string
}

func (f *memorySyncStoreFixture) RoleKeys() (map[string]string, error) {
	return maps.Clone(f.roles), nil
}

func (f *memorySyncStoreFixture) Values(prefix string) (map[string]moduleapi.ConfigurationValue, error) {
	out := map[string]moduleapi.ConfigurationValue{}
	for k, v := range f.values {
		if strings.HasPrefix(k, prefix) {
			out[k] = v
		}
	}
	return out, nil
}

func (f *memorySyncStoreFixture) Replace(prefix string, values map[string]moduleapi.ConfigurationValue) error {
	for k := range f.values {
		if strings.HasPrefix(k, prefix) {
			delete(f.values, k)
		}
	}
	for k, v := range values {
		f.values[k] = v
	}
	return nil
}

func TestApplyConfigurationRemapsCollidingProjectMemoryWithoutWedgingSync(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	const sharedID = "11111111-2222-4333-8444-555555555555"
	projectID := "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"

	// Seed target executor with a local project-scoped note using sharedID.
	projectNote := memoryEntry{
		Summary: memorySummary{
			ID:          sharedID,
			Title:       "Local project note",
			Kind:        "project",
			Project:     &projectID,
			UpdatedAtMs: 1000,
			Revision:    1,
		},
		Body: "Executor-local project architecture details.",
	}
	page := storedBodyPage{V: 1, Bodies: map[string]storedBody{sharedID: {Body: projectNote.Body, Revision: 1}}}
	pageBytes, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	op := makeIndexOp(protocol.PluginStorageEntry{Key: entryKey(sharedID)}, projectNote, "0", 1).Data.(protocol.PluginTransactionOperationIndexPayload)
	headBytes, err := json.Marshal(memoryCatalog{V: 1, Active: 1, Next: 1, Pages: map[string]int{"0": 1}})
	if err != nil {
		t.Fatal(err)
	}
	target := &memorySyncStoreFixture{
		values: map[string]moduleapi.ConfigurationValue{
			op.Key:       {Value: op.Value, Index: &op.Index},
			bodyKey("0"): {Value: pageBytes},
			headKey:      {Value: headBytes},
		},
	}

	// Incoming desktop sync carries a personal note with the same UUID.
	personalNote := memoryEntry{
		Summary: memorySummary{
			ID:          sharedID,
			Title:       "Synced personal note",
			Kind:        "user",
			UpdatedAtMs: 2000,
			Revision:    2,
		},
		Body: "Desktop personal preference.",
	}
	encoded, err := json.Marshal(notebookConfiguration{Entries: []memoryEntry{personalNote}})
	if err != nil {
		t.Fatal(err)
	}

	mod := Module().(moduleapi.ConfigurationSyncParticipant)
	if err := mod.ApplyConfiguration(ctx, target, encoded); err != nil {
		t.Fatalf("ApplyConfiguration wedged on project/personal ID collision: %v", err)
	}
	entries, err := notebookEntries(target.values)
	if err != nil || len(entries) != 2 {
		t.Fatalf("notebookEntries = %+v, err = %v", entries, err)
	}
	var gotPersonal, gotProject *memoryEntry
	for i := range entries {
		if entries[i].Summary.Project == nil {
			gotPersonal = &entries[i]
		} else {
			gotProject = &entries[i]
		}
	}
	if gotPersonal == nil || gotPersonal.Summary.ID != sharedID || gotPersonal.Body != personalNote.Body {
		t.Fatalf("personal note was not preserved under its synced ID: %+v", gotPersonal)
	}
	if gotProject == nil || gotProject.Summary.ID == sharedID || *gotProject.Summary.Project != projectID || gotProject.Body != projectNote.Body {
		t.Fatalf("project note was not remapped cleanly: %+v", gotProject)
	}

	// Re-applying the same sync document is idempotent.
	remappedID := gotProject.Summary.ID
	if err := mod.ApplyConfiguration(ctx, target, encoded); err != nil {
		t.Fatalf("second ApplyConfiguration failed: %v", err)
	}
	entriesAfter, err := notebookEntries(target.values)
	if err != nil || len(entriesAfter) != 2 {
		t.Fatalf("second notebookEntries = %+v, err = %v", entriesAfter, err)
	}
	for _, entry := range entriesAfter {
		if entry.Summary.Project != nil && entry.Summary.ID != remappedID {
			t.Fatalf("project note ID drifted across syncs: got %s, want %s", entry.Summary.ID, remappedID)
		}
	}

	// Duplicate personal IDs inside the sync document still fail with Conflict.
	dupEncoded, err := json.Marshal(notebookConfiguration{Entries: []memoryEntry{personalNote, personalNote}})
	if err != nil {
		t.Fatal(err)
	}
	var fault *protocol.Fault
	if err := mod.ApplyConfiguration(ctx, target, dupEncoded); !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeConflict {
		t.Fatalf("duplicate personal IDs returned %v, want conflict", err)
	}
}

type failingSettingsHost struct {
	moduleapi.Host
}

func (failingSettingsHost) PluginInstalled(context.Context, string) (bool, bool, error) {
	return false, false, nil
}

func (failingSettingsHost) PluginStorageGet(context.Context, *store.AgentInvocation, string, string) (protocol.PluginStorageEntry, error) {
	return protocol.PluginStorageEntry{}, errors.New("storage read failed")
}

func TestToolsForTurnReturnsReadSettingsErrorForRemoteControllerUser(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	controller := protocol.NodeID{9}
	inv := &store.AgentInvocation{
		User: protocol.User{
			ID:         protocol.NewUserID(),
			State:      "active",
			Local:      false,
			Controller: &controller,
		},
		Turn: protocol.QueuedTurn{
			Config:  protocol.SessionConfig{Mode: protocol.WorkModeCode},
			Plugins: []protocol.PluginReference{store.NativeMemoryReference()},
		},
	}
	if _, err := Module().ToolsForTurn(ctx, failingSettingsHost{}, inv); err == nil || !strings.Contains(err.Error(), "storage read failed") {
		t.Fatalf("ToolsForTurn error = %v, want storage read failed", err)
	}
}
