package settings

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

var sandboxMessages = Messages{"sandbox_settings_saved", "sandbox_settings_failed", "sandbox_settings_conflict", "sandbox_settings_unknown"}

var suggestionMessages = Messages{Failed: "suggestion_settings_failed", Conflict: "suggestion_settings_conflict", Uncertain: "suggestion_settings_unknown"}

var PersonalInstructionsMessages = Messages{Failed: "settings_custom_prompt_failed", Conflict: "settings_custom_prompt_conflict", Uncertain: "settings_custom_prompt_unknown"}

// PersonalInstructions holds the editor draft for one settings host.
type PersonalInstructions struct {
	Saved, Draft                      string
	Known, Pending, Failed, Uncertain bool
	// focus is the editor's focus binding; edited is an edit not yet
	// handed to the save, which leaving the editor does (SettleEdits).
	focus, edited bool
}

func conversation(c *ui.Context, m *Model) {
	kit.Group(c, "execution", i18n.T(c, "settings_execution"), "", nil, func() {
		if m.ExecutionSettingsStatus != "" {
			settingsTargetStatus(c, m.ExecutionSettingsStatus)
			return
		}
		kit.Card(c, func() {
			if settingSwitch(c, "sandbox", i18n.T(c, "settings_command_sandbox"), i18n.T(c, "settings_command_sandbox_description"), &m.Sandbox.Draft, m.Live && m.SaveSandbox == nil || m.Sandbox.Pending) {
				if m.Live {
					m.SaveSandbox()
				} else {
					report(c, m.Sandbox.Commit(), sandboxMessages)
				}
			}
			for _, row := range m.ExecutionSettings {
				row.Render(c)
			}
		})
	})
	personalInstructions(c, m)
	kit.Group(c, "messages", i18n.T(c, "settings_messages"), "", nil, func() {
		kit.Card(c, func() {
			kit.SegmentedRow(c, "display", i18n.T(c, "settings_message_display"), i18n.T(c, "settings_message_display_description"),
				&m.MessageDisplay, i18n.T(c, "message_display_detailed"), i18n.T(c, "message_display_compact"))
			kit.SegmentedRow(c, "send-mode", i18n.T(c, "settings_message_send_mode"), i18n.T(c, "settings_message_send_mode_description"),
				&m.MessageSendMode, i18n.T(c, "message_send_mode_tab"), i18n.T(c, "message_send_mode_enter"))
			suggestions(c, m)
		})
	})
}

// suggestions are the settings host's follow-up suggestion rows: the switch
// and, while it is on, the model they use.
func suggestions(c *ui.Context, m *Model) {
	s := &m.Suggestions
	locked := s.Pending || m.Live && m.SaveSuggestions == nil
	save := func() {
		if m.Live {
			m.SaveSuggestions()
		} else {
			report(c, s.Commit(), suggestionMessages)
		}
	}
	if settingSwitch(c, "suggestions", i18n.T(c, "settings_prompt_suggestions"), i18n.T(c, "settings_prompt_suggestions_description"), &s.Draft.Enabled, locked) {
		save()
	}
	if !s.Draft.Enabled {
		return
	}
	label := i18n.T(c, "settings_suggestion_model")
	kit.WideRow(c, "suggestion-model", label, "", func() {
		kit.ModelSelect(c.Key("select"), kit.ModelSelectProps{Label: label, None: i18n.T(c, "settings_suggestion_model_follow"), Models: m.SuggestionModels,
			Model: s.Draft.Model, Disabled: locked, OnChange: func(id, _ string) {
				if id != s.Draft.Model {
					s.Draft.Model = id
					save()
				}
			}}).FillWidth().MinWidth(0)
	})
}

func personalInstructions(c *ui.Context, m *Model) {
	if m.ExecutionSettingsStatus != "" {
		return
	}
	e := m.PersonalInstructions
	label := i18n.T(c, "settings_custom_prompt")
	kit.Group(c, "personal-instructions", label, i18n.T(c, "settings_custom_prompt_description"), func() {
		if e == nil || e.Pending {
			return
		}
		if !e.Known && m.ReadPersonalInstructions != nil {
			kit.Secondary(c.Key("reload"), i18n.T(c, "settings_retry")).OnClick(m.ReadPersonalInstructions)
		} else if m.RetryPersonalInstructions != nil && (e.Uncertain || e.Failed && e.Draft != e.Saved) {
			action := "settings_retry"
			if e.Uncertain {
				action = "files_check_result"
			}
			kit.Secondary(c.Key("retry"), i18n.T(c, action)).OnClick(m.RetryPersonalInstructions)
		}
	}, func() {
		if e == nil {
			return
		}
		// A Kit surface like the settings cards: their frost, border and
		// corners, with the input's focus and hover borders.
		p := theme.Of(c)
		area := ui.TextArea(c.Key(m.ManagedNode), &e.Draft).Label(label).Placeholder(i18n.T(c, "settings_custom_prompt_placeholder")).
			Disabled(!e.Known || e.Uncertain || m.Live && m.EditPersonalInstructions == nil).FillWidth().Height(120).
			FontSize(14).Padding(12, 16).Radius(p.RadiusLg).Border(1, p.Border).Background(ui.Color{}).
			TextColor(p.SurfaceForeground).FocusBind(&e.focus, true)
		if kit.Frost(c, area, p.Surface, kit.CardTint).Changed() {
			if m.Live {
				e.edited = true
			} else {
				e.Saved = e.Draft
			}
		}
	})
}

// Detach releases the editor from the page: it drops a waiting focus request
// and reports whether an edit still waits for its save.
func (e *PersonalInstructions) Detach() bool {
	edited := e.edited
	e.edited, e.focus = false, false
	return edited
}

// SettleEdits hands the custom prompt's edit to its save once the editor
// loses focus: another control, another window, or another page that no
// longer builds it. The shell calls it every frame, whichever page shows.
func SettleEdits(c *ui.Context, m *Model) {
	e := m.PersonalInstructions
	if e == nil || !e.edited || ui.FocusedValue(c, &e.focus) {
		return
	}
	e.edited = false
	if m.EditPersonalInstructions != nil {
		m.EditPersonalInstructions()
	}
}
