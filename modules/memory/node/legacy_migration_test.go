package memorynode

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/node"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestNotebookMigrationStartsWithModuleAndPreservesOwners(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "profile")
	profile, err := node.OpenProfile(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	owners := make([]protocol.User, 2)
	roles := make([]protocol.RoleProfile, 3)
	bodies := []string{"  Keep the original.\n", "Other owner's notes.", " \t\n"}
	if err := profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		owners[0], err = store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		owners[1], err = store.CreateUser(ctx, db, "Remote")
		if err != nil {
			return err
		}
		for i, key := range []string{"reviewer", "builder", "planner"} {
			owner := owners[i%2]
			role := protocol.DefaultRoleProfile()
			role.ID, role.Key, role.Name = protocol.NewRoleID(), key, key
			if _, _, err := store.ExecuteTeamCommand(store.WithUser(ctx, owner), db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: role}}); err != nil {
				return err
			}
			roles[i] = role
			if _, err := db.ExecContext(ctx, `INSERT INTO bot_notes(role,revision,text,undo) VALUES(?1,5,?2,'["discarded old body"]')`, role.ID.String(), bodies[i]); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := profile.Close(); err != nil {
		t.Fatal(err)
	}
	run := func(assembly moduleapi.Assembly) {
		t.Helper()
		n, err := node.StartWithOptions(ctx, path, node.Options{Assembly: assembly})
		if err != nil {
			t.Fatal(err)
		}
		if err := n.Stop(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	run(moduleapi.Assembly{})
	inspect := func(fn func(*sql.Conn) error) {
		t.Helper()
		p, err := node.OpenProfile(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := p.Close(); err != nil {
				t.Error(err)
			}
		}()
		if err := p.Store.Node.Write(ctx, fn); err != nil {
			t.Fatal(err)
		}
	}
	// Force the shared transaction to fail after at least one real KV write.
	inspect(func(db *sql.Conn) error {
		var count int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM agent_state WHERE key=?1", notebookMigration).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			t.Fatal("a build without memory marked the migration complete")
		}
		return nil
	})
	assembly := moduleapi.Assembly{Modules: []moduleapi.Module{Module()}}
	profile, err = node.OpenProfile(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	interrupted := errors.New("fixture interruption")
	err = profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		if err := (module{}).MigrateProfile(ctx, db); err != nil {
			return err
		}
		return interrupted
	})
	if !errors.Is(err, interrupted) {
		t.Fatalf("interrupted migration: %v", err)
	}
	if err := profile.Close(); err != nil {
		t.Fatal(err)
	}
	inspect(func(db *sql.Conn) error {
		var count int
		if err := db.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM agent_state WHERE key=?1)+(SELECT count(*) FROM plugin_space_values WHERE name='memory')", notebookMigration).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return errors.New("partial import survived rollback")
		}
		return nil
	})
	run(assembly)
	run(assembly)
	inspect(func(db *sql.Conn) error {
		client := storageClient{migration: db}
		for i, role := range roles {
			id := legacyNoteID(role.ID.String())
			for j, owner := range owners {
				owned := store.WithCapturedUser(store.WithUser(ctx, owner), owner.ID)
				rec, err := client.get(owned, entryPrefix+id)
				if err != nil {
					return err
				}
				if i == 2 || i%2 != j {
					if rec.Present {
						t.Fatalf("unexpected entry %s for owner %d", id, j)
					}
					continue
				}
				entry, err := client.readMemory(owned, id, nil)
				if err != nil {
					return err
				}
				s := entry.Summary
				if s.Revision != 1 || s.ID != id || s.Bot == nil || *s.Bot != role.ID.String() || s.Project != nil || s.Kind != "reference" || s.Title != "Notes for "+role.Name || entry.Body != bodies[i] {
					t.Fatalf("wrong migrated entry for %s: %+v", id, entry)
				}
				page, err := store.SearchPluginValues(owned, db, store.NativeMemoryReference(), protocol.PluginStorageSearch{Scope: protocol.PluginStorageScopeNode, Mode: protocol.KnowledgeModeKeyword, All: []string{"bot:" + role.ID.String()}, Weights: [2]uint16{3, 1}, Limit: 5})
				if err != nil {
					return err
				}
				if len(page.Entries) != 1 {
					t.Fatal("missing or duplicated bot index", page)
				}
			}
		}
		return nil
	})
	// A migrated entry belongs to the memory catalog from this point on.
	// An owner can delete it even while the old source row remains.
	n, err := node.StartWithOptions(ctx, path, node.Options{Assembly: assembly})
	if err != nil {
		t.Fatal(err)
	}
	id := legacyNoteID(roles[0].ID.String())
	req := protocol.NewRequest(n.ID(), protocol.Command{Kind: "delete_memory_entry", Data: protocol.CommandDeleteMemoryEntryPayload{ID: id, ExpectedRevision: 1}})
	accepted, err := n.Dispatch(ctx, n.ID(), req)
	if err == nil {
		result := <-accepted.Completion
		if result.Fault != nil {
			err = result.Fault
		}
	}
	closeErr := n.Stop(context.Background())
	if err != nil || closeErr != nil {
		t.Fatalf("delete imported entry: %v, close: %v", err, closeErr)
	}
	run(assembly)
	inspect(func(db *sql.Conn) error {
		rec, err := store.ReadPluginValue(store.WithUser(ctx, owners[0]), db, store.NativeMemoryReference(), entryPrefix+id)
		if err != nil {
			return err
		}
		if rec.Present || rec.Revision <= 1 {
			t.Fatalf("owner deletion was lost: %+v", rec)
		}
		return nil
	})
}

func TestNotebookMigrationSkipsNotesItCannotImport(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "profile")
	profile, err := node.OpenProfile(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var local, remote protocol.User
	roles := map[string]protocol.RoleID{}
	if err := profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		if local, err = store.LocalUser(ctx, db); err != nil {
			return err
		}
		if remote, err = store.CreateUser(ctx, db, "Remote"); err != nil {
			return err
		}
		for key, owner := range map[string]protocol.User{"good": local, "known": local, "blocked": remote} {
			role := protocol.DefaultRoleProfile()
			role.ID, role.Key, role.Name = protocol.NewRoleID(), key, key
			if _, _, err := store.ExecuteTeamCommand(store.WithUser(ctx, owner), db, protocol.Command{Kind: "put_role", Data: &protocol.CommandPutRolePayload{Role: role}}); err != nil {
				return err
			}
			roles[key] = role.ID
			if _, err := db.ExecContext(ctx, `INSERT INTO bot_notes(role,revision,text,undo) VALUES(?1,1,?2,'[]')`, role.ID.String(), "Notes of "+key); err != nil {
				return err
			}
		}
		// The known Bot already remembers its note under another entry.
		owned := store.WithCapturedUser(store.WithUser(ctx, local), local.ID)
		known := roles["known"].String()
		client := storageClient{migration: db}
		ops, err := client.putOperations(owned, memoryEntry{Summary: memorySummary{ID: legacyNoteID("seed"), Bot: &known, Kind: "reference", Title: "Seed"}, Body: "Notes of known"}, 0, nil)
		if err != nil {
			return err
		}
		for _, op := range ops {
			switch write := op.Data.(type) {
			case protocol.PluginTransactionOperationWritePayload:
				_, err = store.WritePluginValue(owned, db, store.NativeMemoryReference(), write.Key, write.Value, write.ExpectedRevision, nil)
			case protocol.PluginTransactionOperationIndexPayload:
				_, err = store.WritePluginValue(owned, db, store.NativeMemoryReference(), write.Key, write.Value, write.ExpectedRevision, &write.Index)
			}
			if err != nil {
				return err
			}
		}
		// The remote owner's full plugin storage makes its note fail to import.
		full := store.WithCapturedUser(store.WithUser(ctx, remote), remote.ID)
		for i := range 4096 {
			if _, err := store.WritePluginValue(full, db, store.NativeMemoryReference(), fmt.Sprintf("filler/%d", i), []byte("1"), 0, nil); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := profile.Close(); err != nil {
		t.Fatal(err)
	}
	assembly := moduleapi.Assembly{Modules: []moduleapi.Module{Module()}}
	start := func() {
		t.Helper()
		n, err := node.StartWithOptions(ctx, path, node.Options{Assembly: assembly})
		if err != nil {
			t.Fatalf("a note that cannot be imported blocked startup: %v", err)
		}
		if err := n.Stop(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	inspect := func(fn func(*sql.Conn) error) {
		t.Helper()
		p, err := node.OpenProfile(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := p.Close(); err != nil {
				t.Error(err)
			}
		}()
		if err := p.Store.Node.Write(ctx, fn); err != nil {
			t.Fatal(err)
		}
	}
	present := func(db *sql.Conn, owner protocol.User, key string) bool {
		t.Helper()
		rec, err := (storageClient{migration: db}).get(store.WithCapturedUser(store.WithUser(ctx, owner), owner.ID), entryPrefix+legacyNoteID(roles[key].String()))
		if err != nil {
			t.Fatal(err)
		}
		return rec.Present
	}
	marked := func(db *sql.Conn) bool {
		t.Helper()
		var count int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM agent_state WHERE key=?1", notebookMigration).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count == 1
	}
	start()
	inspect(func(db *sql.Conn) error {
		if marked(db) || !present(db, local, "good") || present(db, local, "known") {
			t.Fatal("a skipped note completed the migration or lost its neighbours")
		}
		_, err := db.ExecContext(ctx, "DELETE FROM plugin_space_values WHERE key LIKE 'filler/%'")
		return err
	})
	start()
	inspect(func(db *sql.Conn) error {
		if !marked(db) || !present(db, remote, "blocked") || !present(db, local, "good") || present(db, local, "known") {
			t.Fatal("the retry did not finish the migration")
		}
		return nil
	})
}

func TestRetiredRoleTimestampDecodesAndDisappears(t *testing.T) {
	seed := protocol.DefaultRoleProfile()
	seed.ID = protocol.NewRoleID()
	raw, err := json.Marshal(seed)
	if err != nil {
		t.Fatal(err)
	}
	raw = append(append(raw[:len(raw)-1], ','), []byte(`"memory_updated_at":123}`)...)
	var role protocol.RoleProfile
	if err := json.Unmarshal(raw, &role); err != nil {
		t.Fatal(err)
	}
	roundTrip, err := json.Marshal(role)
	if err != nil || bytes.Contains(roundTrip, []byte("memory_updated_at")) {
		t.Fatalf("old timestamp survived: %s, %v", roundTrip, err)
	}
}
