package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestStoreOpenModuleDB(t *testing.T) {
	ctx := context.Background()
	profile := filepath.Join(t.TempDir(), "profile")
	st, err := Open(ctx, profile, protocol.NodeID{1})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() {
		if err := st.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()

	for _, bad := range []string{"", "../escape", "UPPER", "a/b", "-leading"} {
		if _, err := st.OpenModuleDB(ctx, bad); err == nil {
			t.Fatalf("expected error for invalid namespace %q", bad)
		}
	}

	h1, err := st.OpenModuleDB(ctx, "sailry-code-tasks")
	if err != nil {
		t.Fatalf("OpenModuleDB: %v", err)
	}
	h2, err := st.OpenModuleDB(ctx, "sailry-code-tasks")
	if err != nil {
		t.Fatalf("OpenModuleDB cached: %v", err)
	}
	if h1 != h2 {
		t.Fatal("expected cached Handle for identical namespace")
	}

	seqBefore := h1.WriteSequence()
	if err := h1.Write(ctx, func(db *sql.Conn) error {
		if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS items (id INTEGER PRIMARY KEY, title TEXT NOT NULL)`); err != nil {
			return err
		}
		_, err := db.ExecContext(ctx, `INSERT INTO items (id, title) VALUES (1, 'hello')`)
		return err
	}); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if h1.WriteSequence() <= seqBefore {
		t.Fatalf("expected WriteSequence to advance: before=%d after=%d", seqBefore, h1.WriteSequence())
	}

	var title string
	if err := h1.Read(ctx, func(db *sql.Conn) error {
		return db.QueryRowContext(ctx, `SELECT title FROM items WHERE id = 1`).Scan(&title)
	}); err != nil {
		t.Fatalf("Read: %v", err)
	}
	if title != "hello" {
		t.Fatalf("title = %q, want %q", title, "hello")
	}

	dbFile := filepath.Join(profile, "storage", "modules", "sailry-code-tasks.turso")
	if _, err := os.Stat(dbFile); err != nil {
		t.Fatalf("expected module db file at %s: %v", dbFile, err)
	}
}
