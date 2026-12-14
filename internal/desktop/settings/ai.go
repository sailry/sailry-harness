package settings

import "github.com/sailry/sailry-harness/internal/protocol"

// AIEditor bridges the mounted page to the current user and Node. It never
// exposes provider credentials, headers or endpoints to a settings renderer.
type AIEditor struct {
	Saved     protocol.AISettings
	Providers []protocol.ConversationProvider
	Pending   bool
	Save      func(protocol.AISettings)
	// UseMedia clears an overriding AI assignment after the built-in
	// assignment has been confirmed by the same mounted page.
	UseMedia func(protocol.AICapability)
}

func (a *AIEditor) Update(saved protocol.AISettings, providers []protocol.ConversationProvider) {
	a.Saved = saved
	a.Providers = nil
	for _, p := range providers {
		if !p.Enabled {
			continue
		}
		ch := protocol.ConversationProvider{ID: p.ID, Name: p.Name, Revision: p.Revision, Api: p.Api}
		for _, m := range p.Models {
			if !m.Locked {
				ch.Models = append(ch.Models, m)
			}
		}
		a.Providers = append(a.Providers, ch)
	}
}
