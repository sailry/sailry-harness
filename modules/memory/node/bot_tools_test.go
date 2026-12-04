package memorynode

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestBotMemoryToolsEnforceVisibilityAndPrivateReadReceipts(t *testing.T) {
	h, owner := newMemoryTestHost(t)
	ctx := store.WithUser(t.Context(), owner)
	a, b := h.saveBot(t, ctx, "analyst"), h.saveBot(t, ctx, "builder")
	aid, bid := a.ID.String(), b.ID.String()
	p, q := protocol.NewProjectID(), protocol.NewProjectID()
	project, other := p.String(), q.String()
	h.projects[project], h.projects[other] = true, true
	controller := storageClient{host: h}
	save := func(bot, area *string, name string) protocol.MemoryEntry {
		t.Helper()
		entry, _, err := controller.saveEntryCommand(ctx, protocol.CommandSaveMemoryEntryPayload{Bot: bot, Project: area, Title: name, Kind: "feedback", Body: "Remember sharedword " + name})
		if err != nil {
			t.Fatal(err)
		}
		return entry
	}
	secret := save(&aid, &project, "private analyst evidence")
	mine := save(&bid, &project, "builder guidance")
	elsewhere := save(&bid, &other, "another project")
	common := save(nil, &project, "common project")
	global := save(nil, nil, "common global")
	h.now = h.now.Add(100 * 24 * time.Hour)
	inv := &store.AgentInvocation{User: owner, StorageUser: owner.ID, Turn: protocol.DefaultQueuedTurn(), Worktree: protocol.Worktree{Project: &p}}
	inv.Run.Turn, inv.Turn.Roles.SelectedRole, inv.Turn.Config.Mode = protocol.NewTurnID(), b.ID, protocol.WorkModeCode
	tools, err := (module{}).ToolsForTurn(ctx, h, inv)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]engine.Tool{}
	for _, tool := range tools {
		if !tool.PrivateArguments {
			t.Fatalf("%s retained its private query or writes in history", tool.Definition.Name)
		}
		byName[tool.Definition.Name] = tool
	}
	call := func(kind string, data any) engine.ToolResult {
		t.Helper()
		tool, ok := byName[kind]
		if !ok {
			t.Fatalf("missing tool %s", kind)
		}
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		return tool.Execute(ctx, canonical.ToolRequest{Name: kind, Arguments: raw})
	}
	search := func(query string) engine.ToolResult { return call("search_memory", map[string]any{"query": query}) }
	render := func(v any) string {
		raw, _ := json.Marshal(v)
		return string(raw)
	}
	for _, hidden := range []protocol.MemoryEntry{secret, elsewhere} {
		result := search(hidden.Summary.ID)
		if result.ReturnedError || strings.Contains(render(result.Value), hidden.Summary.ID) {
			t.Fatalf("read hidden ID: %+v", result)
		}
	}
	first := search(mine.Summary.ID)
	if !strings.Contains(render(first.Value), mine.Body) || strings.Contains(render(first.HistoryValue), mine.Summary.Title) ||
		!strings.Contains(render(first.HistoryValue), mine.Summary.ID) {
		t.Fatalf("model result and durable read receipt: %v, %v", first.Value, first.HistoryValue)
	}
	// Rehydrate the receipt exactly as the engine does after a model step.
	receipt, _ := json.Marshal(first.HistoryValue)
	record := canonical.NewRecord(inv.Run.Turn, "message", canonical.NewMessage(canonical.User,
		canonical.Block{Kind: "tool_response", Data: &canonical.ToolResponse{ID: "read-builder", Name: "search_memory"}}), h.now)
	if _, err := byName["save_memory"].BeforeModel(ctx, []canonical.Record{record}, func(*canonical.ToolResponse) (json.RawMessage, error) { return receipt, nil }); err != nil {
		t.Fatal(err)
	}
	updated := call("save_memory", map[string]any{"id": mine.Summary.ID, "expected_revision": mine.Summary.Revision, "kind": "reference", "bot": false, "global": true, "title": "Builder update", "body": "Keep builder notes private"})
	if updated.ReturnedError || strings.Contains(render(updated.HistoryValue), "builder notes") {
		t.Fatalf("could not use private receipt safely: %+v", updated)
	}
	current, err := controller.readMemory(ctx, mine.Summary.ID, nil)
	if err != nil || !sameID(current.Summary.Bot, &bid) || !sameID(current.Summary.Project, &project) {
		t.Fatalf("update changed ownership: %+v, %v", current, err)
	}
	for _, entry := range []protocol.MemoryEntry{common, global} {
		if got := search(entry.Summary.ID); got.ReturnedError || !strings.Contains(render(got.Value), entry.Summary.ID) {
			t.Fatalf("shared memory was hidden: %+v", got)
		}
	}
	for _, operation := range []string{"search_memory", "review_memories"} {
		// Each query gets a fresh turn's retrieval budget.
		tools, err := (module{}).ToolsForTurn(ctx, h, inv)
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range tools {
			byName[tool.Definition.Name] = tool
		}
		args := map[string]any{}
		if operation == "search_memory" {
			args["query"] = "sharedword"
		}
		result := call(operation, args)
		text := render(result.Value)
		if result.ReturnedError || !strings.Contains(text, common.Summary.ID) || strings.Contains(text, secret.Summary.ID) || strings.Contains(text, elsewhere.Summary.ID) {
			t.Fatalf("%s returned wrong visible entries: %s", operation, text)
		}
	}
	// Even a stale receipt, or an ID learned outside this turn, cannot
	// authorize access to another Bot or another project's current record.
	client := turnMemoryClient(h, inv)
	state := turnState{storage: client, project: &project, mode: protocol.WorkModeCode, settings: defaultMemorySettings(), remaining: 8192}
	for _, entry := range []protocol.MemoryEntry{secret, elsewhere, common, toProtocolEntry(current)} {
		state.reads = append(state.reads, readAuthority{ID: entry.Summary.ID, Revision: int64(entry.Summary.Revision)})
	}
	for _, input := range []protocol.MemoryEntry{secret, elsewhere} {
		mutation := map[string]any{"id": input.Summary.ID, "expected_revision": input.Summary.Revision, "title": "Overwrite", "body": "Replacement", "kind": "feedback"}
		raw, _ := json.Marshal(mutation)
		if got := state.execSave(ctx, canonical.ToolRequest{Arguments: raw}); !got.ReturnedError {
			t.Fatalf("updated inaccessible entry: %+v", got)
		}
		raw, _ = json.Marshal(map[string]any{"id": input.Summary.ID, "expected_revision": input.Summary.Revision})
		if got := state.execForget(ctx, canonical.ToolRequest{Arguments: raw}); !got.ReturnedError {
			t.Fatalf("deleted inaccessible entry: %+v", got)
		}
	}
	for _, source := range []protocol.MemoryEntry{secret, elsewhere, common} {
		raw, _ := json.Marshal(map[string]any{"id": current.Summary.ID, "expected_revision": current.Summary.Revision,
			"title": "Combine", "body": "Merged", "sources": []map[string]any{{"id": source.Summary.ID, "revision": source.Summary.Revision}}})
		if got := state.execConsolidate(ctx, canonical.ToolRequest{Arguments: raw}); !got.ReturnedError {
			t.Fatalf("merged different ownership: %+v", got)
		}
	}
}

func TestSaveMemoryBotFlagBindsOnlyTheExecutingBot(t *testing.T) {
	h, owner := newMemoryTestHost(t)
	ctx := store.WithUser(t.Context(), owner)
	role := h.saveBot(t, ctx, "writer")
	inv := &store.AgentInvocation{User: owner, StorageUser: owner.ID}
	state := turnState{storage: turnMemoryClient(h, inv), settings: defaultMemorySettings(), remaining: 8192, mode: protocol.WorkModeCode}
	call := func(bot any, global bool) engine.ToolResult {
		raw, _ := json.Marshal(map[string]any{"bot": bot, "global": global, "kind": "reference", "title": "Tracing review", "body": "Track the helper context"})
		return state.execSave(ctx, canonical.ToolRequest{Arguments: raw})
	}
	if got := call(true, false); !got.ReturnedError {
		t.Fatalf("Sailry created Bot memory: %+v", got)
	}
	inv.Turn.Roles.SelectedRole = role.ID
	state.storage = turnMemoryClient(h, inv)
	if got := call(role.ID.String(), false); !got.ReturnedError {
		t.Fatalf("accepted a caller-supplied Bot identity: %+v", got)
	}
	if got := call(false, true); !got.ReturnedError {
		t.Fatalf("saved a global reference without a Bot: %+v", got)
	}
	if got := call(true, false); got.ReturnedError || got.Failure != nil {
		t.Fatalf("failed to save Bot reference outside a project: %+v", got)
	}
	id := role.ID.String()
	catalog, err := (storageClient{host: h}).readCatalogCommand(ctx, protocol.CommandReadMemoryCatalogPayload{Bot: &id})
	if err != nil || len(catalog.Entries) != 1 || catalog.Entries[0].Project != nil || !sameID(catalog.Entries[0].Bot, &id) {
		t.Fatalf("Bot ownership: %+v, %v", catalog, err)
	}
}

func TestBotMemoryFollowsTheBotAcrossProjectsExceptProjectFacts(t *testing.T) {
	RegisterKind("project")
	RegisterScope("project")
	t.Cleanup(resetRegistryForTest)
	h, owner := newMemoryTestHost(t)
	ctx := store.WithUser(t.Context(), owner)
	role := h.saveBot(t, ctx, "reviewer")
	project := protocol.NewProjectID()
	inv := &store.AgentInvocation{User: owner, StorageUser: owner.ID, Worktree: protocol.Worktree{Project: &project}}
	inv.Turn.Roles.SelectedRole = role.ID
	scope := project.String()
	state := turnState{storage: turnMemoryClient(h, inv), project: &scope, settings: defaultMemorySettings(), remaining: 8192, mode: protocol.WorkModeCode}
	for _, kind := range []string{"feedback", "project"} {
		raw, _ := json.Marshal(map[string]any{"bot": true, "kind": kind, "title": "Review " + kind, "body": "Check tests first"})
		if got := state.execSave(ctx, canonical.ToolRequest{Arguments: raw}); got.ReturnedError || got.Failure != nil {
			t.Fatalf("save %s: %+v", kind, got)
		}
	}
	id := role.ID.String()
	catalog, err := (storageClient{host: h}).readCatalogCommand(ctx, protocol.CommandReadMemoryCatalogPayload{Bot: &id})
	if err != nil || len(catalog.Entries) != 2 {
		t.Fatalf("Bot entries: %+v, %v", catalog, err)
	}
	for _, entry := range catalog.Entries {
		if wantProject := entry.Kind == "project"; (entry.Project != nil) != wantProject || wantProject && *entry.Project != scope {
			t.Fatalf("%s entry has project %v", entry.Kind, entry.Project)
		}
	}
}
