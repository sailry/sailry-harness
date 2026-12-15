package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// ProviderRevocation is only passed between the Node's store and HTTP client.
// Neither the desktop nor the plugin supplies the endpoint or sees the token.
type ProviderRevocation struct {
	Package            protocol.PluginReference
	Endpoint, ClientID string
	Token              protocol.Secret `json:"-"`
}

func providerForSignOut(ctx context.Context, db *sql.Conn, node protocol.NodeID, input protocol.CommandPutProviderPayload) (*providerConfiguration, error) {
	if err := checkProviderWrite(ctx, db, input.Provider.ID); err != nil {
		return nil, err
	}
	saved, err := currentProvider(ctx, db, input.Provider.ID, &input.ExpectedRevision)
	if err != nil {
		return nil, err
	}
	p := saved.Provider
	if input.DisconnectCredential == nil || input.Provider.Credential != nil || p.Source != nil || p.ManagedSource != "" || p.Authentication != protocol.AuthenticationPlugin ||
		p.Credential == nil || p.Credential.Node != node || p.Credential.ID != *input.DisconnectCredential {
		return nil, fault(protocol.ErrorCodeRevisionConflict, "provider account changed")
	}
	return saved, nil
}

// CaptureProviderRevocation reads the latest rotated grant under the Node's
// per-credential renewal lock. Only the original grant may set the destination.
func CaptureProviderRevocation(ctx context.Context, db *sql.Conn, node protocol.NodeID, input protocol.CommandPutProviderPayload) (*ProviderRevocation, error) {
	saved, err := providerForSignOut(ctx, db, node, input)
	if err != nil {
		return nil, err
	}
	entry := saved.Authorizations[*input.DisconnectCredential]
	if entry.Key == nil {
		return nil, nil
	}
	var grant providers.AccountGrant
	if json.Unmarshal([]byte(entry.Key.Expose()), &grant) != nil || grant.Kind != protocol.AuthenticationPlugin || grant.Record == nil {
		return nil, invalid("provider authorization is invalid")
	}
	target := grant.Record.Target
	if target.Declaration.RevocationEndpoint == nil {
		return nil, nil
	}
	current, err := captureProviderLogin(ctx, db, *saved.Provider, protocol.NewRequestID())
	if err != nil {
		return nil, err
	}
	if !target.Matches(current.Target) || !plugins.ValidProviderRevocation(target.Declaration) || target.Fields["client_id"] == "" || grant.Runtime != nil {
		return nil, fault(protocol.ErrorCodePermissionDenied, "provider authorization target changed")
	}
	token := grant.Record.Issued.Refresh
	if token == nil || *token == "" {
		return nil, nil
	}
	return &ProviderRevocation{Package: current.Target.Package, Endpoint: *target.Declaration.RevocationEndpoint, ClientID: target.Fields["client_id"], Token: protocol.NewSecret(*token)}, nil
}

func disconnectProvider(ctx context.Context, db *sql.Conn, node protocol.NodeID, input protocol.CommandPutProviderPayload) (protocol.Output, []protocol.Event, error) {
	saved, err := providerForSignOut(ctx, db, node, input)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	changes, err := clearProviderAccount(ctx, db, node, saved, *input.DisconnectCredential)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	return protocol.Output{Kind: "provider", Data: *saved.Provider}, changes, nil
}

// Clear only this credential. A login that won a race against a rejected
// renewal may have replaced the active account on the same channel.
func clearProviderAccount(ctx context.Context, db *sql.Conn, node protocol.NodeID, saved *providerConfiguration, id protocol.CredentialID) ([]protocol.Event, error) {
	value := saved.Authorizations[id]
	revision, err := nextRevision(value.Revision)
	if err != nil {
		return nil, err
	}
	value.Key, value.Revision = nil, revision
	saved.Authorizations[id] = value
	changes := []protocol.Event{{Kind: "credential_changed", Data: protocol.EventCredentialChangedPayload{Credential: protocol.CredentialRef{Node: node, ID: id}, Revision: revision}}}
	if p := saved.Provider; p.Credential != nil && p.Credential.ID == id {
		p.Revision, err = nextRevision(p.Revision)
		if err != nil {
			return nil, err
		}
		p.Credential = nil
		if saved.Listed {
			changes = append(changes, protocol.Event{Kind: "provider_changed", Data: *p})
		}
	}
	if err = saveProviderConfiguration(ctx, db, *saved); err != nil {
		return nil, err
	}
	return changes, nil
}
