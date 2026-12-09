package store

import (
	"context"
	"database/sql"
	"maps"
	"strings"

	"github.com/google/uuid"
	"github.com/sailry/sailry-harness/internal/protocol"
)

var managedProviderNamespace = uuid.MustParse("6f2f41b6-9a3e-4d5e-90f4-21f4c7d6c811")

// ManagedProviderID returns a deterministic ProviderID for a managed source.
func ManagedProviderID(sourceID string) protocol.ProviderID {
	id := uuid.NewSHA1(managedProviderNamespace, []byte("sailry:managed-provider:"+strings.TrimSpace(sourceID)))
	return protocol.ProviderID(id)
}

// SyncManagedProvider upserts a product-managed provider record into the
// providers table (with no persisted secret) and returns the updated provider
// and broadcast events.
func SyncManagedProvider(ctx context.Context, db *sql.Conn, provider protocol.ConversationProvider) (protocol.ConversationProvider, []protocol.Event, error) {
	sourceID := strings.TrimSpace(provider.ManagedSource)
	if sourceID == "" {
		return protocol.ConversationProvider{}, nil, invalid("managed provider source_id is required")
	}
	owner, err := CurrentUser(ctx, db)
	if err != nil {
		return protocol.ConversationProvider{}, nil, err
	}
	provider.ID = ManagedProviderID(sourceID)
	provider.Owner = &owner.ID
	provider.ManagedSource = sourceID
	provider.Enabled = true
	if provider.Authentication == "" {
		provider.Authentication = protocol.AuthenticationApiKey
	}
	if provider.Headers != nil {
		provider.Headers = maps.Clone(provider.Headers)
	}
	existing, err := readProviderConfiguration(ctx, db, provider.ID)
	if err != nil {
		return protocol.ConversationProvider{}, nil, err
	}
	if existing != nil && existing.Provider != nil {
		provider.Revision, err = nextRevision(existing.Provider.Revision)
		if err != nil {
			return protocol.ConversationProvider{}, nil, err
		}
	} else {
		provider.Revision = 1
	}
	saved := providerConfiguration{
		ID:             provider.ID,
		Provider:       &provider,
		Listed:         true,
		Authorizations: map[protocol.CredentialID]providerAuthorization{},
	}
	body, err := encode(saved)
	if err != nil {
		return protocol.ConversationProvider{}, nil, err
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO providers(id,user,shared,body) VALUES(?1,?2,0,?3) ON CONFLICT(id) DO UPDATE SET user=excluded.user,shared=excluded.shared,body=excluded.body",
		provider.ID.String(), owner.ID.String(), body); err != nil {
		return protocol.ConversationProvider{}, nil, err
	}
	return provider, []protocol.Event{{Kind: "provider_changed", Data: provider}}, nil
}

// RemoveManagedProvider deletes a product-managed provider record by sourceID
// (for example on user logout) and emits provider_removed when present.
func RemoveManagedProvider(ctx context.Context, db *sql.Conn, sourceID string) ([]protocol.Event, error) {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" {
		return nil, invalid("managed provider source_id is required")
	}
	id := ManagedProviderID(sourceID)
	res, err := db.ExecContext(ctx, "DELETE FROM providers WHERE id=?1", id.String())
	if err != nil {
		return nil, err
	}
	if affected, _ := res.RowsAffected(); affected > 0 {
		return []protocol.Event{{Kind: "provider_removed", Data: protocol.EventProviderRemovedPayload{ID: id}}}, nil
	}
	return nil, nil
}
