package live

import (
	"errors"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	nodeproviders "github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *Runtime) readProviderKey(id string, done func(string)) {
	p, ok := r.provider(id)
	if !ok {
		done("")
		return
	}
	r.execute(protocol.Command{Kind: "read_provider_key", Data: protocol.CommandReadProviderKeyPayload{Provider: p.ID, ExpectedRevision: p.Revision}}, func(c *ui.Context, out protocol.Output, err error) {
		if err != nil {
			r.reportKeys(c, err, "provider_key_failed", "provider_revision_changed", "provider_key_failed")
			return
		}
		if key, ok := detail[*protocol.Secret](out.Data); ok {
			value := ""
			if key != nil {
				value = key.Expose()
			}
			done(value)
		}
	})
}

func (r *Runtime) readProviderKeyForSave(p protocol.ConversationProvider, done func(string, bool)) {
	if p.Credential == nil {
		done("", true)
		return
	}
	r.execute(protocol.Command{Kind: "read_provider_key", Data: protocol.CommandReadProviderKeyPayload{Provider: p.ID, ExpectedRevision: p.Revision}}, func(c *ui.Context, out protocol.Output, err error) {
		key, valid := detail[*protocol.Secret](out.Data)
		if err == nil && !valid {
			err = errors.New("invalid provider key response")
		}
		if err != nil {
			r.reportKeys(c, err, "provider_key_failed", "provider_revision_changed", "provider_save_unknown")
			done("", false)
			return
		}
		if key == nil {
			done("", true)
			return
		}
		done(key.Expose(), true)
	})
}

func (r *Runtime) refreshProviderSnapshot() {
	r.async(func() {
		err := r.controller.RefreshProviders(r.ctx)
		r.enqueue(func(c *ui.Context) {
			r.projectProviderDirectory(c, err)
		})
	})
}

func (r *Runtime) projectProviderDirectory(c *ui.Context, err error) {
	if err != nil {
		r.reportKeys(c, err, "provider_catalog_read_failed", "provider_catalog_read_failed", "provider_catalog_read_failed")
		return
	}
	r.projectModels()
	r.publishProviderSettings()
}

func (r *Runtime) discoverModels(editor *Runtime, d settings.ProviderDraft, done func([]viewmodel.ChannelModel)) {
	draft := editor.providerDraft(d)
	source := protocol.ConversationDiscoverySource{Kind: "draft", Data: protocol.ConversationDiscoveryDraft{Provider: draft.ID, Api: draft.Api, Endpoint: draft.Endpoint, Preset: draft.Preset, Headers: draft.Headers, Credential: draft.Credential}}
	if draft.Authentication != protocol.AuthenticationApiKey && d.ExpectedRevision != 0 {
		source = protocol.ConversationDiscoverySource{Kind: "saved", Data: protocol.ConversationDiscoverySourceSavedPayload{Provider: draft.ID, ExpectedRevision: d.ExpectedRevision, Oauth: draft.Oauth}}
	}
	if d.Key != "" && source.Kind == "draft" {
		value := source.Data.(protocol.ConversationDiscoveryDraft)
		s := protocol.NewSecret(d.Key)
		value.Secret = &s
		source.Data = value
	}
	r.execute(protocol.Command{Kind: "discover_models", Data: source}, func(c *ui.Context, out protocol.Output, err error) {
		if err != nil {
			r.reportKeys(c, err, "provider_query_failed", "provider_revision_changed", "provider_query_failed")
			done(nil)
			return
		}
		if result, ok := detail[protocol.ConversationDiscoveryCatalog](out.Data); ok {
			known := map[string]protocol.ConversationModel{}
			for _, m := range result.Models {
				model := protocol.DefaultConversationModel()
				model.ID = m.ID
				model.DisplayName = m.DisplayName
				model.Context = 128000
				model.Output = 16384
				model.Tools = true
				model.Vision = true
				model.Capabilities = m.Capabilities
				if m.Context != nil {
					model.Context = *m.Context
				}
				if m.Output != nil {
					model.Output = *m.Output
				}
				known[model.ID] = model
			}
			r.finishDiscovery(draft, d.EditorGeneration, result.Models, known, editor.providerModels, done)
			return
		}
		done(nil)
	})
}

// syncProviderModels runs saved-provider model discovery in place and merges
// newly discovered models directly back onto the provider so users can retry
// or refresh a channel in one click from the channel list.
func (r *Runtime) syncProviderModels(id string) {
	p, ok := r.provider(id)
	if !ok {
		return
	}
	if r.authorizations != nil && r.authorizations.modelDiscovering[id] {
		return
	}
	source := protocol.ConversationDiscoverySource{
		Kind: "saved",
		Data: protocol.ConversationDiscoverySourceSavedPayload{
			Provider:         p.ID,
			ExpectedRevision: p.Revision,
		},
	}
	started := false
	discoverReq := r.executeObserved("sync-models/"+id, protocol.Command{Kind: "discover_models", Data: source}, func(protocol.RequestID) {
		started = true
		r.setProviderModelDiscovery(id, true, "")
	}, func(c *ui.Context, out protocol.Output, err error) {
		if err != nil {
			reason := strings.TrimSpace(err.Error())
			var f *protocol.Fault
			if errors.As(err, &f) && f != nil && strings.TrimSpace(f.Message) != "" {
				reason = strings.TrimSpace(f.Message)
			}
			r.setProviderModelDiscovery(id, false, reason)
			r.reportKeys(c, err, "provider_query_failed", "provider_revision_changed", "provider_query_failed")
			return
		}
		result, ok := detail[protocol.ConversationDiscoveryCatalog](out.Data)
		if !ok {
			r.setProviderModelDiscovery(id, false, "")
			return
		}
		latest, exists := r.provider(id)
		if !exists {
			r.setProviderModelDiscovery(id, false, "")
			return
		}
		known := map[string]protocol.ConversationModel{}
		for _, m := range result.Models {
			model := protocol.DefaultConversationModel()
			model.ID = m.ID
			model.DisplayName = m.DisplayName
			model.Context = 128000
			model.Output = 16384
			model.Tools = true
			model.Vision = true
			model.Capabilities = m.Capabilities
			if m.Context != nil {
				model.Context = *m.Context
			}
			if m.Output != nil {
				model.Output = *m.Output
			}
			known[model.ID] = model
		}
		draftModels := map[string]providerDiscovery{}
		r.finishDiscovery(latest, 1, result.Models, known, draftModels, func(models []viewmodel.ChannelModel) {
			if models == nil {
				r.setProviderModelDiscovery(id, false, "")
				return
			}
			current, ok := r.provider(id)
			if !ok {
				r.setProviderModelDiscovery(id, false, "")
				return
			}
			updated := current
			if updated.Preset == nil || (updated.Preset.Source.Kind != "partner" && updated.Preset.Source.Kind != "package") {
				updated.Binding = nil
			}
			updated.Models = slices.Clone(current.Models)
			enriched := draftModels[current.ID.String()].models
			for _, found := range result.Models {
				if idx := slices.IndexFunc(updated.Models, func(m protocol.ConversationModel) bool { return m.ID == found.ID }); idx >= 0 {
					updated.Models[idx] = nodeproviders.RefreshDiscoveredCapabilities(updated, updated.Models[idx], found.Capabilities)
					continue
				}
				model, has := enriched[found.ID]
				if !has {
					model = known[found.ID]
				}
				updated.Models = append(updated.Models, model)
			}
			if len(updated.Models) > 0 && !slices.ContainsFunc(updated.Models, func(m protocol.ConversationModel) bool { return m.ID == updated.DefaultModel }) {
				updated.DefaultModel = updated.Models[0].ID
			}
			saveReq := r.executeObserved("sync-models-save/"+id, protocol.Command{
				Kind: "save_provider",
				Data: protocol.CommandSaveProviderPayload{
					Provider:         updated,
					ExpectedRevision: current.Revision,
				},
			}, nil, func(c *ui.Context, _ protocol.Output, saveErr error) {
				if saveErr != nil {
					r.setProviderModelDiscovery(id, false, strings.TrimSpace(saveErr.Error()))
					r.reportKeys(c, saveErr, "provider_save_failed", "provider_revision_changed", "provider_save_unknown")
					return
				}
				r.setProviderModelDiscovery(id, false, "")
				kit.Toast(c, kit.Done, i18n.T(c, "provider_discovered"))
				r.refreshProviderSnapshot()
			})
			if saveReq == (protocol.RequestID{}) {
				r.setProviderModelDiscovery(id, false, "")
			}
		})
	})
	if discoverReq == (protocol.RequestID{}) && started {
		r.setProviderModelDiscovery(id, false, "")
	}
}
func (r *Runtime) saveCompaction() {
	s := &r.App.Settings.Compaction
	page := r.currentSettingsPage(settings.Providers)
	if page == nil || s.Pending {
		return
	}
	draft := s.Draft
	revision := s.Revision
	s.Pending = true
	command := protocol.Command{Kind: "save_compaction_settings", Data: protocol.ConversationCompactionSettings{Revision: revision, Percent: uint8(draft)}}
	request := r.executeScoped("", command, func(c *ui.Context, out protocol.Output, err error) {
		// The outcome is a toast wherever the pages are; the slider is this
		// Node's only while they show it.
		shown := page.retained()
		if shown {
			s.Pending = false
		}
		if err != nil {
			r.reportKeys(c, err, "compaction_settings_failed", "compaction_settings_conflict", "compaction_settings_unknown")
			return
		}
		if !shown {
			return
		}
		if value, ok := detail[protocol.ConversationCompactionSettings](out.Data); ok {
			s.Saved = float64(value.Percent)
			s.Revision = value.Revision
		} else {
			r.fetchCompaction()
		}
	})
	if request == (protocol.RequestID{}) {
		s.Pending = false
	}
}
