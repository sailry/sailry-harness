package memorynode

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRegistryDefaultsAndDynamicRegistration(t *testing.T) {
	resetRegistryForTest()
	t.Cleanup(resetRegistryForTest)

	wantKinds := []string{"user", "feedback", "reference"}
	if got := RegisteredKinds(); !slices.Equal(got, wantKinds) {
		t.Fatalf("default kinds = %v, want %v", got, wantKinds)
	}
	wantScopes := []string{"global", "bot"}
	if got := RegisteredScopes(); !slices.Equal(got, wantScopes) {
		t.Fatalf("default scopes = %v, want %v", got, wantScopes)
	}
	if IsKindRegistered("project") || IsScopeRegistered("project") {
		t.Fatal("project kind/scope should not be registered by default")
	}

	// Empty/whitespace registrations are ignored; duplicates are idempotent.
	RegisterKind("")
	RegisterKind("   ")
	RegisterKind("user")
	RegisterScope("")
	RegisterScope("global")
	if got := RegisteredKinds(); !slices.Equal(got, wantKinds) {
		t.Fatalf("kinds mutated by invalid/duplicate register: %v", got)
	}
	if got := RegisteredScopes(); !slices.Equal(got, wantScopes) {
		t.Fatalf("scopes mutated by invalid/duplicate register: %v", got)
	}

	// Returned slices are defensive copies.
	copyKinds := RegisteredKinds()
	copyKinds[0] = "tampered"
	if RegisteredKinds()[0] != "user" {
		t.Fatal("RegisteredKinds returned mutable internal slice")
	}

	// Registering custom kinds and scopes works and is thread-safe.
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			RegisterKind("project")
			RegisterScope("project")
			_ = RegisteredKinds()
			_ = RegisteredScopes()
			_ = IsKindRegistered("project")
			_ = IsScopeRegistered("project")
		}()
	}
	wg.Wait()

	if !IsKindRegistered("project") || !IsScopeRegistered("project") {
		t.Fatal("project kind/scope not registered")
	}
	if got := RegisteredKinds(); !slices.Equal(got, []string{"user", "feedback", "reference", "project"}) {
		t.Fatalf("registered kinds = %v", got)
	}
	if got := RegisteredScopes(); !slices.Equal(got, []string{"global", "bot", "project"}) {
		t.Fatalf("registered scopes = %v", got)
	}
}

func TestUnregisteredKindRejectedOnWriteButReadableFromStorage(t *testing.T) {
	resetRegistryForTest()
	t.Cleanup(resetRegistryForTest)

	h, owner := newMemoryTestHost(t)
	ctx := store.WithUser(t.Context(), owner)
	client := storageClient{host: h}
	project := protocol.NewProjectID().String()
	h.projects[project] = true

	// Without registering "project", writing a "project" memory is rejected.
	if _, _, err := client.saveEntryCommand(ctx, protocol.CommandSaveMemoryEntryPayload{
		Project: &project, Title: "Build step", Kind: "project", Body: "Run go test",
	}); !memoryFault(err, protocol.ErrorCodeInvalidRequest) {
		t.Fatalf("expected invalid request for unregistered kind, got %v", err)
	}
	if _, err := decodeArgs(json.RawMessage(`{"kind":"project","title":"Build","body":"Run go test"}`),
		[]string{"kind", "title", "body"}, []string{"kind", "title", "body"}); !memoryFault(err, protocol.ErrorCodeInvalidRequest) {
		t.Fatalf("decodeArgs accepted unregistered kind: %v", err)
	}

	// Tool schema reflects currently registered kinds (no "project").
	inv := &store.AgentInvocation{User: owner, StorageUser: owner.ID, Turn: protocol.DefaultQueuedTurn()}
	inv.Run.Turn = protocol.NewTurnID()
	tools, err := (module{}).ToolsForTurn(ctx, h, inv)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools {
		if tool.Definition.Name == "save_memory" {
			enum := tool.Definition.InputSchema["properties"].(map[string]any)["kind"].(map[string]any)["enum"].([]any)
			if len(enum) != 3 {
				t.Fatalf("save_memory kind enum without project = %v, want 3 built-ins", enum)
			}
		}
	}

	// Register "project" and store an entry (simulating a DB created in Sailry Code).
	RegisterKind("project")
	RegisterScope("project")
	saved, _, err := client.saveEntryCommand(ctx, protocol.CommandSaveMemoryEntryPayload{
		Project: &project, Title: "Build step", Kind: "project", Body: "Run go test",
	})
	if err != nil {
		t.Fatalf("save with registered project kind failed: %v", err)
	}

	// Reset registry (simulating opening that DB in Sailry Work without modules/projects).
	resetRegistryForTest()

	// Reading catalog, reading entry, and deleting entry must all succeed gracefully.
	catalog, err := client.readCatalogCommand(ctx, protocol.CommandReadMemoryCatalogPayload{View: "active"})
	if err != nil {
		t.Fatalf("readCatalogCommand failed on stored project memory: %v", err)
	}
	if len(catalog.Entries) != 1 || catalog.Entries[0].ID != saved.Summary.ID || catalog.Entries[0].Kind != "project" {
		t.Fatalf("catalog entries = %+v", catalog.Entries)
	}
	entry, err := client.readMemory(ctx, saved.Summary.ID, nil)
	if err != nil {
		t.Fatalf("readMemory failed on stored project memory: %v", err)
	}
	if entry.Summary.Kind != "project" || entry.Body != "Run go test" {
		t.Fatalf("readMemory returned %+v", entry)
	}
	if _, _, err := client.deleteEntryCommand(ctx, protocol.CommandDeleteMemoryEntryPayload{
		ID: saved.Summary.ID, ExpectedRevision: saved.Summary.Revision,
	}); err != nil {
		t.Fatalf("deleteEntryCommand failed on stored project memory: %v", err)
	}
}
