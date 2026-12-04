package memorynode

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Use the Node's actual personal storage, ranking, schema validation and
// revision-checked transactions for both controller and captured turn reads.
type memoryTestHost struct {
	moduleapi.Host
	db       *store.Store
	node     protocol.NodeID
	projects map[string]bool
	now      time.Time
}

func newMemoryTestHost(t *testing.T) (*memoryTestHost, protocol.User) {
	t.Helper()
	node := protocol.NodeID{44}
	db, err := store.Open(t.Context(), t.TempDir(), node)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	var owner protocol.User
	if err := db.Node.Read(t.Context(), func(conn *sql.Conn) error {
		var err error
		owner, err = store.LocalUser(t.Context(), conn)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return &memoryTestHost{db: db, node: node, projects: map[string]bool{}, now: time.Unix(1680000000, 0)}, owner
}

func (h *memoryTestHost) StorageGet(ctx context.Context, _, key string) (entry protocol.PluginStorageEntry, err error) {
	err = h.db.Node.Read(ctx, func(conn *sql.Conn) error {
		entry, err = store.ReadPluginValue(ctx, conn, store.NativeMemoryReference(), key)
		return err
	})
	return
}

func (h *memoryTestHost) StorageSearch(ctx context.Context, _ string, q protocol.PluginStorageSearch) (page protocol.PluginStorageSearchPage, err error) {
	err = h.db.Node.Read(ctx, func(conn *sql.Conn) error {
		page, err = store.SearchPluginValues(ctx, conn, store.NativeMemoryReference(), q)
		return err
	})
	page.NowMs = uint64(h.now.UnixMilli())
	return
}

func (h *memoryTestHost) StorageTransaction(ctx context.Context, _ string, ops []protocol.PluginTransactionOperation) ([]protocol.Output, error) {
	request := protocol.NewRequest(h.node, protocol.Command{Kind: "plugin_transaction", Data: &protocol.CommandPluginTransactionPayload{Operations: ops}})
	request.Plugin = &protocol.PluginContext{Package: store.NativeMemoryReference(), Surface: protocol.PluginDesktopSurface{Kind: "workspace"}}
	var results []protocol.Output
	err := h.db.Node.Write(ctx, func(conn *sql.Conn) error {
		output, _, err := store.ExecutePluginStorageCommand(ctx, conn, h.node, h.db.Profile, h.node, request)
		if err == nil {
			results = output.Data.([]protocol.Output)
		}
		return err
	})
	return results, err
}

func capturedTestUser(ctx context.Context, inv *store.AgentInvocation) context.Context {
	return store.WithCapturedUser(store.WithUser(ctx, inv.User), inv.StorageUser)
}

func (h *memoryTestHost) PluginStorageGet(ctx context.Context, inv *store.AgentInvocation, ns, key string) (protocol.PluginStorageEntry, error) {
	return h.StorageGet(capturedTestUser(ctx, inv), ns, key)
}

func (h *memoryTestHost) PluginStorageSearch(ctx context.Context, inv *store.AgentInvocation, ns string, q protocol.PluginStorageSearch) (protocol.PluginStorageSearchPage, error) {
	return h.StorageSearch(capturedTestUser(ctx, inv), ns, q)
}

func (h *memoryTestHost) PluginStorageTransaction(ctx context.Context, inv *store.AgentInvocation, ns string, ops []protocol.PluginTransactionOperation) ([]protocol.Output, error) {
	return h.StorageTransaction(capturedTestUser(ctx, inv), ns, ops)
}

func (h *memoryTestHost) ListRoles(ctx context.Context) (roles []protocol.RoleProfile, err error) {
	err = h.db.Node.Read(ctx, func(conn *sql.Conn) error {
		roles, err = store.ReadRoles(ctx, conn)
		return err
	})
	return
}

func (h *memoryTestHost) ProjectExists(_ context.Context, id string) (bool, error) {
	return h.projects[id], nil
}

func (h *memoryTestHost) saveBot(t *testing.T, ctx context.Context, key string) protocol.RoleProfile {
	t.Helper()
	role := protocol.DefaultRoleProfile()
	role.ID, role.Key, role.Name = protocol.NewRoleID(), key, key
	if err := h.db.Node.Write(ctx, func(conn *sql.Conn) error {
		out, _, err := store.ExecuteTeamCommand(ctx, conn, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: role}})
		if err == nil {
			role = out.Data.(protocol.RoleProfile)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return role
}

func TestOwnerManagesBotMemoriesAcrossProjectsAndAfterRemoval(t *testing.T) {
	RegisterKind("project")
	RegisterScope("project")
	t.Cleanup(resetRegistryForTest)
	h, owner := newMemoryTestHost(t)
	ctx := store.WithUser(t.Context(), owner)
	client := storageClient{host: h}
	bot := h.saveBot(t, ctx, "editor")
	id, project := bot.ID.String(), protocol.NewProjectID().String()
	h.projects[project] = true
	save := func(input protocol.CommandSaveMemoryEntryPayload) protocol.MemoryEntry {
		t.Helper()
		entry, _, err := client.saveEntryCommand(ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		return entry
	}
	a := save(protocol.CommandSaveMemoryEntryPayload{Bot: &id, Kind: "reference", Title: "Bot style", Body: "Edit in small pieces"})
	b := save(protocol.CommandSaveMemoryEntryPayload{Bot: &id, Project: &project, Kind: "project", Title: "Project style", Body: "Use short blocks"})
	save(protocol.CommandSaveMemoryEntryPayload{Project: &project, Kind: "reference", Title: "Shared", Body: "Review templates"})
	filter := protocol.CommandReadMemoryCatalogPayload{Bot: &id, Project: &project}
	for _, view := range []string{"active", "all"} {
		filter.View = view
		catalog, err := client.readCatalogCommand(ctx, filter)
		if err != nil || len(catalog.Entries) != 1 || catalog.Entries[0].ID != b.Summary.ID || !sameID(catalog.Entries[0].Bot, &id) {
			t.Fatalf("filtered %s: %+v, %v", view, catalog, err)
		}
	}
	// The settings page may reassign the Bot, never the project.
	if _, _, err := client.saveEntryCommand(ctx, protocol.CommandSaveMemoryEntryPayload{ID: &b.Summary.ID, ExpectedRevision: b.Summary.Revision, Bot: &id, Kind: "reference", Title: "Moved", Body: "Use short blocks"}); !memoryFault(err, protocol.ErrorCodeInvalidRequest) {
		t.Fatalf("a settings save moved an entry out of its project: %v", err)
	}
	var other protocol.User
	if err := h.db.Node.Write(ctx, func(conn *sql.Conn) error {
		var err error
		other, err = store.CreateUser(ctx, conn, "Other")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	otherCtx := store.WithUser(ctx, other)
	if entries, err := client.readCatalogCommand(otherCtx, filter); err != nil || len(entries.Entries) != 0 {
		t.Fatalf("another owner saw the Bot's catalog: %+v, %v", entries, err)
	}
	if _, err := client.readMemory(otherCtx, b.Summary.ID, nil); !memoryFault(err, protocol.ErrorCodeNotFound) {
		t.Fatalf("another owner read a known ID: %v", err)
	}
	if err := h.db.Node.Write(ctx, func(conn *sql.Conn) error {
		_, _, err := store.ExecuteTeamCommand(ctx, conn, protocol.Command{Kind: "remove_role", Data: &protocol.CommandRemoveRolePayload{Role: bot.ID, ExpectedRevision: bot.Revision}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	filter.Project = nil
	catalog, err := client.readCatalogCommand(ctx, filter)
	if err != nil || len(catalog.Entries) != 2 {
		t.Fatalf("removed Bot's catalog: %+v, %v", catalog, err)
	}
	edited := save(protocol.CommandSaveMemoryEntryPayload{ID: &a.Summary.ID, ExpectedRevision: a.Summary.Revision, Title: "Edited", Kind: "reference", Body: "Use short examples"})
	if !sameID(edited.Summary.Bot, &id) {
		t.Fatalf("old controller published the removed Bot's private entry: %+v", edited)
	}
	if _, _, err := client.saveEntryCommand(ctx, protocol.CommandSaveMemoryEntryPayload{ID: &edited.Summary.ID, ExpectedRevision: edited.Summary.Revision, Bot: &id, ClearBot: true, Kind: "user", Title: "Both", Body: "Ambiguous ownership"}); !memoryFault(err, protocol.ErrorCodeInvalidRequest) {
		t.Fatalf("accepted contradictory ownership: %v", err)
	}
	reassigned := save(protocol.CommandSaveMemoryEntryPayload{ID: &edited.Summary.ID, ExpectedRevision: edited.Summary.Revision, ClearBot: true, Title: "Shared", Kind: "feedback", Body: "Use short examples"})
	if reassigned.Summary.Bot != nil {
		t.Fatalf("owner could not clear Bot ownership: %+v", reassigned)
	}
	secondGlobal := save(protocol.CommandSaveMemoryEntryPayload{Title: "Shared preference", Body: "Prefer coherent examples", Kind: "user"})
	if _, _, err := client.saveEntryCommand(ctx, protocol.CommandSaveMemoryEntryPayload{
		ID: &reassigned.Summary.ID, ExpectedRevision: reassigned.Summary.Revision, Kind: "reference", Title: "Merged", Body: "A global reference",
		MergeSources: []protocol.MemoryMergeSource{{ID: secondGlobal.Summary.ID, Revision: secondGlobal.Summary.Revision}},
	}); !memoryFault(err, protocol.ErrorCodeInvalidRequest) {
		t.Fatalf("merge changed a global preference into a reference: %v", err)
	}
	if _, _, err := client.deleteEntryCommand(ctx, protocol.CommandDeleteMemoryEntryPayload{ID: b.Summary.ID, ExpectedRevision: b.Summary.Revision}); err != nil {
		t.Fatal(err)
	}
}

func memoryFault(err error, code protocol.ErrorCode) bool {
	f, ok := errors.AsType[*protocol.Fault](err)
	return ok && f.Code == code
}
