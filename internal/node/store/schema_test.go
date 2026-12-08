package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/turso"
)

var testProfileSchemaDDL = []string{
	`CREATE TABLE IF NOT EXISTS ssh_profiles (
    id TEXT PRIMARY KEY,
    user TEXT REFERENCES users(id),
    body BLOB NOT NULL,
    credential TEXT NOT NULL
);`,
	`CREATE TABLE IF NOT EXISTS database_profiles (
    id TEXT PRIMARY KEY,
    user TEXT REFERENCES users(id),
    body BLOB NOT NULL,
    password TEXT NOT NULL,
    password_target BLOB
);`,
	`CREATE TABLE IF NOT EXISTS terminals (
    id TEXT PRIMARY KEY,
    worktree TEXT REFERENCES worktrees(id) ON DELETE CASCADE,
    owner TEXT REFERENCES users(id),
    body BLOB NOT NULL
);`,
	`CREATE TABLE IF NOT EXISTS terminal_settings (
    singleton INTEGER PRIMARY KEY CHECK(singleton=1),
    body BLOB NOT NULL
);`,
}

func schemaFixture(t testing.TB) (string, protocol.NodeID, *Store) {
	t.Helper()
	profile := t.TempDir()
	var node protocol.NodeID
	node[0] = 1
	storage, err := openWithSchemaSync(context.Background(), profile, node, false, testProfileSchemaDDL...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := storage.Close(); err != nil {
			t.Error(err)
		}
	})
	return profile, node, storage
}

func TestHarnessFreshStoreHasNoCodeProfileTables(t *testing.T) {
	profile := t.TempDir()
	storage, err := Open(t.Context(), profile, protocol.NodeID{1})
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	if err := storage.Node.Read(t.Context(), func(db *sql.Conn) error {
		for _, table := range []string{"ssh_profiles", "database_profiles", "terminals", "terminal_settings"} {
			exists, err := tableExists(t.Context(), db, table)
			if err != nil {
				return err
			}
			if exists {
				t.Errorf("fresh Harness-only store unexpectedly created table %q", table)
			}
		}
		if list, err := ListSsh(t.Context(), db); err != nil || len(list) != 0 {
			t.Errorf("ListSsh on fresh Harness store = %v, %v", list, err)
		}
		if list, err := ListDatabases(t.Context(), db); err != nil || len(list) != 0 {
			t.Errorf("ListDatabases on fresh Harness store = %v, %v", list, err)
		}
		if list, err := ReadTerminals(t.Context(), db); err != nil || len(list) != 0 {
			t.Errorf("ReadTerminals on fresh Harness store = %v, %v", list, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func schemaExecute(t *testing.T, handle *Handle, query string, arguments ...any) {
	t.Helper()
	if err := handle.Write(context.Background(), func(connection *sql.Conn) error {
		_, err := connection.ExecContext(context.Background(), query, arguments...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func schemaInteger(t *testing.T, handle *Handle, query string) int64 {
	t.Helper()
	var value int64
	if err := handle.Read(context.Background(), func(connection *sql.Conn) error {
		return connection.QueryRowContext(context.Background(), query).Scan(&value)
	}); err != nil {
		t.Fatal(err)
	}
	return value
}

func reopenSchemaFixture(t *testing.T, profile string, node protocol.NodeID) *Store {
	t.Helper()
	storage, err := Open(context.Background(), profile, node)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := storage.Close(); err != nil {
			t.Error(err)
		}
	})
	return storage
}

func TestGenerationOneKeeps(t *testing.T) {
	t.Parallel()
	t.Run("persistent identity", func(t *testing.T) {
		directory := t.TempDir()
		first, err := link.OpenIdentity(directory)
		if err != nil {
			t.Fatal(err)
		}
		second, err := link.OpenIdentity(directory)
		if err != nil || first.ID() != second.ID() {
			t.Fatalf("identity changed: %v", err)
		}
		path := filepath.Join(directory, "link.key")
		if err := os.WriteFile(path, []byte("truncated"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := link.OpenIdentity(directory); err == nil {
			t.Fatal("corrupt identity accepted")
		}
		body, err := os.ReadFile(path)
		if err != nil || string(body) != "truncated" {
			t.Fatalf("corrupt identity was replaced: %v", err)
		}
	})
	profile, node, original := schemaFixture(t)
	schemaExecute(t, original.Node, "UPDATE node SET plugin_defaults=1")
	var initialTelemetry []byte
	if err := original.Node.Read(context.Background(), func(connection *sql.Conn) error {
		return connection.QueryRowContext(context.Background(), "SELECT body FROM telemetry_settings WHERE singleton=1").Scan(&initialTelemetry)
	}); err != nil {
		t.Fatal(err)
	}
	if err := original.Close(); err != nil {
		t.Fatal(err)
	}
	current := reopenSchemaFixture(t, profile, node)
	if got := schemaInteger(t, current.Node, "SELECT plugin_defaults FROM node"); got != 1 {
		t.Fatalf("current records were reset: %d", got)
	}
	var currentTelemetry []byte
	if err := current.Node.Read(context.Background(), func(connection *sql.Conn) error {
		return connection.QueryRowContext(context.Background(), "SELECT body FROM telemetry_settings WHERE singleton=1").Scan(&currentTelemetry)
	}); err != nil {
		t.Fatal(err)
	}
	if string(currentTelemetry) != string(initialTelemetry) {
		t.Fatal("current configuration changed on restart")
	}
	backups, err := filepath.Glob(filepath.Join(profile, "storage", "backups", "*"))
	if err != nil || len(backups) != 0 {
		t.Fatalf("current startup created a backup: %v, %v", backups, err)
	}
	t.Run("unused historical capture", func(t *testing.T) {
		profile, node, original := schemaFixture(t)
		ctx := context.Background()
		session, worktree := protocol.NewSessionID(), protocol.NewWorktreeID()
		config := protocol.DefaultSessionConfig()
		config.Provider, config.Model = protocol.NewProviderID(), "fixture"
		config.Mode, config.Permission = protocol.WorkModeCode, protocol.PermissionProject
		body, err := json.Marshal(config)
		if err != nil {
			t.Fatal(err)
		}
		roles, err := json.Marshal(protocol.DefaultRoleSnapshot())
		if err != nil {
			t.Fatal(err)
		}
		if err := original.Node.Write(ctx, func(connection *sql.Conn) error {
			row, err := NextCounter(ctx, connection, CounterSessions)
			if err != nil {
				return err
			}
			if _, err := connection.ExecContext(ctx, "INSERT INTO worktrees(id,path,main) VALUES(?1,'/fixture',1)", worktree.String()); err != nil {
				return err
			}
			if _, err := connection.ExecContext(ctx, "INSERT INTO sessions(rowid,id,worktree,revision) VALUES(?1,?2,?3,1)", row, session.String(), worktree.String()); err != nil {
				return err
			}
			if _, err := connection.ExecContext(ctx, "INSERT INTO session_revisions(session,revision,worktree,config,roles) VALUES(?1,1,?2,?3,?4)", session.String(), worktree.String(), body, roles); err != nil {
				return err
			}
			_, err = connection.ExecContext(ctx, "INSERT INTO session_revisions(session,revision,worktree,config,roles) VALUES(?1,0,?2,?3,?4)", session.String(), worktree.String(), []byte(`{"damaged":true}`), roles)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if err := original.Close(); err != nil {
			t.Fatal(err)
		}
		current := reopenSchemaFixture(t, profile, node)
		if err := current.Node.Read(ctx, func(connection *sql.Conn) error { return validateStored(ctx, connection) }); err == nil {
			t.Fatal("complete validation accepted damaged historical capture")
		}
		if err := current.Close(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestGenerationUnknownFails(t *testing.T) {
	t.Parallel()
	for _, literal := range []string{"NULL", "0", "-1", "2", "'1'", "1.0", "X'01'"} {
		t.Run(literal, func(t *testing.T) {
			t.Parallel()
			profile, node, original := schemaFixture(t)
			alteration, generation := "ALTER TABLE node DROP COLUMN storage_generation; ALTER TABLE node ADD COLUMN storage_generation; UPDATE node SET plugin_defaults=1,storage_generation="+literal, "SELECT quote(storage_generation) FROM node"
			schemaExecute(t, original.Node, alteration)
			schemaExecute(t, original.Knowledge, "UPDATE metadata SET version=7")
			if err := original.Close(); err != nil {
				t.Fatal(err)
			}
			opened, err := Open(context.Background(), profile, node)
			if opened != nil {
				_ = opened.Close()
			}
			if err == nil || !strings.Contains(err.Error(), "node.storage_generation") || !strings.Contains(err.Error(), "existing data was not changed") {
				t.Fatalf("unknown generation error: %v", err)
			}
			raw, err := OpenHandle(context.Background(), filepath.Join(profile, "storage", "node.turso"))
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			if got := schemaInteger(t, raw, "SELECT plugin_defaults FROM node"); got != 1 {
				t.Fatal("unsupported generation reset existing records")
			}
			var actual string
			if err := raw.Read(context.Background(), func(connection *sql.Conn) error {
				return connection.QueryRowContext(context.Background(), generation).Scan(&actual)
			}); err != nil {
				t.Fatal(err)
			}
			if actual != literal {
				t.Fatalf("generation changed: got %q, want %q", actual, literal)
			}
			if got := readOnlySchemaInteger(t, filepath.Join(profile, "storage", "knowledge.turso"), "SELECT version FROM metadata"); got != 7 {
				t.Fatalf("refused storage changed its derived database: %d", got)
			}
			if backups, err := filepath.Glob(filepath.Join(profile, "storage", "backups", "*")); err != nil || len(backups) != 0 {
				t.Fatalf("refused storage created a backup: %v, %v", backups, err)
			}
		})
	}
	t.Run("orphaned reference", func(t *testing.T) {
		t.Parallel()
		profile, node, original := schemaFixture(t)
		if err := original.Close(); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(profile, "storage", "node.turso")
		connector, err := turso.Connector(path, false)
		if err != nil {
			t.Fatal(err)
		}
		unchecked := sql.OpenDB(connector)
		unchecked.SetMaxOpenConns(1)
		_, err = unchecked.ExecContext(context.Background(), "PRAGMA foreign_keys=0; INSERT INTO session_attention(session,revision,unread) VALUES('orphan',1,0)")
		if err = errors.Join(err, unchecked.Close()); err != nil {
			t.Fatal(err)
		}
		// A current database is not scanned at each start: foreign keys are
		// enforced on every connection of ours, and one row written behind
		// them must not lock its user out.
		opened, err := Open(context.Background(), profile, node)
		if err != nil {
			t.Fatalf("start with an orphaned reference: %v", err)
		}
		if err := opened.Close(); err != nil {
			t.Fatal(err)
		}
		if got := readOnlySchemaInteger(t, path, "SELECT count(*) FROM session_attention"); got != 1 {
			t.Fatalf("the start changed its records: %d", got)
		}
		// A restore audits what it publishes.
		_, err = PrepareRestored(context.Background(), profile, node, profile, filepath.Join(t.TempDir(), "target"))
		if err == nil || !strings.Contains(err.Error(), "invalid stored reference in session_attention; existing data was not changed") {
			t.Fatalf("orphaned reference error: %v", err)
		}
		if got := readOnlySchemaInteger(t, path, "SELECT count(*) FROM session_attention"); got != 1 {
			t.Fatalf("refused storage changed its records: %d", got)
		}
	})
	t.Run("malformed native storage is untouched", func(t *testing.T) {
		t.Parallel()
		profile := t.TempDir()
		storage := filepath.Join(profile, "storage")
		if err := core.PrivateDirectory(storage); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(storage, "node.turso")
		body := []byte("malformed native storage")
		if err := os.WriteFile(path, body, 0o600); err != nil {
			t.Fatal(err)
		}
		preview := filepath.Join(storage, "node.sqlite")
		if err := os.WriteFile(preview, []byte("preview database"), 0o600); err != nil {
			t.Fatal(err)
		}
		opened, err := Open(context.Background(), profile, protocol.NodeID{})
		if opened != nil {
			_ = opened.Close()
		}
		if err == nil {
			t.Fatal("malformed native database was accepted")
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != string(body) {
			t.Fatalf("existing database changed: %q, %v", got, err)
		}
		if body, err := os.ReadFile(preview); err != nil || string(body) != "preview database" {
			t.Fatalf("preview database changed: %v", err)
		}
		for _, name := range []string{"knowledge.turso", "rust-archive", "backups"} {
			if _, err := os.Stat(filepath.Join(storage, name)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("refused native storage created %s: %v", name, err)
			}
		}
	})
}

func TestStartupAddsMissingObjects(t *testing.T) {
	t.Parallel()
	for _, item := range []struct {
		name, alteration, query string
		want                    int64
	}{
		{"table", "DROP TABLE hook_settings", "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='hook_settings'", 1},
		{"index", "DROP INDEX session_association_identity", "SELECT count(*) FROM sqlite_schema WHERE type='index' AND name='session_association_identity'", 1},
		{"legacy generation", "ALTER TABLE node DROP COLUMN storage_generation", "SELECT storage_generation FROM node WHERE singleton=1", 1},
		{"column", "ALTER TABLE sessions DROP COLUMN history_revision", "SELECT count(*) FROM pragma_table_info('sessions') WHERE name='history_revision'", 1},
		{"current empty roles", "DELETE FROM roles", "SELECT count(*) FROM roles", 0},
	} {
		t.Run(item.name, func(t *testing.T) {
			t.Parallel()
			profile, node, original := schemaFixture(t)
			schemaExecute(t, original.Node, item.alteration)
			if err := original.Close(); err != nil {
				t.Fatal(err)
			}
			current := reopenSchemaFixture(t, profile, node)
			if got := schemaInteger(t, current.Node, item.query); got != item.want {
				t.Fatalf("startup result: got %d, want %d", got, item.want)
			}
		})
	}
	t.Run("owned definitions", func(t *testing.T) {
		for _, item := range []struct{ actual, wanted string }{
			{"create table records(id integer primary key, /* value */ value text default 'Kept')", "CREATE TABLE records(id INTEGER PRIMARY KEY,value TEXT DEFAULT 'Kept')"},
			{"CREATE TABLE records(id INTEGER PRIMARY KEY,parent INTEGER,FOREIGN KEY(parent) REFERENCES parents(id))", "CREATE TABLE records(id INTEGER PRIMARY KEY,parent INTEGER REFERENCES parents(id))"},
			{`CREATE TABLE "agent_state" (owner TEXT NOT NULL, "key" TEXT NOT NULL, body BLOB NOT NULL, PRIMARY KEY(owner,"key"))`, `CREATE TABLE agent_state(owner TEXT NOT NULL,key TEXT NOT NULL,body BLOB NOT NULL,PRIMARY KEY(owner,key))`},
		} {
			actual, err := parseTable(item.actual)
			if err != nil {
				t.Fatal(err)
			}
			wanted, err := parseTable(item.wanted)
			if err != nil {
				t.Fatal(err)
			}
			if !sameTableShape(actual, wanted) {
				t.Fatal("equivalent controlled table clauses changed shape")
			}
			for name, declaration := range wanted.columns {
				if normalizeSQL(actual.columns[name]) != normalizeSQL(declaration) {
					t.Fatalf("equivalent column %q changed", name)
				}
			}
		}
		for _, item := range []struct{ actual, wanted string }{
			{`"key" TEXT`, `key TEXT NOT NULL`},
			{`"key" TEXT DEFAULT 'kept'`, `key TEXT DEFAULT 'Kept'`},
		} {
			actual, err := parseTable("CREATE TABLE records(" + item.actual + ")")
			if err != nil {
				t.Fatal(err)
			}
			wanted, err := parseTable("CREATE TABLE records(" + item.wanted + ")")
			if err != nil {
				t.Fatal(err)
			}
			if schemaColumn("records", "key", actual.columns["key"]) == schemaColumn("records", "key", wanted.columns["key"]) {
				t.Fatal("identifier quoting hid a changed column constraint or literal")
			}
		}
	})
}

func TestStartupPreservesLegacyCredentialRequests(t *testing.T) {
	t.Parallel()
	for _, additive := range []bool{false, true} {
		t.Run(fmt.Sprintf("additive=%t", additive), func(t *testing.T) {
			t.Parallel()
			profile, node, storage := schemaFixture(t)
			request := protocol.NewRequestID()
			body := []byte(`{"command":{"kind":"put_credential","value":"fixture-secret"}}`)
			schemaExecute(t, storage.Node, "INSERT INTO requests(caller,id,body,status) VALUES(?1,?2,?3,'completed')", node[:], request.String(), body)
			if additive {
				schemaExecute(t, storage.Node, "ALTER TABLE node DROP COLUMN storage_generation")
			}
			if err := storage.Close(); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				opened := reopenSchemaFixture(t, profile, node)
				var retained []byte
				var status string
				if err := opened.Node.Read(t.Context(), func(db *sql.Conn) error {
					return db.QueryRowContext(t.Context(), "SELECT body,status FROM requests WHERE caller=?1 AND id=?2", node[:], request.String()).Scan(&retained, &status)
				}); err != nil || string(retained) != string(body) || status != "completed" {
					t.Fatalf("legacy request was changed during startup: %v", err)
				}
				if got := schemaInteger(t, opened.Node, "SELECT storage_generation FROM node WHERE singleton=1"); got != 1 {
					t.Fatalf("normal additive schema update: generation %d", got)
				}
				if err := opened.Close(); err != nil {
					t.Fatal(err)
				}
			}
			wantBackups := 0
			if additive {
				wantBackups = 1
			}
			if backups, err := filepath.Glob(filepath.Join(profile, "storage", "backups", "*")); err != nil || len(backups) != wantBackups {
				t.Fatalf("unexpected schema backups: got %d, want %d, %v", len(backups), wantBackups, err)
			}
		})
	}
}

func TestProjectVisibilityMigrationPreservesExplicitChoices(t *testing.T) {
	t.Parallel()
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprintf("missing_visibility=%t", legacy), func(t *testing.T) {
			t.Parallel()
			profile, node, original := schemaFixture(t)
			project := protocol.NewProjectID()
			appearance, err := json.Marshal(protocol.DefaultProjectsAppearance())
			if err != nil {
				t.Fatal(err)
			}
			schemaExecute(t, original.Node, "INSERT INTO projects(id,name,path,appearance,visibility) VALUES(?1,'Original project',?2,?3,'private')", project.String(), filepath.Join(profile, "project"), appearance)
			if legacy {
				schemaExecute(t, original.Node, "ALTER TABLE projects DROP COLUMN visibility")
			}
			if err := original.Close(); err != nil {
				t.Fatal(err)
			}
			expected := "private"
			if legacy {
				expected = "shared"
			}
			for range 2 {
				current := reopenSchemaFixture(t, profile, node)
				var visibility string
				if err := current.Node.Read(t.Context(), func(db *sql.Conn) error {
					return db.QueryRowContext(t.Context(), "SELECT visibility FROM projects WHERE id=?1", project.String()).Scan(&visibility)
				}); err != nil || visibility != expected {
					t.Fatalf("project visibility = %q, want %q: %v", visibility, expected, err)
				}
				if err := current.Close(); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestUpdateBackupBeforeApply(t *testing.T) {
	t.Parallel()
	for _, invalid := range []bool{false, true} {
		t.Run(fmt.Sprintf("invalid=%t", invalid), func(t *testing.T) {
			t.Parallel()
			profile, node, original := schemaFixture(t)
			schemaExecute(t, original.Node, "DROP INDEX session_association_identity")
			if invalid {
				schemaExecute(t, original.Node, "UPDATE telemetry_settings SET body=X'7B' WHERE singleton=1")
			}
			if err := original.Close(); err != nil {
				t.Fatal(err)
			}
			current, err := Open(context.Background(), profile, node)
			if current != nil {
				defer current.Close()
			}
			if (err != nil) != invalid {
				t.Fatalf("update error: %v", err)
			}
			backups, globErr := filepath.Glob(filepath.Join(profile, "storage", "backups", "node-before-upgrade-*", "node.turso"))
			if globErr != nil {
				t.Fatal(globErr)
			}
			if invalid {
				if len(backups) != 0 {
					t.Fatalf("failed rehearsal published a backup: %v", backups)
				}
				if got := readOnlySchemaInteger(t, filepath.Join(profile, "storage", "node.turso"), "SELECT count(*) FROM sqlite_schema WHERE name='session_association_identity'"); got != 0 {
					t.Fatal("failed rehearsal applied the live update")
				}
				return
			}
			if len(backups) != 1 {
				t.Fatalf("private backups: %v", backups)
			}
			if err := core.PrivateDirectory(filepath.Dir(backups[0])); err != nil {
				t.Fatalf("backup directory is not private: %v", err)
			}
			assertPrivateDatabase(t, backups[0])
			if got := readOnlySchemaInteger(t, backups[0], "SELECT count(*) FROM sqlite_schema WHERE name='session_association_identity'"); got != 0 {
				t.Fatal("backup was captured after the update")
			}
			if got := schemaInteger(t, current.Node, "SELECT count(*) FROM sqlite_schema WHERE name='session_association_identity'"); got != 1 {
				t.Fatal("validated update was not applied")
			}
		})
	}
	t.Run("metadata scope", func(t *testing.T) {
		for _, item := range []struct {
			body     string
			conflict bool
		}{
			{`{"kind":"message","content":[{"type":"text","text":"goose.executable"},{"type":"tool_request","arguments":{"goose.executable":false},"tool_meta":{"goose.executable":true}}]}`, false},
			{`{"kind":"compaction","summary":{"content":[{"type":"tool_request","tool_meta":{"goose.external_dispatch":true}}]}}`, false},
			{`{"kind":"operation","operation":"tool_meta","patch":{"goose.executable":false,"sailry.executable":false}}`, false},
			{`{"kind":"operation","operation":"tool_meta","patch":{"goose.executable":true,"sailry.executable":false}}`, true},
		} {
			var body any
			if err := json.Unmarshal([]byte(item.body), &body); err != nil {
				t.Fatal(err)
			}
			changed, err := upgradeRecordMetadata(body)
			if (err != nil) != item.conflict {
				t.Fatalf("metadata upgrade: %v", err)
			}
			if !item.conflict {
				if !changed {
					t.Fatal("declared metadata was not updated")
				}
				if again, err := upgradeRecordMetadata(body); err != nil || again {
					t.Fatalf("metadata update did not converge: %t, %v", again, err)
				}
			}
		}
	})
}

func TestFreshSchemaReferenceAuditAndCache(t *testing.T) {
	t.Parallel()
	_, _, storage := schemaFixture(t)
	ctx := t.Context()
	if err := storage.Node.Read(ctx, func(connection *sql.Conn) error {
		return auditReferences(ctx, connection)
	}); err != nil {
		t.Fatalf("fresh store failed foreign-key reference audit: %v", err)
	}
	first, err := referenceSchema(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first[schemaObject{"table", "mutated_probe"}] = "CREATE TABLE mutated_probe(id INTEGER)"
	second, err := referenceSchema(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, leaked := second[schemaObject{"table", "mutated_probe"}]; leaked {
		t.Fatal("cached referenceSchema returned a shared mutable map")
	}
}

func TestStartupReconcilesExtraColumnsAndChangedIndexes(t *testing.T) {
	t.Parallel()
	t.Run("extra compatible columns preserved", func(t *testing.T) {
		t.Parallel()
		profile, node, original := schemaFixture(t)
		schemaExecute(t, original.Node, "ALTER TABLE dispatch_jobs ADD COLUMN future_flag INTEGER NOT NULL DEFAULT 0")
		schemaExecute(t, original.Node, "ALTER TABLE dispatch_jobs ADD COLUMN future_note TEXT")
		if err := original.Close(); err != nil {
			t.Fatal(err)
		}
		current := reopenSchemaFixture(t, profile, node)
		if got := schemaInteger(t, current.Node, "SELECT count(*) FROM pragma_table_info('dispatch_jobs') WHERE name IN ('future_flag','future_note')"); got != 2 {
			t.Fatalf("extra compatible columns were not preserved: got %d, want 2", got)
		}
		if backups, err := filepath.Glob(filepath.Join(profile, "storage", "backups", "*")); err != nil || len(backups) != 0 {
			t.Fatalf("compatible extra columns created unexpected backups: %v, %v", backups, err)
		}
	})
	t.Run("extra non-default not-null column dropped", func(t *testing.T) {
		t.Parallel()
		profile, node, original := schemaFixture(t)
		schemaExecute(t, original.Node, "ALTER TABLE dispatch_jobs ADD COLUMN legacy_required TEXT NOT NULL")
		if err := original.Close(); err != nil {
			t.Fatal(err)
		}
		current := reopenSchemaFixture(t, profile, node)
		if got := schemaInteger(t, current.Node, "SELECT count(*) FROM pragma_table_info('dispatch_jobs') WHERE name='legacy_required'"); got != 0 {
			t.Fatalf("incompatible extra column was not dropped: got %d, want 0", got)
		}
		if backups, err := filepath.Glob(filepath.Join(profile, "storage", "backups", "node-before-upgrade-*")); err != nil || len(backups) != 1 {
			t.Fatalf("expected 1 pre-upgrade backup, got %v, %v", backups, err)
		}
	})
	t.Run("changed index rebuilt", func(t *testing.T) {
		t.Parallel()
		profile, node, original := schemaFixture(t)
		schemaExecute(t, original.Node, "DROP INDEX dispatch_jobs_status; CREATE INDEX dispatch_jobs_status ON dispatch_jobs(package,status)")
		if err := original.Close(); err != nil {
			t.Fatal(err)
		}
		current := reopenSchemaFixture(t, profile, node)
		var sqlText string
		if err := current.Node.Read(t.Context(), func(db *sql.Conn) error {
			return db.QueryRowContext(t.Context(), "SELECT sql FROM sqlite_schema WHERE type='index' AND name='dispatch_jobs_status'").Scan(&sqlText)
		}); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ToLower(sqlText), "package") {
			t.Fatalf("changed index was not rebuilt: %q", sqlText)
		}
		if backups, err := filepath.Glob(filepath.Join(profile, "storage", "backups", "node-before-upgrade-*")); err != nil || len(backups) != 1 {
			t.Fatalf("expected 1 pre-upgrade backup, got %v, %v", backups, err)
		}
	})
}

func TestStartupRebuildsChangedTablesAndRecoversKnowledge(t *testing.T) {
	t.Parallel()
	t.Run("changed column definition rebuilt preserving rows", func(t *testing.T) {
		t.Parallel()
		profile, node, original := schemaFixture(t)
		ex, err := original.Node.Exclusive(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		_, err = ex.Connection().ExecContext(t.Context(), `
			PRAGMA foreign_keys=OFF;
			DROP TABLE standing_approvals;
			CREATE TABLE standing_approvals (
				id TEXT PRIMARY KEY,
				user TEXT NOT NULL REFERENCES users(id),
				module TEXT NOT NULL,
				operation TEXT NOT NULL,
				project TEXT REFERENCES projects(id),
				revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0),
				max_uses INTEGER CHECK(max_uses IS NULL OR max_uses>0),
				uses INTEGER,
				expires_at_ms INTEGER,
				created_at_ms INTEGER NOT NULL,
				revoked_at_ms INTEGER,
				note BLOB
			);
			INSERT INTO standing_approvals(id,user,module,operation,revision,uses,created_at_ms,note)
			VALUES('sa-rebuild-1',(SELECT id FROM users LIMIT 1),'files','write',1,NULL,100,'');
			PRAGMA foreign_keys=ON;
		`)
		ex.Close()
		if err != nil {
			t.Fatal(err)
		}
		if err := original.Close(); err != nil {
			t.Fatal(err)
		}
		current := reopenSchemaFixture(t, profile, node)
		var id string
		var uses int64
		if err := current.Node.Read(t.Context(), func(db *sql.Conn) error {
			return db.QueryRowContext(t.Context(), "SELECT id, uses FROM standing_approvals WHERE id='sa-rebuild-1'").Scan(&id, &uses)
		}); err != nil {
			t.Fatalf("rebuilt standing_approvals row missing: %v", err)
		}
		if id != "sa-rebuild-1" || uses != 0 {
			t.Fatalf("rebuilt row = (%q, %d), want (%q, 0)", id, uses, "sa-rebuild-1")
		}
		if backups, err := filepath.Glob(filepath.Join(profile, "storage", "backups", "node-before-upgrade-*")); err != nil || len(backups) != 1 {
			t.Fatalf("expected 1 pre-upgrade backup, got %v, %v", backups, err)
		}
	})
	t.Run("changed table constraints rebuilt preserving rows", func(t *testing.T) {
		t.Parallel()
		profile, node, original := schemaFixture(t)
		ex, err := original.Node.Exclusive(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		_, err = ex.Connection().ExecContext(t.Context(), `
			PRAGMA foreign_keys=OFF;
			DROP TABLE standing_approvals;
			CREATE TABLE standing_approvals (
				id TEXT PRIMARY KEY,
				user TEXT NOT NULL REFERENCES users(id),
				module TEXT NOT NULL,
				operation TEXT NOT NULL,
				project TEXT REFERENCES projects(id),
				revision INTEGER NOT NULL DEFAULT 1,
				max_uses INTEGER,
				uses INTEGER NOT NULL DEFAULT 0,
				expires_at_ms INTEGER,
				created_at_ms INTEGER NOT NULL,
				revoked_at_ms INTEGER,
				note TEXT NOT NULL DEFAULT ''
			);
			INSERT INTO standing_approvals(id,user,module,operation,revision,uses,created_at_ms,note)
			VALUES('sa-constraint-1',(SELECT id FROM users LIMIT 1),'files','write',1,2,200,'ok');
			PRAGMA foreign_keys=ON;
		`)
		ex.Close()
		if err != nil {
			t.Fatal(err)
		}
		if err := original.Close(); err != nil {
			t.Fatal(err)
		}
		current := reopenSchemaFixture(t, profile, node)
		if got := schemaInteger(t, current.Node, "SELECT uses FROM standing_approvals WHERE id='sa-constraint-1'"); got != 2 {
			t.Fatalf("rebuilt standing_approvals row uses = %d, want 2", got)
		}
	})
	t.Run("corrupt or mismatched derived knowledge index auto-rebuilds", func(t *testing.T) {
		t.Parallel()
		for _, mode := range []string{"garbage", "bad_version"} {
			t.Run(mode, func(t *testing.T) {
				t.Parallel()
				profile, node, original := schemaFixture(t)
				if mode == "bad_version" {
					schemaExecute(t, original.Knowledge, "UPDATE metadata SET version=99")
				}
				if err := original.Close(); err != nil {
					t.Fatal(err)
				}
				if mode == "garbage" {
					if err := os.WriteFile(filepath.Join(profile, "storage", "knowledge.turso"), []byte("corrupt-knowledge-index"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				reopened, err := Open(t.Context(), profile, node)
				if err != nil {
					t.Fatalf("Open failed with damaged knowledge index (%s): %v", mode, err)
				}
				defer reopened.Close()
				if got := schemaInteger(t, reopened.Knowledge, "SELECT version FROM metadata WHERE singleton=1"); got != 1 {
					t.Fatalf("recovered knowledge version = %d, want 1", got)
				}
				archived, err := filepath.Glob(filepath.Join(profile, "storage", "backups", "knowledge-recovered-*", "knowledge.turso"))
				if err != nil || len(archived) != 1 {
					t.Fatalf("expected 1 archived knowledge.turso, got %v, %v", archived, err)
				}
			})
		}
	})
}

func readOnlySchemaInteger(t *testing.T, path, query string) int64 {
	t.Helper()
	connector, err := turso.Connector(path, true)
	if err != nil {
		t.Fatal(err)
	}
	database := sql.OpenDB(connector)
	defer database.Close()
	var value int64
	if err := database.QueryRowContext(context.Background(), query).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestSchemaPlanHelpersAndKnowledgeCancelPassthrough(t *testing.T) {
	t.Parallel()

	if canDropExtraColumn("id TEXT PRIMARY KEY") {
		t.Fatal("PRIMARY KEY extra column must not be droppable via ALTER TABLE")
	}
	if canDropExtraColumn("code TEXT UNIQUE NOT NULL") {
		t.Fatal("UNIQUE extra column must not be droppable via ALTER TABLE")
	}
	if !canDropExtraColumn("legacy TEXT NOT NULL") {
		t.Fatal("plain NOT NULL extra column should be droppable")
	}

	if got := columnDefaultSQL("t", "n", "n INTEGER NOT NULL"); got != "0" {
		t.Fatalf("INTEGER default = %q, want 0", got)
	}
	if got := columnDefaultSQL("t", "b", "b BLOB NOT NULL"); got != "X''" {
		t.Fatalf("BLOB default = %q, want X''", got)
	}
	if got := columnDefaultSQL("t", "s", "s TEXT NOT NULL"); got != "''" {
		t.Fatalf("TEXT default = %q, want ''", got)
	}

	// Cancelled context must pass through openOrRecoverKnowledge without archiving/wiping.
	dir := t.TempDir()
	kpath := filepath.Join(dir, "knowledge.turso")
	if err := os.WriteFile(kpath, []byte("keep-me"), 0o600); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := openOrRecoverKnowledge(cancelled, dir); !errors.Is(err, context.Canceled) {
		t.Fatalf("openOrRecoverKnowledge(cancelled) = %v, want context.Canceled", err)
	}
	data, err := os.ReadFile(kpath)
	if err != nil || string(data) != "keep-me" {
		t.Fatalf("cancelled openOrRecoverKnowledge unexpectedly modified knowledge.turso: %q, %v", string(data), err)
	}
}
