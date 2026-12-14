//go:build integration && sailry_with_onnx && !sailry_no_onnx && !sailry_no_speech

package main

import (
	"os"
	"testing"

	"github.com/sailry/sailry-harness/internal/speech"
)

func TestPackagedSpeech(t *testing.T) {
	if os.Getenv("SAILRY_PACKAGE_PROBE") != "1" {
		t.Skip("run beside an opted-in package")
	}
	if err := speech.Initialize(); err != nil {
		t.Errorf("sherpa-onnx: %v", err)
	}
}
