//go:build !sailry_no_speech && (!sailry_with_onnx || sailry_no_onnx)

package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/assembly/desktop"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/speech/capture"
)

func checkSpeechLibrary(t *testing.T) {
	var state dictationState
	if _, ok := state.held(protocol.ModelsItem{}); ok {
		t.Fatal("API dictation exposed a local speech library")
	}
}

func checkDictation(t *testing.T) {
	state := settings.NewLive()
	state.SetNativePages(desktop.Harness().SettingsPages)
	if !state.HasSection(settings.Dictation) {
		t.Fatal("microphone settings unavailable")
	}
	selected := "stored"
	names, index := microphoneChoices([]capture.Device{{ID: "another", Name: "Another"}}, &selected, "Missing")
	if len(names) != 2 || index != 2 || names[1] != "Missing" {
		t.Fatalf("missing device choice: %v, %d", names, index)
	}
}

func stageDictationCapture(*testing.T, func(string)) {}
