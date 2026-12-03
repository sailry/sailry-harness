package store

import (
	"context"
	"database/sql"
	"slices"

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
	provider.Models = slices.Clone(captured.Models)
	channel := &protocol.ConversationCatalogChannel{Endpoint: provider.Endpoint, Authentication: provider.Authentication}
	for _, found := range catalog.Models {
		if index := slices.IndexFunc(provider.Models, func(model protocol.ConversationModel) bool { return model.ID == found.ID }); index >= 0 {
			provider.Models[index] = providers.RefreshDiscoveredCapabilities(provider, provider.Models[index], found.Capabilities)
			continue
		}
		model := protocol.DefaultConversationModel()
		model.ID, model.DisplayName, model.Capabilities = found.ID, found.DisplayName, found.Capabilities
		model.Context, model.Output = 128000, 16384
		model.Tools, model.Vision = true, true
		var reference *protocol.ConversationCatalogModel
		if page, err := readProviderCatalog(ctx, db, protocol.ConversationCatalogQuery{Channel: channel, IDs: []string{found.ID}, Limit: 1}); err == nil && len(page.Models) > 0 {
			ref := page.Models[0]
			reference = &ref
			if found.Context == nil && ref.Context != nil {
				model.Context = *ref.Context
			}
			if found.Output == nil && ref.Output != nil {
				model.Output = *ref.Output
			}
			if model.DisplayName == nil && ref.Name != "" {
				name := ref.Name
				model.DisplayName = &name
			}
		}
		if found.Context != nil {
			model.Context = *found.Context
		}
		if found.Output != nil {
			model.Output = *found.Output
		} else {
			model.Output = min(model.Output, model.Context)
		}
		model = providers.CompleteChannelModel(provider, model, reference)
		provider.Models = append(provider.Models, model)
	}
	if len(provider.Models) > 0 && !slices.ContainsFunc(provider.Models, func(model protocol.ConversationModel) bool { return model.ID == provider.DefaultModel }) {
		provider.DefaultModel = provider.Models[0].ID
	}
	_, events, err := ExecuteProviderCommand(ctx, db, node, protocol.Request{Command: protocol.Command{Kind: "save_provider", Data: protocol.CommandSaveProviderPayload{
		Provider: provider, ExpectedRevision: captured.Revision,
	}}}, nil)
	return events, err
}
