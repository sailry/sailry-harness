package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/authorization"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Each grant set belongs to exactly one provider or connector. Its foreign
// key inherits the owner's user, including a user merge, and cascades on
// removal. Callers resolve the parent through the same user or captured-work
// check as its metadata before using this private store.
type oauthGrantOwner string

const (
	providerGrants  oauthGrantOwner = "provider"
	connectorGrants oauthGrantOwner = "connection"
)

func (owner oauthGrantOwner) read(ctx context.Context, db *sql.Conn, id string) (map[string]protocol.Secret, error) {
	var body []byte
	err := db.QueryRowContext(ctx, "SELECT body FROM local_oauth_grants WHERE "+string(owner)+"=?", id).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var grants map[string]protocol.Secret
	err = json.Unmarshal(body, &grants)
	return grants, err
}

func (owner oauthGrantOwner) replace(ctx context.Context, db *sql.Conn, id string, grants map[string]protocol.Secret) error {
	column := string(owner)
	if len(grants) == 0 {
		_, err := db.ExecContext(ctx, "DELETE FROM local_oauth_grants WHERE "+column+"=?", id)
		return err
	}
	body, err := json.Marshal(grants)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "INSERT INTO local_oauth_grants("+column+",body) VALUES(?,?) ON CONFLICT("+column+") DO UPDATE SET body=excluded.body WHERE body!=excluded.body", id, body)
	return err
}

func splitProviderGrants(ctx context.Context, db *sql.Conn, saved *providerConfiguration) (map[string]protocol.Secret, error) {
	grants := map[string]protocol.Secret{}
	saved.Authorizations = maps.Clone(saved.Authorizations)
	for id, auth := range saved.Authorizations {
		if auth.Key != nil && auth.Authentication != "" && auth.Authentication != protocol.AuthenticationApiKey {
			value := *auth.Key
			if usesPKCE(auth) {
				sealed, err := sealProviderGrant(ctx, db, saved.ID, id, auth.Revision, value)
				if err != nil {
					return nil, err
				}
				value = sealed
			}
			grants[id.String()] = value
			auth.Key = nil
			saved.Authorizations[id] = auth
		} else if auth.locked != nil && auth.Revision == auth.locked.revision {
			// An unavailable key must not erase a held grant on an unrelated save.
			// Explicit revocation advances the credential revision.
			grants[id.String()] = auth.locked.sealed
		}
	}
	return grants, nil
}

func loadProviderGrants(ctx context.Context, db *sql.Conn, saved *providerConfiguration) error {
	if saved == nil {
		return nil
	}
	for _, auth := range saved.Authorizations {
		if auth.Authentication == "" || auth.Authentication == protocol.AuthenticationApiKey || auth.Key != nil {
			continue
		}
		grants, err := providerGrants.read(ctx, db, saved.ID.String())
		if err != nil {
			return err
		}
		for slot, value := range grants {
			credential, err := protocol.ParseCredentialID(slot)
			if err != nil {
				return err
			}
			entry, ok := saved.Authorizations[credential]
			if !ok || entry.Authentication == protocol.AuthenticationApiKey {
				return invalid("provider grant has no matching authorization")
			}
			if strings.HasPrefix(value.Expose(), sealedGrantPrefix) {
				opened, err := openProviderGrant(ctx, db, saved.ID, credential, entry.Revision, value)
				if err != nil {
					// A profile restored on a different machine may lack its key.
					// Quarantine only this slot, keeping other providers usable.
					entry.locked = &lockedGrant{entry.Revision, value}
					saved.Authorizations[credential] = entry
					continue
				}
				value = opened
			}
			entry.Key = &value
			saved.Authorizations[credential] = entry
		}
		break
	}
	return nil
}

func loadConnectorGrant(ctx context.Context, db *sql.Conn, record *ConnectorRecord) error {
	if record == nil || record.Grant != nil || record.Method == protocol.PluginConnectorKindSecret {
		return nil
	}
	grants, err := connectorGrants.read(ctx, db, record.ID.String())
	if err != nil {
		return err
	}
	if secret, ok := grants["grant"]; ok {
		var issued authorization.Issued
		if err = json.Unmarshal([]byte(secret.Expose()), &issued); err != nil {
			return err
		}
		record.Grant = &issued
	}
	return nil
}

// The upgrade runs inside the schema transaction. Published row identifiers,
// captured references and renewal revisions do not change.
func moveLocalOAuthGrants(ctx context.Context, db *sql.Conn) error {
	for _, statement := range []string{
		`INSERT INTO local_oauth_grants(provider,body)
		SELECT p.id,json_group_object(a.key,json_extract(a.value,'$.key'))
		FROM providers p JOIN json_each(p.body,'$.authorizations') a
		WHERE coalesce(json_extract(a.value,'$.authentication'),'') NOT IN ('','api_key') AND json_type(a.value,'$.key')='text'
		GROUP BY p.id`,
		`UPDATE providers AS p SET body=json_set(body,'$.authorizations',json((
		SELECT json_group_object(a.key,json(CASE WHEN coalesce(json_extract(a.value,'$.authentication'),'') NOT IN ('','api_key')
		THEN json_set(a.value,'$.key',NULL) ELSE a.value END)) FROM json_each(p.body,'$.authorizations') a
		))) WHERE EXISTS(SELECT 1 FROM local_oauth_grants g WHERE g.provider=p.id)`,
		`INSERT INTO local_oauth_grants(connection,body) SELECT id,json_object('grant',CAST(json_extract(body,'$.grant') AS TEXT)||'')
		FROM plugin_connections WHERE json_type(body,'$.grant')='object' AND json_extract(body,'$.method') NOT IN ('secret','local_cli')`,
		`UPDATE plugin_connections SET body=json_set(body,'$.grant',NULL)
		WHERE EXISTS(SELECT 1 FROM local_oauth_grants g WHERE g.connection=plugin_connections.id)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}
