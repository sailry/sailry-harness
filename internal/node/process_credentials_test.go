//go:build !sailry_no_connectors

package node

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProcessCredentialRequiresPrincipalAndDeclaredOrigin(t *testing.T) {
	ctx := t.Context()
	n, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{Headless: true, MCP: fixtureMCPOptions()})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Stop(context.Background())

	var owner, other protocol.User
	if err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		owner, err = store.LocalUser(ctx, db)
		if err != nil {
			return err
		}
		other, err = store.CreateUser(ctx, db, "Second")
		return err
	}); err != nil {
		t.Fatal(err)
	}

	actor := store.WithUser(ctx, owner)
	if _, err := InspectForTesting(n).ConnectBuiltInSecretAccount(actor, protocol.ConnectorKindGitHub, "fixture", "git.example.test", "fixture-user"); err != nil {
		t.Fatal(err)
	}
	const target = "https://git.example.test/team/project.git"
	for _, tc := range []struct {
		name  string
		actor context.Context
		url   string
		kind  protocol.ConnectorKind
		want  bool
	}{
		{"owner", actor, target, protocol.ConnectorKindGitHub, true},
		{"other principal", store.WithUser(ctx, other), target, protocol.ConnectorKindGitHub, false},
		{"no principal", ctx, target, protocol.ConnectorKindGitHub, false},
		{"wrong kind", actor, target, protocol.ConnectorKindSentry, false},
		{"other origin", actor, "https://other.example.test/repo.git", protocol.ConnectorKindGitHub, false},
		{"host suffix", actor, "https://git.example.test.invalid/repo.git", protocol.ConnectorKindGitHub, false},
		{"other port", actor, "https://git.example.test:8443/repo.git", protocol.ConnectorKindGitHub, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, err := n.processCredential(tc.actor, tc.url, []protocol.ConnectorKind{tc.kind})
			if err != nil {
				t.Fatal(err)
			}
			if tc.want {
				if value == nil || value.Username != "fixture-user" || value.Password.Expose() != "fixture" {
					t.Fatal("wrong process credential")
				}
			} else if value != nil {
				t.Fatal("an out-of-scope request returned credentials")
			}
		})
	}
}
