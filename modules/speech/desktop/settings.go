//go:build !mygo1

package desktop

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/localmodels/features"
)

func Page() settings.NativePage {
	return settings.NativePage{Section: settings.Dictation, Group: "settings_group_app", Order: 500, Icon: icons.Microphone, Render: dictation}
}

func dictation(c *ui.Context, state *settings.State) {
	m := state.Model
	p := theme.Of(c)
	kit.Group(c, "input", i18n.T(c, "dictation_input"), "", nil, func() {
		kit.Card(c, func() {
			kit.WideRow(c, "access", i18n.T(c, "dictation_access"), i18n.T(c, "dictation_access_hint"), func() {
				if m.MicrophoneGranted {
					ui.Text(c, i18n.T(c, "dictation_access_granted")).FontSize(kit.RowFont).TextColor(p.MutedForeground)
					return
				}
				// Asking the system for the microphone is the system's
				// prompt, which the preview does not raise.
				kit.Secondary(c.Key("authorize"), i18n.T(c, "permission_request")).OnClick(func() {
					m.RunModelAction(c, func(a *settings.ModelActions) {
						if a.Microphone != nil {
							a.Microphone()
						}
					})
				})
			})
			mics := append([]string{i18n.T(c, "dictation_microphone_default")}, m.Microphones...)
			title := i18n.T(c, "dictation_microphone_label")
			kit.WideRow(c, "microphone", title, "", func() { settings.Pick(c, "select", title, &m.Microphone, mics, false).Fill() })
			if !features.Speech {
				return
			}
			title = i18n.T(c, "dictation_language")
			kit.WideRow(c, "language", title, "", func() {
				settings.Pick(c, "select", title, &m.SpeechLanguage, []string{i18n.T(c, "dictation_language_auto"), i18n.T(c, "dictation_language_chinese"), i18n.T(c, "dictation_language_english")}, false).Fill()
			})
		})
	})
	if features.Speech {
		settings.ModelLibraryList(c, m, settings.ModelList{
			Kind: settings.ModelsSpeech, Title: i18n.T(c, "dictation_local_model"), FallbackName: i18n.T(c, "dictation_model_name"),
			Models: m.Speech, Selected: &m.SpeechModel, Tab: &m.SpeechTab, Query: &m.SpeechQuery,
		})
	}
}
