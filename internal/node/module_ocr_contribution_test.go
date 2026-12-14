//go:build !sailry_no_ocr && sailry_with_onnx && !sailry_no_onnx

package node

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
)

type recognitionModule struct{ serviceTestModule }

func (recognitionModule) ProvidesOCR() bool { return true }

func TestPageRecognitionRequiresContribution(t *testing.T) {
	n := &Node{modules: moduleapi.Assembly{Modules: []moduleapi.Module{catalogProductModule{"ocr"}}}}
	_, err := (nodeModuleHost{node: n}).RecognizePage(t.Context(), "fixture.png", nil, 0)
	requireModuleUnavailable(t, err)
	n.modules.Modules = []moduleapi.Module{recognitionModule{"recognition-provider"}}
	if !n.providesOCR() {
		t.Fatal("the declared OCR provider was not recognized")
	}
}
