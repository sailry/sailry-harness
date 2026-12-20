package desktop

import (
	"github.com/egoist/mygo/style"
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
	kit.Group(c, "input", i18n.T(c, "dictation_input"), "", nil, func() {
		kit.Card(c, func() {
			kit.WideRow(c, "access", i18n.T(c, "dictation_access"), i18n.T(c, "dictation_access_hint"), func() {
				if m.MicrophoneGranted {
					ui.Text(i18n.T(c, "dictation_access_granted")).Style(style.FontSize(kit.RowFont), style.TextColor(theme.Of(c).MutedForeground))
					return
				}
				// Asking the system for the microphone is the system's
				// prompt, which the preview does not raise.
				kit.Secondary(c, i18n.T(c, "permission_request")).Key("authorize").OnClick(func() {
					m.RunModelAction(c, func(a *settings.ModelActions) {
						if a.Microphone != nil {
							a.Microphone()
						}
					})
				})
			})
			mics := append([]string{i18n.T(c, "dictation_microphone_default")}, m.Microphones...)
			micTitle := i18n.T(c, "dictation_microphone_label")
			kit.WideRow(c, "microphone", micTitle, "", func() {
				settings.Pick(c, "select", micTitle, &m.Microphone, mics, false).OnChange(m.PreferenceChanged).Style(style.Width(style.Fill), style.MinWidth(0))
			})
			if !features.Speech {
				return
			}
			title := i18n.T(c, "dictation_language")
			kit.WideRow(c, "language", title, "", func() {
				languages := []string{i18n.T(c, "dictation_language_auto"), i18n.T(c, "dictation_language_chinese"), i18n.T(c, "dictation_language_english")}
				settings.Pick(c, "select", title, &m.SpeechLanguage, languages, false).OnChange(m.PreferenceChanged).Style(style.Width(style.Fill), style.MinWidth(0))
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
