//go:build sailry_no_speech || !sailry_with_onnx || sailry_no_onnx

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (*Runtime) waitSpeechDownloads() {}
func (*dictationState) held(protocol.ModelsItem) (libraryHolding, bool) {
	return libraryHolding{}, false
}

func showSpeechUnavailable(c *ui.Context) {
	kit.Toast(c, kit.Failed, i18n.T(c, "dictation_unavailable"))
}

// Reject retained model actions without opening a local model index.
func (r *Runtime) selectSpeechModel(string)                 { r.enqueue(showSpeechUnavailable) }
func (r *Runtime) installSpeechModel(string)                { r.enqueue(showSpeechUnavailable) }
func (r *Runtime) updateSpeechModel(string)                 { r.enqueue(showSpeechUnavailable) }
func (r *Runtime) cancelSpeechModel(string)                 { r.enqueue(showSpeechUnavailable) }
func (r *Runtime) deleteSpeechModel(string)                 { r.enqueue(showSpeechUnavailable) }
func (r *Runtime) addSpeechModel(protocol.ModelsDefinition) { r.enqueue(showSpeechUnavailable) }
