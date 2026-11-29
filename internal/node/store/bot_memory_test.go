package store

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestBotMemoryReadIsScopedToProfile(t *testing.T) {
	t.Parallel()
	_, _, storage := schemaFixture(t)
	ctx := t.Context()
	err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		owner, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		other, err := CreateUser(ctx, db, "Other owner")
		if err != nil {
			return err
		}
		own, remote := WithUser(ctx, owner), WithUser(ctx, other)
		role := protocol.DefaultRoleProfile()
		role.ID, role.Key, role.Name = protocol.NewRoleID(), "review", "Review"
		if _, err = putRole(own, db, role, 0); err != nil {
			return err
		}
		text := "Owner’s notes"
		_, events, err := updateBotMemory(own, db, role.ID, 0, &text)
		if err != nil {
			return err
		}
		roles, err := ReadRoles(own, db)
		if err != nil {
			return err
		}
		if len(events) != 1 || len(roles) != 1 || roles[0].MemoryUpdatedAt <= 0 || roles[0].Revision != 1 {
			return errors.New("missing notebook metadata")
		}
		raw, err := json.Marshal(events)
		if err != nil || bytes.Contains(raw, []byte(text)) {
			return errors.New("notebook text appeared in the catalog event")
		}
		role.MemoryUpdatedAt = 1
		saved, err := putRole(own, db, role, roles[0].Revision)
		if err != nil || saved.MemoryUpdatedAt != roles[0].MemoryUpdatedAt {
			return errors.New("configuration edit overwrote the notebook timestamp")
		}
		if got, err := BotMemoryText(own, db, role.ID); err != nil || got != text {
			t.Fatalf("owner read %q, %v", got, err)
		}
		if got, err := BotMemoryText(remote, db, role.ID); err != nil || got != "" {
			t.Fatalf("foreign execution read %q, %v", got, err)
		}
		if _, _, err := readBotMemory(remote, db, role.ID); err == nil {
			t.Fatal("foreign controller read a Bot notebook")
		}
		if _, _, err := updateBotMemory(remote, db, role.ID, 1, &text); err == nil {
			t.Fatal("foreign controller edited a Bot notebook")
		}
		if _, err := db.ExecContext(own, "DELETE FROM roles WHERE id=?1", role.ID.String()); err != nil {
			return err
		}
		var count int
		if err := db.QueryRowContext(own, "SELECT COUNT(*) FROM bot_notes WHERE role=?1", role.ID.String()).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			t.Fatal("deleted Bot retained its notebook")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
