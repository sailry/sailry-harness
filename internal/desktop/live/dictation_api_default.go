//go:build !sailry_no_speech && (!sailry_with_onnx || sailry_no_onnx)

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
)

type dictationState struct {
	page microphonePage
	api  voiceInputState
}

func (x *conversationActions) Dictate(d *composer.Dictation, cmd composer.DictationCommand) {
	x.apiDictate(d, cmd)
}
func (r *Runtime) dictationFrame(c *ui.Context) { r.microphoneFrame(c) }
func (r *Runtime) projectDictation() {
	if r.App.Settings.ModelActions == nil {
		r.App.Settings.ModelActions = r.modelActions()
	}
}
