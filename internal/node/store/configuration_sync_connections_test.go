package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/authorization"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestConfigurationSyncConnectionRequiresUsableAccessDuringRenewal(t *testing.T) {
	t.Parallel()
	_, node, profile := schemaFixture(t)
	ctx := t.Context()
	future := uint64(time.Now().Add(time.Hour).UnixMilli())
	expired := uint64(1)
	err := profile.Node.Write(ctx, func(db *sql.Conn) error {
		info := pluginTestInfo("grant-fixture", 'c')
		extension := protocol.DefaultPluginExtension()
		extension.ApiVersion = "v1"
		decl := protocol.PluginConnectorDeclaration{
			ID: "account", Accounts: protocol.PluginConnectorAccountsSingle,
			Origins: []string{"https://example.test"},
			Auth:    []protocol.PluginConnectorAuth{{Kind: "mcp_oauth", Data: protocol.PluginConnectorAuthMcpOauthPayload{Server: "example"}}},
		}
		extension.Connectors = []protocol.PluginConnectorDeclaration{decl}
		info.Extension = &extension
		info, err := InstallPlugin(ctx, db, info, 0, true)
		if err != nil {
			return err
		}
		record := ConnectorRecord{
			ID: protocol.NewRequestID(), Plugin: info.Summary.Name, Connector: decl.ID,
			Method: protocol.PluginConnectorKindMcpOauth, State: protocol.PluginConnectorStateConnected,
			Enabled: true, Revision: 1, AuthRevision: 1, GrantRevision: 1,
			Bound: connectorBound(info, decl, protocol.PluginConnectorKindMcpOauth),
		}
		for _, test := range []struct {
			name, marker string
			expiry       *uint64
			usable       bool
		}{
			{"ready without expiry", "", nil, true},
			{"pending without expiry", "renewal_pending", nil, false},
			{"pending and unexpired", "renewal_pending", &future, true},
			{"uncertain without expiry", "renewal_uncertain", nil, false},
			{"uncertain and unexpired", "renewal_uncertain", &future, true},
			{"uncertain and expired", "renewal_uncertain", &expired, false},
			{"rejected and unexpired", "renewal_rejected", &future, false},
		} {
			record.Grant = &authorization.Issued{Access: "fixture-access", ExpiresAtMs: test.expiry}
			if test.marker != "" {
				record.Grant.Extra = map[string]string{test.marker: "true"}
			}
			if err := saveConnectorRecord(ctx, db, record); err != nil {
				return err
			}
			var document ConfigurationDocument
			if err := exportSyncConnections(ctx, db, node, &document); err != nil {
				return err
			}
			if len(document.Connections) != 1 {
				return fmt.Errorf("%s: expected one exported account", test.name)
			}
			entry := document.Connections[0]
			if entry.Connected != test.usable || (entry.Access != nil) != test.usable {
				projection, err := ConnectionProjection(ctx, db, record)
				return fmt.Errorf("%s: unexpected export state %s (projection error %v, consent %v)", test.name, projection.State, err, projection.Consent)
			}
			if err := importSyncConnections(&configurationImporter{ctx: ctx, db: db}, document); err != nil {
				return err
			}
			mirror, err := ReadConnectorRecord(ctx, db, record.ID)
			if err != nil {
				return err
			}
			if (mirror.Grant != nil) != test.usable {
				return fmt.Errorf("%s: wrong mirrored access state", test.name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestConfigurationSyncConnectionMirrorsOnlyOwnerAndDeclaredFields(t *testing.T) {
	t.Parallel()
	_, _, profile := schemaFixture(t)
	ctx := t.Context()
	err := profile.Node.Write(ctx, func(db *sql.Conn) error {
		makeScope := func(name string) context.Context {
			user, err := CreateUser(ctx, db, name)
			if err != nil {
				t.Fatal(err)
			}
			return WithCapturedUser(WithUser(ctx, user), user.ID)
		}
		first, second := makeScope("desk-one"), makeScope("desk-two")
		gh := NativeGitHubConnectorReference()
		entry := ConfigurationConnection{Method: protocol.PluginConnectorKindSecret, ID: protocol.NewRequestID(), Plugin: gh.Name, Digest: gh.Digest, Connector: "github", Enabled: true, Connected: true,
			Secrets: map[string]protocol.Secret{"token": protocol.NewSecret("fixture-service-credential")}}
		document := ConfigurationDocument{Connections: []ConfigurationConnection{entry}}
		for _, scoped := range []context.Context{first, second, first} {
			if err := importSyncConnections(&configurationImporter{ctx: scoped, db: db}, document); err != nil {
				return err
			}
		}
		var one, two ConfigurationDocument
		if err := exportSyncConnections(first, db, protocol.NodeID{}, &one); err != nil {
			return err
		}
		if err := exportSyncConnections(second, db, protocol.NodeID{}, &two); err != nil {
			return err
		}
		if len(one.Connections) != 1 || len(two.Connections) != 1 || one.Connections[0].ID == two.Connections[0].ID {
			t.Fatal("mirrored accounts overlapped")
		}
		records, err := ownerConnections(first, db)
		if err != nil {
			return err
		}
		if records[0].Revision != 1 || records[0].State != protocol.PluginConnectorStateConnected {
			t.Fatal("unchanged account changed revision or state")
		}
		if err := importSyncConnections(&configurationImporter{ctx: first, db: db}, ConfigurationDocument{}); err != nil {
			return err
		}
		other, err := ownerConnections(second, db)
		if err != nil {
			return err
		}
		if len(other) != 1 || other[0].Secrets["token"].Expose() != "fixture-service-credential" {
			t.Fatal("deletion changed another owner")
		}
		entry.Secrets["undeclared"] = protocol.NewSecret("unexpected")
		if err := importSyncConnections(&configurationImporter{ctx: first, db: db}, document); err == nil {
			t.Fatal("undeclared secret accepted")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestConfigurationSyncConnectionsEmitsEventsWhenRowsChange(t *testing.T) {
	t.Parallel()
	_, node, profile := schemaFixture(t)
	ctx := t.Context()
	future := uint64(time.Now().Add(time.Hour).UnixMilli())
	hasEvent := func(events []protocol.Event, kind string) bool {
		return slices.ContainsFunc(events, func(ev protocol.Event) bool { return ev.Kind == kind })
	}

	if err := profile.Node.Write(ctx, func(db *sql.Conn) error {
		info := pluginTestInfo("oauth-events-fixture", 'd')
		extension := protocol.DefaultPluginExtension()
		extension.ApiVersion = "v1"
		decl := protocol.PluginConnectorDeclaration{
			ID: "account", Accounts: protocol.PluginConnectorAccountsSingle,
			Origins: []string{"https://example.test"},
			Auth:    []protocol.PluginConnectorAuth{{Kind: "mcp_oauth", Data: protocol.PluginConnectorAuthMcpOauthPayload{Server: "example"}}},
		}
		extension.Connectors = []protocol.PluginConnectorDeclaration{decl}
		info.Extension = &extension
		info, err := InstallPlugin(ctx, db, info, 0, true)
		if err != nil {
			return err
		}

		// 1. Secret connection emits connections_changed without credential_changed.
		gh := NativeGitHubConnectorReference()
		secretEntry := ConfigurationConnection{
			Method: protocol.PluginConnectorKindSecret, ID: protocol.NewRequestID(),
			Plugin: gh.Name, Digest: gh.Digest, Connector: "github", Enabled: true, Connected: true,
			Secrets: map[string]protocol.Secret{"token": protocol.NewSecret("secret-1")},
		}
		im1 := &configurationImporter{ctx: ctx, db: db, node: node}
		if err := importSyncConnections(im1, ConfigurationDocument{Connections: []ConfigurationConnection{secretEntry}}); err != nil {
			return err
		}
		if !hasEvent(im1.result.Events, "connections_changed") || hasEvent(im1.result.Events, "credential_changed") {
			return fmt.Errorf("secret connection events = %+v", im1.result.Events)
		}

		// 2. Unchanged re-import emits no events.
		imUnchanged := &configurationImporter{ctx: ctx, db: db, node: node}
		if err := importSyncConnections(imUnchanged, ConfigurationDocument{Connections: []ConfigurationConnection{secretEntry}}); err != nil {
			return err
		}
		if len(imUnchanged.result.Events) != 0 {
			return fmt.Errorf("unchanged sync emitted events: %+v", imUnchanged.result.Events)
		}

		// 3. OAuth connection upsert emits both connections_changed and credential_changed.
		token1 := protocol.NewSecret("oauth-access-1")
		oauthEntry := ConfigurationConnection{
			Method: protocol.PluginConnectorKindMcpOauth, ID: protocol.NewRequestID(),
			Plugin: info.Summary.Name, Digest: info.Summary.Digest, Connector: decl.ID,
			Enabled: true, Connected: true, Access: &token1, ExpiresAtMs: &future,
		}
		imOAuth := &configurationImporter{ctx: ctx, db: db, node: node}
		if err := importSyncConnections(imOAuth, ConfigurationDocument{Connections: []ConfigurationConnection{secretEntry, oauthEntry}}); err != nil {
			return err
		}
		if !hasEvent(imOAuth.result.Events, "connections_changed") || !hasEvent(imOAuth.result.Events, "credential_changed") {
			return fmt.Errorf("oauth upsert events = %+v", imOAuth.result.Events)
		}

		// 4. OAuth token renewal emits both connections_changed and credential_changed.
		token2 := protocol.NewSecret("oauth-access-2")
		oauthEntry.Access = &token2
		imRenew := &configurationImporter{ctx: ctx, db: db, node: node}
		if err := importSyncConnections(imRenew, ConfigurationDocument{Connections: []ConfigurationConnection{secretEntry, oauthEntry}}); err != nil {
			return err
		}
		if !hasEvent(imRenew.result.Events, "connections_changed") || !hasEvent(imRenew.result.Events, "credential_changed") {
			return fmt.Errorf("oauth renewal events = %+v", imRenew.result.Events)
		}

		// 5. Removing OAuth connection emits both connections_changed and credential_changed.
		imDelete := &configurationImporter{ctx: ctx, db: db, node: node}
		if err := importSyncConnections(imDelete, ConfigurationDocument{Connections: []ConfigurationConnection{secretEntry}}); err != nil {
			return err
		}
		if !hasEvent(imDelete.result.Events, "connections_changed") || !hasEvent(imDelete.result.Events, "credential_changed") {
			return fmt.Errorf("oauth deletion events = %+v", imDelete.result.Events)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
