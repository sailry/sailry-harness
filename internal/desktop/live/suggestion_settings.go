package live

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/protocol"
)

var suggestionSettingsMessages = settings.Messages{Failed: "suggestion_settings_failed", Conflict: "suggestion_settings_conflict", Uncertain: "suggestion_settings_unknown"}

type suggestionSettingsState struct {
	// fetchedRevision is the snapshot revision the setting was last requested or saved at.
	fetchedRevision uint64
	model           settings.Stored[settings.Suggestions]
	known           bool
	fetched         bool
	fetchedVisible  bool
	// models are the host's model choices at its providers' revision.
	models         []kit.ModelOption
	modelsRevision uint64
	modelsKnown    bool
}

// suggestionSettingsFrame binds the Conversation page's follow-up rows to
// the settings host's personal setting, read while the page shows.
func (r *Runtime) suggestionSettingsFrame() {
	owner := r.shownSettings()
	m := r.App.Settings
	if owner == nil || owner.parent != nil && !owner.controller.Connected() {
		m.SaveSuggestions = nil
		m.Suggestions = settings.Stored[settings.Suggestions]{Pending: true}
		return
	}
	state := &owner.suggestionSettings
	m.SaveSuggestions = func() {
		if owner.showsSettings() && (owner.parent == nil || owner.controller.Connected()) {
			state.model.Draft = m.Suggestions.Draft
			owner.saveSuggestionSettings()
		}
	}
	if r.settingsSectionVisible(settings.Conversation) {
		if ((!state.known && !state.fetchedVisible) || !state.fetched || owner.snapshot().SuggestionSettingsRevision > state.fetchedRevision) && !state.model.Pending {
			owner.readSuggestionSettings(false)
		}
		if revision := owner.controller.ProviderRevision(); !state.modelsKnown || state.modelsRevision != revision {
			state.models, state.modelsRevision, state.modelsKnown = suggestionModelOptions(owner.modelOptions()), revision, true
		}
		m.SuggestionModels = state.models
	}
	owner.publishSuggestionSettings()
}

// suggestionModelOptions offers models without their efforts: suggestions
// always use a model's lowest.
func suggestionModelOptions(options []kit.ModelOption) []kit.ModelOption {
	for i := range options {
		options[i].Efforts, options[i].DefaultEffort = nil, ""
	}
	return options
}

func (r *Runtime) readSuggestionSettings(quiet bool) {
	state := &r.suggestionSettings
	if state.model.Pending {
		return
	}
	targetRevision := r.snapshot().SuggestionSettingsRevision
	state.model.Pending, state.fetched, state.fetchedRevision = true, true, targetRevision
	if !quiet {
		state.fetchedVisible = true
	}
	r.publishSuggestionSettings()
	r.execute(protocol.Command{Kind: "read_suggestion_settings"}, func(c *ui.Context, out protocol.Output, err error) {
		state.model.Pending = false
		defer r.publishSuggestionSettings()
		if err != nil {
			if !quiet {
				r.reportKeys(c, err, suggestionSettingsMessages.Failed, suggestionSettingsMessages.Conflict, suggestionSettingsMessages.Uncertain)
			}
			return
		}
		value, ok := detail[protocol.ConversationSuggestionSettings](out.Data)
		if !ok {
			return
		}
		saved := suggestionChoice(value)
		if !state.known || state.model.Draft == state.model.Saved {
			state.model.Draft = saved
		}
		state.known = true
		state.model.Saved, state.model.Revision = saved, value.Revision
		state.fetchedRevision = max(state.fetchedRevision, value.Revision)
	})
}

func (r *Runtime) saveSuggestionSettings() {
	state := &r.suggestionSettings
	if state.model.Pending {
		return
	}
	input := protocol.ConversationSuggestionSettings{Revision: state.model.Revision, Enabled: state.model.Draft.Enabled}
	if id := state.model.Draft.Model; id != "" {
		provider, name, ok := strings.Cut(id, "/")
		parsed, err := protocol.ParseProviderID(provider)
		if !ok || err != nil || name == "" {
			return
		}
		input.Model = &protocol.ConversationSuggestionModel{Provider: parsed, Model: name}
	}
	state.model.Pending = true
	r.publishSuggestionSettings()
	r.saveSetting(protocol.Command{Kind: "save_suggestion_settings", Data: input}, suggestionSettingsMessages, func(out protocol.Output, ok bool) {
		state.model.Pending = false
		defer r.publishSuggestionSettings()
		if !ok {
			return
		}
		if value, valid := detail[protocol.ConversationSuggestionSettings](out.Data); valid {
			saved := suggestionChoice(value)
			if !state.known || state.model.Draft == state.model.Saved {
				state.model.Draft = saved
			}
			state.known, state.fetched, state.fetchedVisible = true, true, true
			state.model.Saved, state.model.Revision = saved, value.Revision
			state.fetchedRevision = max(state.fetchedRevision, value.Revision)
		}
	})
}

func (r *Runtime) publishSuggestionSettings() {
	if r.showsSettings() {
		r.App.Settings.Suggestions = r.suggestionSettings.model
	}
}

func (r *Runtime) suggestionsEnabled() bool {
	if r == nil {
		return true
	}
	state := &r.suggestionSettings
	if r.controller != nil && r.controller.Connected() &&
		(!state.fetched || r.snapshot().SuggestionSettingsRevision > state.fetchedRevision) && !state.model.Pending {
		r.readSuggestionSettings(true)
	}
	if !state.known {
		return true
	}
	return state.model.Saved.Enabled
}

func suggestionChoice(value protocol.ConversationSuggestionSettings) settings.Suggestions {
	choice := settings.Suggestions{Enabled: value.Enabled}
	if value.Model != nil {
		choice.Model = modelKey(value.Model.Provider, value.Model.Model)
	}
	return choice
}
