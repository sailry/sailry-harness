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
	// revision is the snapshot revision the setting was last read at.
	revision uint64
	model    settings.Stored[settings.Suggestions]
	known    bool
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
		if (!state.known || owner.snapshot().SuggestionSettingsRevision > state.revision) && !state.model.Pending {
			owner.readSuggestionSettings()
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

func (r *Runtime) readSuggestionSettings() {
	state := &r.suggestionSettings
	if state.model.Pending {
		return
	}
	state.model.Pending, state.known = true, true
	state.revision = r.snapshot().SuggestionSettingsRevision
	r.publishSuggestionSettings()
	r.execute(protocol.Command{Kind: "read_suggestion_settings"}, func(c *ui.Context, out protocol.Output, err error) {
		state.model.Pending = false
		defer r.publishSuggestionSettings()
		if err != nil {
			r.reportKeys(c, err, suggestionSettingsMessages.Failed, suggestionSettingsMessages.Conflict, suggestionSettingsMessages.Uncertain)
			return
		}
		value, ok := detail[protocol.ConversationSuggestionSettings](out.Data)
		if !ok {
			return
		}
		saved := suggestionChoice(value)
		if state.model.Draft == state.model.Saved {
			state.model.Draft = saved
		}
		state.model.Saved, state.model.Revision, state.revision = saved, value.Revision, value.Revision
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
			state.model.Saved, state.model.Revision, state.revision = suggestionChoice(value), value.Revision, value.Revision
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
		(!state.known || r.snapshot().SuggestionSettingsRevision > state.revision) && !state.model.Pending {
		r.readSuggestionSettings()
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
