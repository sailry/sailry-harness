package providers

import (
	"slices"

	"github.com/sailry/sailry-harness/internal/protocol"
)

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
	for _, found := range catalog.Models {
		i, exists := positions[found.ID]
		if exists && !replace {
			models[i] = RefreshDiscoveredCapabilities(*p, models[i], found.Capabilities)
			continue
		}
		model := complete(found)
		if exists {
			previous := p.Models[i]
			model.CompactionTokens = previous.CompactionTokens
			if previous.CustomCapabilities {
				model.CustomCapabilities = true
				model.Tools, model.Vision, model.Reasoning = previous.Tools, previous.Vision, previous.Reasoning
				model.Inputs, model.Generates = previous.Inputs, previous.Generates
			}
			if previous.CustomEfforts {
				model.CustomEfforts, model.Efforts, model.DefaultEffort = true, previous.Efforts, previous.DefaultEffort
			}
		}
		if !replace {
			positions[found.ID] = len(models)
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
