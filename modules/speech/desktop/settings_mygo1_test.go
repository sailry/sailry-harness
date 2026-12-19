//go:build mygo1

package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/localmodels/features"
)

func TestDictationBuildControls(t *testing.T) {
	state := settings.New()
	if state.HasSection(settings.Dictation) {
		t.Fatal("voice input visible before registration")
	}
	var a shell.Assembly
	Register(&a)
	state.SetNativePages(a.SettingsPages)
	if state.HasSection(settings.Dictation) != features.Capture {
		t.Fatal("dictation visibility does not match microphone support")
	}
	if !features.Capture {
		return
	}
	state.Open(settings.Dictation)
	m := state.Model
	m.SpeechTab = 1
	tt := uitest.New(func(c *ui.Context) { settings.Page(c, state, nil, settings.Look{}) }, 1100, 900, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	t.Cleanup(tt.Close)
	tt.Frame()
	if !tt.HasText(i18n.In("en", "dictation_microphone_label")) {
		t.Fatal("missing microphone choice")
	}
	for _, key := range []string{"dictation_language", "knowledge_installed", "local_models_available"} {
		if got := tt.HasText(i18n.In("en", key)); got != features.Speech {
			t.Errorf("%s visibility=%t, want %t", key, got, features.Speech)
		}
	}
	if m.LibraryRequest().Open != features.Speech {
		t.Fatal("local model hub opened without local recognition or failed to open when available")
	}
}
