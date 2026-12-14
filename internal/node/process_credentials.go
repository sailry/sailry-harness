//go:build !sailry_no_connectors

package node

import (
	"context"
	"database/sql"
	"net/url"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (node *Node) processCredential(ctx context.Context, destination string, kinds []protocol.ConnectorKind) (*moduleapi.ProcessCredential, error) {
	if _, ok := store.UserFromContext(ctx); !ok {
		return nil, nil
	}
	address, err := url.Parse(destination)
	if err != nil || address.Scheme != "https" || address.Host == "" || address.Path == "" || address.User != nil || address.RawQuery != "" || address.Fragment != "" {
		return nil, nil
	}
	origin, err := store.CanonicalHTTPSOrigin(address)
	if err != nil {
		return nil, nil
	}
	var result *moduleapi.ProcessCredential
	var selected *store.ConnectorRecord
	var selectedDeclaration protocol.PluginConnectorDeclaration
	err = node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		accounts, err := store.ListConnectorAccounts(ctx, db)
		if err != nil {
			return err
		}
		for _, account := range accounts {
			canRenew := account.State == protocol.PluginConnectorStateExpired && account.Method != protocol.PluginConnectorKindSecret
			if !slices.Contains(kinds, account.Kind) || !account.Enabled || (account.State != protocol.PluginConnectorStateConnected && !canRenew) {
				continue
			}
			record, declaration, projection, err := store.ResolveConnectorAccount(ctx, db, account.ID)
			if err != nil {
				return err
			}
			origins, err := store.ConnectorAllowedOrigins(projection.Package, record, declaration)
			if err != nil {
				return err
			}
			if !slices.Contains(origins, origin) {
				continue
			}
			var secret protocol.Secret
			for _, auth := range declaration.Auth {
				if auth.Kind != string(protocol.PluginConnectorKindSecret) {
					continue
				}
				spec, ok := dispatchPayload[protocol.PluginConnectorAuthSecretPayload](auth.Data)
				if ok && len(spec.Fields) == 1 {
					secret = record.Secrets[spec.Fields[0]]
				}
			}
			if record.Method == protocol.PluginConnectorKindSecret && (secret.Expose() == "" || strings.ContainsAny(secret.Expose(), "\r\n\x00")) {
				continue
			}
			if result != nil {
				return &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "multiple provisioned accounts match this process destination"}
			}
			user := record.Fields["username"]
			if user == "" && record.Identity != nil {
				user = record.Identity.ID
			}
			if user == "" {
				user = "oauth2"
			}
			if strings.ContainsAny(user, "\r\n\x00") {
				continue
			}
			selected, selectedDeclaration = &record, declaration
			result = &moduleapi.ProcessCredential{Username: user, Password: secret}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if selected != nil && selected.Method != protocol.PluginConnectorKindSecret {
		token, err := node.connectorAccess(ctx, *selected, selectedDeclaration)
		if err != nil {
			return nil, err
		}
		if token == nil || token.Expose() == "" || strings.ContainsAny(token.Expose(), "\r\n\x00") {
			return nil, connectorUnavailable()
		}
		result.Password = *token
	}
	return result, nil
}
