package store

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProviderPKCEGrantProtection(t *testing.T) {
	_, node, storage := schemaFixture(t)
	ctx := t.Context()
	defer UseEphemeralProviderGrantKey(node)()
	pid, id := protocol.NewProviderID(), protocol.NewCredentialID()
	p := protocol.DefaultConversationProvider()
	p.ID, p.Name, p.Api, p.Authentication = pid, "fixture", protocol.ConversationModelApiChatCompletions, protocol.AuthenticationPlugin
	p.Credential = &protocol.CredentialRef{Node: node, ID: id}
	save := func(db *sql.Conn, revision uint64, secret string) error {
		grant := protocol.NewSecret(fmt.Sprintf(`{"kind":"plugin","record":{"target":{"declaration":{"flow":{"kind":"pkce"}}},"issued":{"access":"private-access","refresh":%q}}}`, secret))
		return saveProviderConfiguration(ctx, db, providerConfiguration{ID: pid, Listed: true, Provider: &p, Authorizations: map[protocol.CredentialID]providerAuthorization{id: {Authentication: p.Authentication, Revision: revision, Key: &grant}}})
	}
	check := func(db *sql.Conn, want string, revision uint64) error {
		var body, meta string
		if err := db.QueryRowContext(ctx, "SELECT CAST(p.body AS TEXT),CAST(g.body AS TEXT) FROM providers p JOIN local_oauth_grants g ON g.provider=p.id WHERE p.id=?", pid.String()).Scan(&meta, &body); err != nil {
			return err
		}
		if strings.Contains(meta+body, "private-") || !strings.Contains(body, sealedGrantPrefix) {
			return errors.New("credential was not protected")
		}
		saved, err := readProviderConfiguration(ctx, db, pid)
		if err != nil {
			return err
		}
		entry := saved.Authorizations[id]
		if entry.Key == nil || !strings.Contains(entry.Key.Expose(), want) || entry.Revision != revision {
			return errors.New("incorrect active grant")
		}
		raw, err := providerGrants.read(ctx, db, pid.String())
		if err != nil {
			return err
		}
		if _, err = openProviderGrant(ctx, db, pid, protocol.NewCredentialID(), revision, raw[id.String()]); err == nil {
			return errors.New("slot substitution was allowed")
		}
		if _, err = openProviderGrant(ctx, db, pid, id, revision+1, raw[id.String()]); err == nil {
			return errors.New("revision substitution was allowed")
		}
		return nil
	}
	write := func(fn func(*sql.Conn) error) {
		t.Helper()
		if err := storage.Node.Write(ctx, fn); err != nil {
			t.Fatal(err)
		}
	}
	write(func(db *sql.Conn) error { return save(db, 1, "private-refresh") })
	abort := errors.New("test rollback")
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		if err := save(db, 2, "private-rotated"); err != nil {
			return err
		}
		return abort
	}); !errors.Is(err, abort) {
		t.Fatal("failed to simulate a rollback")
	}
	write(func(db *sql.Conn) error {
		if err := check(db, "private-refresh", 1); err != nil {
			return err
		}
		if err := save(db, 2, "private-rotated"); err != nil {
			return err
		}
		return check(db, "private-rotated", 2)
	})
	// Restoring a profile without its OS key must not affect other reads, or
	// drop the locked records on a metadata edit.
	profile := hex.EncodeToString(node[:])
	grantKeys.Lock()
	original := grantKeys.byProfile[profile]
	grantKeys.Unlock()
	UseEphemeralProviderGrantKey(node)
	write(func(db *sql.Conn) error {
		saved, err := readProviderConfiguration(ctx, db, pid)
		if err != nil {
			return err
		}
		if saved.Authorizations[id].Key != nil {
			return errors.New("unexpected key for locked credential")
		}
		return saveProviderConfiguration(ctx, db, *saved)
	})
	grantKeys.Lock()
	grantKeys.byProfile[profile] = original
	grantKeys.Unlock()
	write(func(db *sql.Conn) error {
		if err := check(db, "private-rotated", 2); err != nil {
			return err
		}
		saved, err := readProviderConfiguration(ctx, db, pid)
		if err != nil {
			return err
		}
		entry := saved.Authorizations[id]
		entry.Key = nil
		entry.Revision++
		saved.Authorizations[id] = entry
		if err := saveProviderConfiguration(ctx, db, *saved); err != nil {
			return err
		}
		rows, err := providerGrants.read(ctx, db, pid.String())
		if len(rows) != 0 {
			return errors.New("revoked grant retained")
		}
		return err
	})
}

func TestProviderPKCEGrantProtectionNoDowngrade(t *testing.T) {
	_, node, storage := schemaFixture(t)
	defer UseEphemeralProviderGrantKey(node)()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := storage.Node.Write(t.Context(), func(db *sql.Conn) error {
		_, err := sealProviderGrant(ctx, db, protocol.NewProviderID(), protocol.NewCredentialID(), 1, protocol.NewSecret("private-access"))
		return err
	})
	if !errors.Is(err, errGrantProtection) {
		t.Fatalf("expected generic storage failure, got %v", err)
	}
}
