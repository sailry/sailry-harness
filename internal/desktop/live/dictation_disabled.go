//go:build sailry_no_speech

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
)

type dictationState struct{}

func (*Runtime) dictationFrame(*ui.Context) {}
func (*Runtime) projectDictation()          {}
func (x *conversationActions) Dictate(_ *composer.Dictation, command composer.DictationCommand) {
	if command == composer.StartDictation {
		showSpeechUnavailable(x.c)
	}
}

// The settings page is absent. Reject commands from a retained library action
// without opening the model index or requesting microphone access.
func (r *Runtime) requestMicrophone() { r.enqueue(showSpeechUnavailable) }
