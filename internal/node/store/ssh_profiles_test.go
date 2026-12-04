package store

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSshProfileNotesRoundTripAndValidation(t *testing.T) {
	_, _, storage := schemaFixture(t)
	ctx := t.Context()
	secret := "ssh-notes-secret"
	profile := protocol.SshProfile{
		ID:             protocol.NewSshID(),
		Name:           "Prod Bastion",
		Notes:          "  Primary East Bastion  ",
		Host:           "bastion.example",
		Port:           22,
		Username:       "deploy",
		Authentication: protocol.SshAuthenticationPassword,
	}

	var saved protocol.SshProfile
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		saved, err = databaseFixtureSsh(ctx, db, profile, 0, &secret)
		return err
	}); err != nil {
		t.Fatalf("save SSH profile with notes: %v", err)
	}
	if saved.Notes != "Primary East Bastion" {
		t.Fatalf("saved.Notes = %q, want trimmed notes", saved.Notes)
	}

	var listed []protocol.SshProfile
	if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		listed, err = ListSsh(ctx, db)
		return err
	}); err != nil {
		t.Fatalf("ListSsh: %v", err)
	}
	if len(listed) != 1 || listed[0].Notes != "Primary East Bastion" {
		t.Fatalf("listed SSH profiles = %+v, want notes preserved", listed)
	}

	invalidCases := []struct {
		name  string
		notes string
	}{
		{name: "too_long", notes: strings.Repeat("a", 513)},
		{name: "control_char", notes: "line1\nline2"},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			bad := saved
			bad.Notes = tc.notes
			err := storage.Node.Write(ctx, func(db *sql.Conn) error {
				_, err := databaseFixtureSsh(ctx, db, bad, saved.Revision, nil)
				return err
			})
			if err == nil {
				t.Fatalf("expected error for invalid notes %q", tc.name)
			}
		})
	}
}
