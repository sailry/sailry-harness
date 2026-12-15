package store

import (
	"context"
	"database/sql"

	"github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// CompleteProviderModelDiscovery adds an account's discovered models after sign-in.
// The captured revision keeps a late result from replacing edits or a new login.
// Existing models keep their configuration and adopt current native capabilities.
func CompleteProviderModelDiscovery(ctx context.Context, db *sql.Conn, node protocol.NodeID, captured protocol.ConversationProvider, catalog protocol.ConversationDiscoveryCatalog) ([]protocol.Event, error) {
	provider := captured
	// Strip ephemeral captured bindings (attached by PrepareProviderCommand /
	// CaptureProvider for builtin presets) before saving configuration; only
	// partner and package presets persist Binding.
	if provider.Preset == nil || (provider.Preset.Source.Kind != "partner" && provider.Preset.Source.Kind != "package") {
		provider.Binding = nil
	}
	channel := &protocol.ConversationCatalogChannel{Endpoint: provider.Endpoint, Authentication: provider.Authentication}
	providers.ApplyDiscovery(&provider, catalog, func(found protocol.ConversationDiscoveryModel) protocol.ConversationModel {
		var reference *protocol.ConversationCatalogModel
		if page, err := readProviderCatalog(ctx, db, protocol.ConversationCatalogQuery{Channel: channel, IDs: []string{found.ID}, Limit: 1}); err == nil && len(page.Models) > 0 {
			reference = &page.Models[0]
		}
		return providers.DiscoveredModel(provider, found, reference)
	})
	_, events, err := ExecuteProviderCommand(ctx, db, node, protocol.Request{Command: protocol.Command{Kind: "save_provider", Data: protocol.CommandSaveProviderPayload{
		Provider: provider, ExpectedRevision: captured.Revision,
	}}}, nil)
	return events, err
}
