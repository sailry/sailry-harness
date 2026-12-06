package store

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestStartupPrunesIncompatibleStoredPlugins(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	profile, node, original := schemaFixture(t)

	goodDigest := strings.Repeat("a", 64)
	badDigest := strings.Repeat("b", 64)
	goodVersion := "1.0.0"
	goodInfo := protocol.PluginInfo{
		Summary: protocol.PluginSummary{
			Name:          "compatible-plugin",
			Version:       &goodVersion,
			Digest:        goodDigest,
			Revision:      1,
			Enabled:       true,
			Compatibility: protocol.PluginCompatibility{Kind: "compatible"},
		},
	}
	goodBody, err := json.Marshal(goodInfo)
	if err != nil {
		t.Fatal(err)
	}
	badBody := []byte(`{"summary":{"name":"legacy-code-index","version":"0.1.0","digest":"` + badDigest + `","revision":1,"enabled":true},"extension":{"api_version":"v1","actions":["code.index.read"]}}`)

	var localUserID string
	if err := original.Node.Write(ctx, func(db *sql.Conn) error {
		local, err := LocalUser(ctx, db)
		if err != nil {
			return err
		}
		localUserID = local.ID.String()
		if _, err := db.ExecContext(ctx, "INSERT INTO plugins(name,revision,settings_revision,installed,body) VALUES(?1,1,0,1,?2)", "compatible-plugin", goodBody); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO plugins(name,revision,settings_revision,installed,body) VALUES(?1,1,0,1,?2)", "legacy-code-index", badBody); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO plugin_user_installations(user,name,revision,settings_revision,installed,body) VALUES(?1,?2,1,0,1,?3)", localUserID, "compatible-plugin", goodBody); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO plugin_user_installations(user,name,revision,settings_revision,installed,body) VALUES(?1,?2,1,0,1,?3)", localUserID, "legacy-code-index", badBody); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO plugin_packages(digest,name,body) VALUES(?1,?2,?3)", goodDigest, "compatible-plugin", goodBody); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO plugin_packages(digest,name,body) VALUES(?1,?2,?3)", badDigest, "legacy-code-index", badBody); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO dispatch_user_handlers(user,package,name,source,topic,body,reference) VALUES(?1,'legacy-code-index','on-event','legacy-code-index','tick',X'7B7D',X'7B7D')", localUserID); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := original.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := reopenSchemaFixture(t, profile, node)
	defer func() {
		if err := reopened.Close(); err != nil {
			t.Fatal(err)
		}
	}()

	if err := reopened.Node.Read(ctx, func(db *sql.Conn) error {
		var count int
		for _, check := range []struct {
			query string
			args  []any
			want  int
		}{
			{"SELECT count(*) FROM plugins WHERE name='legacy-code-index'", nil, 0},
			{"SELECT count(*) FROM plugins WHERE name='compatible-plugin'", nil, 1},
			{"SELECT count(*) FROM plugin_user_installations WHERE name='legacy-code-index'", nil, 0},
			{"SELECT count(*) FROM plugin_user_installations WHERE name='compatible-plugin'", nil, 1},
			{"SELECT count(*) FROM plugin_packages WHERE digest=?1", []any{badDigest}, 0},
			{"SELECT count(*) FROM plugin_packages WHERE digest=?1", []any{goodDigest}, 1},
			{"SELECT count(*) FROM dispatch_user_handlers WHERE package='legacy-code-index'", nil, 0},
		} {
			if err := db.QueryRowContext(ctx, check.query, check.args...).Scan(&count); err != nil {
				return err
			}
			if count != check.want {
				t.Errorf("%s: got %d, want %d", check.query, count, check.want)
			}
		}
		return validateStored(ctx, db)
	}); err != nil {
		t.Fatal(err)
	}
}
