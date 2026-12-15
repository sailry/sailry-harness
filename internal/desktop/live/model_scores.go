package live

import (
	"reflect"
	"slices"

	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	nodeproviders "github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type modelSource struct {
	providers, catalog uint64
}

type modelProjection struct {
	source    modelSource
	ready     bool
	private   []protocol.ConversationProvider
	providers []viewmodel.Provider
}

func (r *Runtime) modelInputs() (protocol.Snapshot, modelSource) {
	// Read the provider revision before the snapshot so a concurrent change
	// cannot mark an older snapshot with a newer revision.
	providers := r.controller.ProviderRevision()
	snapshot := r.snapshot()
	return snapshot, modelSource{providers, snapshot.ModelCatalog.Revision}
}

func (r *Runtime) projectModels() {
	snapshot, source := r.modelInputs()
	private := r.privateComposerProviders(snapshot)
	projected := &r.modelProjection
	if !projected.ready || projected.source != source || !reflect.DeepEqual(projected.private, private) {
		var models []composer.Model
		var providers []viewmodel.Provider
		for i, p := range slices.Concat(snapshot.Providers, private) {
			if i < len(snapshot.Providers) {
				providers = append(providers, viewmodel.Provider{ID: p.ID.String(), Name: p.Name})
			}
			if !p.Enabled || !r.hasLocalProviderCredential(p) {
				continue
			}
			for _, m := range p.Models {
				if nodeproviders.ClassifyModelKind(m.ID, m.Outputs) != "chat" {
					continue
				}
				models = append(models, r.projectModel(p, m))
			}
		}
		r.nodeModels = models
		*projected = modelProjection{source: source, ready: true, private: private, providers: providers}
	}
	if r.parent == nil {
		// Shell data can be rebuilt even when the model catalog is unchanged.
		r.App.Data.Models = r.nodeModels
		r.App.Data.Providers = projected.providers
	}
}

func (r *Runtime) projectModel(p protocol.ConversationProvider, m protocol.ConversationModel) composer.Model {
	canon := nodeproviders.LookupCanonicalModel(m.ID)
	name := canon.Name
	// Account catalogs can give a known model a product-specific name.
	if p.ManagedSource != "" || name == "" || name == canon.ID {
		if m.DisplayName != nil && *m.DisplayName != "" {
			name = *m.DisplayName
		} else if name == "" {
			name = m.ID
		}
	}
	family := canon.Family
	if family == "" {
		family = modelFamily(p.Api)
	}
	providerTag := string(p.Api)
	if isOAuthAuth(p.Authentication) {
		providerTag = "OAuth"
	}
	id := modelKey(p.ID, m.ID)
	priority := m.Priority
	if p.Priority > priority {
		priority = p.Priority
	}
	v := composer.Model{
		NoTools:       !m.Tools,
		ID:            id,
		Name:          name,
		CanonicalID:   canon.ID,
		Provider:      p.Name,
		ProviderTag:   providerTag,
		ReleaseDate:   canon.ReleaseDate,
		Reasoning:     m.Reasoning,
		Family:        family,
		DefaultEffort: effortName(m.DefaultEffort),
		Badge:         m.Badge,
		BadgeTooltip:  m.BadgeTooltip, BadgeTooltipLocales: m.BadgeTooltipLocales,
		Locked:        m.Locked,
		Priority:      priority,
		ManagedSource: p.ManagedSource,
	}
	switch nodeproviders.PersistentModeFor(p, &m) {
	case nodeproviders.PersistentCodex:
		v.LongTaskDriver = "Codex"
	case nodeproviders.PersistentResponses:
		v.LongTaskDriver = "OpenAI Responses"
	}
	for _, e := range m.Efforts {
		v.Efforts = append(v.Efforts, effortName(e))
	}
	if m.Reasoning && !slices.Contains(v.Efforts, v.DefaultEffort) {
		v.Efforts = append(v.Efforts, v.DefaultEffort)
	}
	if m.Capabilities != nil {
		for _, feature := range m.Capabilities.Features {
			f := composer.Feature{ID: feature.ID, Name: feature.ID}
			if feature.Name != nil {
				f.Name = *feature.Name
			}
			for _, option := range feature.Options {
				o := composer.FeatureOption{ID: option.ID, Name: option.ID}
				if option.Name != nil {
					o.Name = *option.Name
				}
				f.Options = append(f.Options, o)
			}
			v.Features = append(v.Features, f)
		}
	}
	return v
}

func isOAuthAuth(auth protocol.Authentication) bool {
	return auth != "" && auth != protocol.AuthenticationApiKey
}

func modelFamily(api protocol.ConversationModelApi) string {
	switch api.Family() {
	case "anthropic":
		return "anthropic"
	case "responses", "chat_completions", "azure_open_ai":
		return "openai"
	case "gemini":
		return "gemini"
	default:
		return "other"
	}
}
