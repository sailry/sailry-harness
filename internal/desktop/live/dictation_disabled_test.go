//go:build sailry_no_speech

package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func checkSpeechLibrary(t *testing.T) {
	var state dictationState
	if _, ok := state.held(protocol.ModelsItem{}); ok {
		t.Fatal("speech library still available")
	}
}

func checkDictation(t *testing.T) {
	state := settings.NewLive()
	if state.HasSection(settings.Dictation) {
		t.Fatal("dictation settings still available")
	}
	r := &Runtime{}
	r.dictationFrame(nil)
	r.waitSpeechDownloads()
}

func stageDictationCapture(*testing.T, func(string)) {}
