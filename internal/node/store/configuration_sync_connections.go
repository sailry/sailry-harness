package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/authorization"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// ConfigurationReplica reports whether the acting user's configuration is supplied
// by a paired desktop. The local account of a dual-role desktop stays independent.
func ConfigurationReplica(ctx context.Context, db *sql.Conn) (bool, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil || user.Local {
		return false, err
	}
	var replica bool
	err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM configuration_sync_peers WHERE side='source' AND user=?)", user.ID.String()).Scan(&replica)
	return replica, err
}

// ConfigurationConnection carries a configured account and its explicitly
// provisioned fields. Only the execution access token crosses the pairing.
type ConfigurationConnection struct {
	Method      protocol.PluginConnectorKind            `json:"method"`
	Access      *protocol.Secret                        `json:"access,omitempty"`
	ExpiresAtMs *uint64                                 `json:"expires_at_ms,omitempty"`
	Targets     map[string]protocol.PluginMcpDefinition `json:"targets,omitempty"`
	ID          protocol.PluginConnectorID              `json:"id"`
	Plugin      string                                  `json:"plugin"`
	Digest      string                                  `json:"digest"`
	Connector   string                                  `json:"connector"`
	Enabled     bool                                    `json:"enabled"`
	Connected   bool                                    `json:"connected"`
	Fields      map[string]string                       `json:"fields,omitempty"`
	Secrets     map[string]protocol.Secret              `json:"secrets,omitempty"`
	Identity    *protocol.PluginConnectorIdentity       `json:"identity,omitempty"`
}

func ownerConnections(ctx context.Context, db *sql.Conn) ([]ConnectorRecord, error) {
	user, err := pluginUserID(ctx, db)
	if err != nil {
		return nil, err
	}
	records, err := readBodies[ConnectorRecord](ctx, db, "SELECT body FROM plugin_connections WHERE user=?1 ORDER BY id", user)
	if err != nil {
		return nil, err
	}
	for i := range records {
		if err := loadConnectorGrant(ctx, db, &records[i]); err != nil {
			return nil, err
		}
	}
	return records, nil
}

// SyncCLIAccounts returns the desktop user's bound CLI accounts. Their actual
// tokens are checked outside the read transaction on a peer's manifest request.
func SyncCLIAccounts(ctx context.Context, db *sql.Conn) ([]ConnectorRecord, error) {
	user, err := pluginUserID(ctx, db)
	if err != nil {
		return nil, err
	}
	return readBodies[ConnectorRecord](ctx, db, `SELECT c.body FROM plugin_connections c
		WHERE c.user=? AND json_extract(c.body,'$.method')='local_cli'
		AND json_extract(c.body,'$.enabled')=1 AND json_extract(c.body,'$.state')='connected'
		AND json_extract(c.body,'$.identity.id') IS NOT NULL AND json_extract(c.body,'$.login') IS NULL`, user)
}

func exportSyncConnections(ctx context.Context, db *sql.Conn, _ protocol.NodeID, doc *ConfigurationDocument) error {
	records, err := ownerConnections(ctx, db)
	if err != nil {
		return err
	}
	for _, record := range records {
		info, err := ReadConnectorPlugin(ctx, db, record.Plugin)
		if err != nil {
			return err
		}
		if info == nil {
			continue
		}
		state, err := ConnectionProjection(ctx, db, record)
		if err != nil {
			return err
		}
		entry := ConfigurationConnection{
			ID: record.ID, Plugin: record.Plugin, Digest: info.Summary.Digest, Connector: record.Connector, Method: record.Method,
			Enabled: record.Enabled, Connected: state.State == protocol.PluginConnectorStateConnected,
			Fields: record.Fields, Identity: record.Identity,
		}
		if record.Method == protocol.PluginConnectorKindSecret {
			entry.Secrets = record.Secrets
		} else if entry.Connected && syncConnectorAccessReady(record.Grant) {
			access := protocol.NewSecret(record.Grant.Access)
			entry.Access, entry.ExpiresAtMs = &access, record.Grant.ExpiresAtMs
			if record.Bound != nil {
				entry.Targets = record.Bound.Targets
			}
		} else {
			entry.Connected = false
		}
		doc.Connections = append(doc.Connections, entry)
	}
	return nil
}

func syncConnectorAccessReady(grant *authorization.Issued) bool {
	if grant == nil || grant.Access == "" || grant.Extra["renewal_rejected"] == "true" {
		return false
	}
	state := "ready"
	if grant.Extra["renewal_pending"] == "true" || grant.Extra["renewal_uncertain"] == "true" {
		state = "uncertain"
	}
	return runtimeCredentialReady(protocol.RuntimeCredential{State: state, ExpiresAtMs: grant.ExpiresAtMs}) == nil
}

func importSyncConnections(im *configurationImporter, doc ConfigurationDocument) error {
	user, err := CurrentUser(im.ctx, im.db)
	if err != nil {
		return err
	}
	owned, err := ownerConnections(im.ctx, im.db)
	if err != nil {
		return err
	}
	existing := make(map[protocol.PluginConnectorID]ConnectorRecord, len(owned))
	for _, old := range owned {
		existing[old.ID] = old
	}
	seen := make(map[protocol.PluginConnectorID]bool, len(doc.Connections))
	changed := false
	var credentialEvents []protocol.Event
	for _, entry := range doc.Connections {
		if entry.ID == (protocol.PluginConnectorID{}) {
			return invalid("invalid configuration sync connection identity")
		}
		id, err := mirrorID(im.ctx, im.db, user, "plugin_connections", entry.ID)
		if err != nil {
			return err
		}
		if seen[id] {
			return invalid("duplicate configuration sync connection")
		}
		seen[id] = true
		info, err := ReadConnectorPlugin(im.ctx, im.db, entry.Plugin)
		if err != nil {
			return err
		}
		if info == nil || info.Summary.Digest != entry.Digest {
			return fault(protocol.ErrorCodeNotConfigured, "connection package is unavailable")
		}
		decls := ConnectorDeclarations(*info)
		i := slices.IndexFunc(decls, func(v protocol.PluginConnectorDeclaration) bool { return v.ID == entry.Connector })
		if i < 0 || !slices.ContainsFunc(decls[i].Auth, func(v protocol.PluginConnectorAuth) bool { return v.Kind == string(entry.Method) }) {
			return invalid("connection does not declare its authentication method")
		}
		rec := ConnectorRecord{ID: id, Plugin: entry.Plugin, Connector: entry.Connector, Enabled: entry.Enabled,
			Method: entry.Method, Identity: entry.Identity, State: protocol.PluginConnectorStateNotConnected,
			Fields: map[string]string{}, Secrets: map[string]protocol.Secret{}}
		if err := connectorFields(plugins.PackageReference(*info), &rec, protocol.PluginConnectorInput{Fields: entry.Fields, Secrets: entry.Secrets}, decls[i]); err != nil {
			return err
		}
		if entry.Method != protocol.PluginConnectorKindSecret {
			if len(entry.Secrets) != 0 {
				return invalid("account synchronization cannot include login secrets")
			}
			rec.Bound = connectorBound(*info, decls[i], rec.Method)
			if rec.Bound != nil && len(entry.Targets) > 0 {
				rec.Bound.Targets = entry.Targets
			}
			if entry.Access != nil {
				access := entry.Access.Expose()
				if !entry.Connected || access == "" || len(access) > 1024*1024 || strings.ContainsAny(access, "\r\n\x00") {
					return invalid("invalid connector access token")
				}
				rec.Grant = &authorization.Issued{Access: access, ExpiresAtMs: entry.ExpiresAtMs}
			} else if entry.Connected {
				return invalid("connected account lacks an access token")
			}
		} else if entry.Access != nil {
			return invalid("secret connection cannot contain a login grant")
		}
		if entry.Connected && entry.Method == protocol.PluginConnectorKindSecret {
			for _, name := range connectorMethodSecrets(decls[i], rec.Method) {
				if rec.Secrets[name].Expose() == "" {
					return invalid("connected account lacks a declared secret")
				}
			}
		}
		if entry.Connected {
			rec.State = protocol.PluginConnectorStateConnected
		}
		old := existing[id]
		if old.Method == rec.Method && old.Plugin == rec.Plugin && old.Connector == rec.Connector &&
			old.State == rec.State && old.Enabled == rec.Enabled && maps.Equal(old.Fields, rec.Fields) &&
			maps.Equal(old.Secrets, rec.Secrets) && reflect.DeepEqual(old.Identity, rec.Identity) && reflect.DeepEqual(old.Grant, rec.Grant) && sameSyncConnectorBound(old.Bound, rec.Bound) {
			continue
		}
		rec.Revision, err = nextRevision(old.Revision)
		if err != nil {
			return err
		}
		rec.AuthRevision, rec.GrantRevision = rec.Revision, rec.Revision
		if err := saveConnectorRecord(im.ctx, im.db, rec); err != nil {
			return err
		}
		changed = true
		if !reflect.DeepEqual(old.Grant, rec.Grant) {
			credentialEvents = append(credentialEvents, protocol.Event{
				Kind: "credential_changed",
				Data: protocol.EventCredentialChangedPayload{
					Credential: protocol.CredentialRef{Node: im.node, ID: protocol.CredentialID(rec.ID)},
					Revision:   rec.GrantRevision,
				},
			})
		}
	}
	for _, old := range owned {
		if !seen[old.ID] {
			if _, err := im.db.ExecContext(im.ctx, "DELETE FROM plugin_connections WHERE id=?1 AND user=?2", old.ID.String(), user.ID.String()); err != nil {
				return err
			}
			changed = true
			if old.Grant != nil {
				rev, err := nextRevision(old.GrantRevision)
				if err != nil {
					return err
				}
				credentialEvents = append(credentialEvents, protocol.Event{
					Kind: "credential_changed",
					Data: protocol.EventCredentialChangedPayload{
						Credential: protocol.CredentialRef{Node: im.node, ID: protocol.CredentialID(old.ID)},
						Revision:   rev,
					},
				})
			}
		}
	}
	if changed {
		value := protocol.DefaultPluginConnectorChanges()
		value.Types, err = ConnectorTypes(im.ctx, im.db)
		if err == nil {
			value.Connections, err = Connections(im.ctx, im.db)
		}
		if err != nil {
			return err
		}
		im.result.Events = append(im.result.Events, credentialEvents...)
		im.result.Events = append(im.result.Events, protocol.Event{Kind: "connections_changed", Data: value})
	}
	return nil
}

// Connector declarations can use either decoded or typed union payloads.
// Their wire representation is the consent contract on both Nodes.
func sameSyncConnectorBound(a, b *ConnectorBound) bool {
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	return err == nil && bytes.Equal(left, right)
}
