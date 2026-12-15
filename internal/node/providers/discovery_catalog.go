package providers

import (
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// MaxAutomaticContext limits the default working window, not the advertised
// capacity or an explicit user setting. Compaction still reserves output space.
const MaxAutomaticContext uint32 = 400_000

// A malformed optional label must not prevent discovery of the model.
func applyModelBadge(m *protocol.ConversationModel, found protocol.ConversationDiscoveryModel) {
	if !identifier(found.Badge, 48) {
		return
	}
	m.Badge = strings.TrimSpace(found.Badge)
	if identifier(found.BadgeTooltip, 192) {
		m.BadgeTooltip = strings.TrimSpace(found.BadgeTooltip)
	}
	if len(found.BadgeTooltipLocales) > 0 && len(found.BadgeTooltipLocales) <= 16 {
		for locale, text := range found.BadgeTooltipLocales {
			if identifier(locale, 32) && identifier(text, 192) {
				if m.BadgeTooltipLocales == nil {
					m.BadgeTooltipLocales = make(map[string]string)
				}
				m.BadgeTooltipLocales[locale] = strings.TrimSpace(text)
			}
		}
	}
}

// DiscoveredModel resolves a new model identically for account login and the desktop editor.
func DiscoveredModel(provider protocol.ConversationProvider, found protocol.ConversationDiscoveryModel, reference *protocol.ConversationCatalogModel) protocol.ConversationModel {
	m := protocol.DefaultConversationModel()
	m.ID, m.DisplayName, m.Capabilities = found.ID, found.DisplayName, found.Capabilities
	applyModelBadge(&m, found)
	m.Context, m.Output = 128000, 16384
	if reference != nil && reference.ID == found.ID {
		if reference.Context != nil {
			m.Context = *reference.Context
		}
		if reference.Output != nil {
			m.Output = *reference.Output
		}
		if m.DisplayName == nil && reference.Name != "" {
			m.DisplayName = new(reference.Name)
		}
	}
	if found.Context != nil {
		m.Context = *found.Context
	}
	if found.Output != nil {
		m.Output = *found.Output
		if found.Context == nil {
			m.Context = max(m.Context, m.Output)
		}
	}
	m.Context = min(m.Context, MaxAutomaticContext)
	m.Output = min(m.Output, m.Context)
	m.AutoContext, m.AutoOutput = m.Context, m.Output
	return CompleteChannelModel(provider, m, reference)
}

// MergeDiscoveredModel keeps local configuration while replacing automatic
// metadata. An absent capability on refresh must not retain an old assertion.
func MergeDiscoveredModel(provider protocol.ConversationProvider, previous, fresh protocol.ConversationModel) protocol.ConversationModel {
	model := fresh
	model.CompactionTokens = previous.CompactionTokens
	// Discovered labels expire with their catalog entry, even for custom tags.
	model.Locked, model.Priority = previous.Locked, previous.Priority
	if provider.ManagedSource != "" {
		model.Badge, model.BadgeTooltip, model.BadgeTooltipLocales = previous.Badge, previous.BadgeTooltip, previous.BadgeTooltipLocales
	}
	if previous.DisplayName != nil {
		model.DisplayName = previous.DisplayName
	}
	authoritative := provider.Api == protocol.ConversationModelApiPlugin && provider.Authentication == protocol.AuthenticationPlugin
	if previous.Context != previous.AutoContext && (previous.AutoContext != 0 || !authoritative) {
		model.Context, model.AutoContext = previous.Context, previous.AutoContext
	}
	if previous.Output != previous.AutoOutput && (previous.AutoOutput != 0 || !authoritative) {
		model.Output, model.AutoOutput = previous.Output, previous.AutoOutput
	}
	if model.Output > model.Context {
		if model.Output == model.AutoOutput {
			model.Output, model.AutoOutput = model.Context, model.Context
		} else {
			model.Context, model.AutoContext = previous.Context, previous.AutoContext
		}
	}
	if !authoritative {
		model.Capabilities = RefreshDiscoveredCapabilities(provider, previous, fresh.Capabilities).Capabilities
	}
	if previous.CustomCapabilities {
		model.CustomCapabilities = true
		model.Tools, model.Vision, model.Reasoning = previous.Tools, previous.Vision, previous.Reasoning
		model.Inputs, model.Generates = previous.Inputs, previous.Generates
	}
	if previous.CustomEfforts {
		model.CustomEfforts, model.Efforts, model.DefaultEffort = true, previous.Efforts, previous.DefaultEffort
	}
	return model
}

// ApplyDiscovery shares the login and manual refresh rules. Only a plugin
// account that explicitly returns its complete inventory can withdraw models.
func ApplyDiscovery(p *protocol.ConversationProvider, catalog protocol.ConversationDiscoveryCatalog, complete func(protocol.ConversationDiscoveryModel) protocol.ConversationModel) {
	replace := catalog.Authoritative && p.Api == protocol.ConversationModelApiPlugin && p.Authentication == protocol.AuthenticationPlugin
	positions := make(map[string]int, len(p.Models))
	for i, model := range p.Models {
		positions[model.ID] = i
	}
	models := slices.Clone(p.Models)
	if replace {
		models = make([]protocol.ConversationModel, 0, len(catalog.Models))
	}
	seen := make(map[string]bool, len(catalog.Models))
	for _, found := range catalog.Models {
		if seen[found.ID] {
			continue
		}
		seen[found.ID] = true
		i, exists := positions[found.ID]
		model := complete(found)
		if exists {
			model = MergeDiscoveredModel(*p, p.Models[i], model)
			if !replace {
				models[i] = model
				continue
			}
		}
		models = append(models, model)
	}
	p.Models = models
	if len(models) == 0 && replace {
		p.DefaultModel = ""
	} else if len(models) > 0 && !slices.ContainsFunc(models, func(m protocol.ConversationModel) bool { return m.ID == p.DefaultModel }) {
		p.DefaultModel = models[0].ID
	}
}
