package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/authorization"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestLocalOAuthGrantsUpgradeIsolationAndRemoval(t *testing.T) {
	profile, node, original := schemaFixture(t)
	ctx := t.Context()
	pid, key, missingKind, emptyKind, retained := protocol.NewProviderID(), protocol.NewCredentialID(), protocol.NewCredentialID(), protocol.NewCredentialID(), protocol.NewCredentialID()
	cid := protocol.NewConnectorAccountID()
	provider := protocol.DefaultConversationProvider()
	provider.ID, provider.Name, provider.Api, provider.Authentication = pid, "fixture", protocol.ConversationModelApiChatCompletions, protocol.AuthenticationChatGptOAuth
	meta := map[string]any{"id": pid, "provider": provider, "listed": true, "authorizations": map[string]any{
		key.String():         map[string]any{"authentication": "chat_gpt_oauth", "key": "fixture-provider", "revision": 7},
		retained.String():    map[string]any{"authentication": "chat_gpt_oauth", "key": "fixture-retained", "revision": 2},
		missingKind.String(): map[string]any{"key": "fixture-legacy-key"},
		emptyKind.String():   map[string]any{"authentication": "", "key": "fixture-empty-key"},
	}}
	record := ConnectorRecord{ID: cid, Plugin: "fixture", Connector: "fixture", Method: protocol.PluginConnectorKindOauth2, State: protocol.PluginConnectorStateConnected, Revision: 2, AuthRevision: 1, GrantRevision: 3, Grant: &authorization.Issued{Access: "fixture-connector", Refresh: new("fixture-renewal")}}
	asJSON := func(v any) []byte {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	schemaExecute(t, original.Node, "DROP TABLE local_oauth_grants")
	schemaExecute(t, original.Node, "INSERT INTO providers(id,user,body,shared) SELECT ?,id,?,0 FROM users WHERE local=1", pid.String(), asJSON(meta))
	schemaExecute(t, original.Node, "INSERT INTO plugin_connections(id,plugin,connector,revision,user,body) SELECT ?,'fixture','fixture',2,id,? FROM users WHERE local=1", cid.String(), asJSON(record))
	if err := original.Close(); err != nil {
		t.Fatal(err)
	}
	storage := reopenSchemaFixture(t, profile, node)
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		var pbody, cbody string
		if err := db.QueryRowContext(ctx, "SELECT CAST(p.body AS TEXT),CAST(c.body AS TEXT) FROM providers p,plugin_connections c WHERE p.id=? AND c.id=?", pid.String(), cid.String()).Scan(&pbody, &cbody); err != nil {
			return err
		}
		if strings.Contains(pbody, "fixture-provider") || strings.Contains(cbody, "fixture-connector") || strings.Contains(cbody, "fixture-renewal") || !strings.Contains(pbody, "fixture-legacy-key") || !strings.Contains(pbody, "fixture-empty-key") {
			return fmt.Errorf("unexpected grant in parent metadata")
		}
		p, err := readProviderConfiguration(ctx, db, pid)
		if err != nil {
			return err
		}
		for id, want := range map[protocol.CredentialID]string{key: "fixture-provider", retained: "fixture-retained", missingKind: "fixture-legacy-key", emptyKind: "fixture-empty-key"} {
			if p.Authorizations[id].Key == nil || p.Authorizations[id].Key.Expose() != want {
				return fmt.Errorf("provider credential lost on upgrade")
			}
		}
		c, err := ReadConnectorRecord(ctx, db, cid)
		if err != nil {
			return err
		}
		if c.Grant == nil || c.Grant.Access != "fixture-connector" || c.Grant.Refresh == nil || *c.Grant.Refresh != "fixture-renewal" || c.GrantRevision != 3 {
			return fmt.Errorf("connector grant changed on upgrade")
		}
		other, err := CreateUser(ctx, db, "other")
		if err != nil {
			return err
		}
		outside := WithUser(ctx, other)
		if hidden, err := readProviderConfiguration(outside, db, pid); err != nil || hidden != nil {
			return fmt.Errorf("other user read provider")
		}
		if _, err := ReadConnectorRecord(outside, db, cid); err == nil {
			return fmt.Errorf("other user read connector")
		}
		value := p.Authorizations[key]
		value.Key = nil
		p.Authorizations[key] = value
		if err := saveProviderConfiguration(ctx, db, *p); err != nil {
			return err
		}
		grants, err := providerGrants.read(ctx, db, pid.String())
		if err != nil {
			return err
		}
		if len(grants) != 1 || grants[retained.String()].Expose() != "fixture-retained" {
			return fmt.Errorf("provider revocation cleared another grant or retained the revoked one")
		}
		c.Grant.Access = "fixture-renewed"
		c.GrantRevision++
		if err := saveConnectorRecord(ctx, db, c); err != nil {
			return err
		}
		c, err = ReadConnectorRecord(ctx, db, cid)
		if err != nil {
			return err
		}
		if c.Grant == nil || c.Grant.Access != "fixture-renewed" || c.GrantRevision != 4 {
			return fmt.Errorf("connector grant update lost")
		}
		c.Grant = nil
		if err := saveConnectorRecord(ctx, db, c); err != nil {
			return err
		}
		if grants, err := connectorGrants.read(ctx, db, cid.String()); err != nil || len(grants) != 0 {
			return fmt.Errorf("connector disconnect retained a grant")
		}
		if _, err = db.ExecContext(ctx, "DELETE FROM providers WHERE id=?", pid.String()); err != nil {
			return err
		}
		if grants, err := providerGrants.read(ctx, db, pid.String()); err != nil || len(grants) != 0 {
			return fmt.Errorf("deleted provider retained grants")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
