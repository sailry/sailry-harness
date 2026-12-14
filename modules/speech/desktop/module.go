// Package desktop contributes voice controls to every shared composer.
package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/localmodels/features"
	"github.com/sailry/sailry-harness/modules/speech/desktop/controls"
)

func Register(a *shell.Assembly) {
	if features.Capture {
		a.SettingsPages = append(a.SettingsPages, Page())
		a.RegisterComposerEndControl(controls.VoiceChatControl())
		a.RegisterComposerEndControl(controls.DictationControl())
	}
}
