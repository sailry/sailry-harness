package node

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"

	"github.com/sailry/sailry-harness/internal/localmodels"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/office"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type pageFixture struct {
	serviceTestModule
	revision  string
	authorize func(moduleapi.OCRRequest) error
	read      func(moduleapi.OCRRequest, int, int, []byte) (string, error)
}

func (p *pageFixture) OCRRevision() string { return p.revision }
func (p *pageFixture) AuthorizeOCR(_ context.Context, r moduleapi.OCRRequest) error {
	return p.authorize(r)
}
func (p *pageFixture) ReadOCR(_ context.Context, r moduleapi.OCRRequest, w, h int, b []byte) (string, error) {
	return p.read(r, w, h, b)
}

func samplePage(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	im := image.NewRGBA(image.Rect(0, 0, 1, 1))
	im.SetRGBA(0, 0, color.RGBA{R: 30, G: 60, B: 90, A: 255})
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	return append(buf.Bytes(), []byte("private metadata")...)
}

func TestOCRPageProvider(t *testing.T) {
	caller := catalogProductModule{"sample"}
	approved := false
	denied := errors.New("background processing disabled")
	p := &pageFixture{serviceTestModule: "reader", revision: "one"}
	p.authorize = func(r moduleapi.OCRRequest) error {
		if r.Background {
			return denied
		}
		if r.ModuleID != caller.ID() || r.Page != 0 {
			t.Fatalf("request = %+v", r)
		}
		approved = true
		return nil
	}
	p.read = func(r moduleapi.OCRRequest, w, h int, b []byte) (string, error) {
		if !approved || w != 1 || h != 1 || len(b) != cap(b) || !bytes.Equal(b, []byte{30, 60, 90}) {
			t.Fatal("unexpected pixels or missing authorization")
		}
		approved = false
		return "sample", nil
	}
	n := serviceTestNode(t, moduleapi.Assembly{Modules: []moduleapi.Module{p, caller}})
	data := samplePage(t)
	for range 2 {
		got, err := n.moduleHostFor(caller).RecognizePage(t.Context(), "private.png", data, 0)
		if err != nil || got != "sample" {
			t.Fatalf("recognize = %q, %v", got, err)
		}
	}
	knowledge := n.knowledgeOCR()
	if knowledge == nil {
		t.Fatal("missing knowledge reader")
	}
	sig, err := knowledge.Signature(t.Context())
	if err != nil || sig == [32]byte{} {
		t.Fatalf("missing provider signature: %v", err)
	}
	p.revision = "two"
	next, err := knowledge.Signature(t.Context())
	if err != nil || sig == next {
		t.Fatal("provider revision reused cached OCR")
	}
	if _, err = knowledge.Parts(t.Context(), "scan.png", data); !errors.Is(err, denied) {
		t.Fatalf("unexpected background result: %v", err)
	}
	settings := n.localModels.registry.Settings()
	settings.Choices[protocol.ModelsKindOcr] = protocol.ModelsLocalChoice{Enabled: false}
	if err := n.localModels.registry.Configure(settings, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = n.moduleHostFor(caller).RecognizePage(t.Context(), "scan.png", data, 0); !isFaultCode(err, protocol.ErrorCodeNotConfigured) {
		t.Fatalf("disabled OCR was used: %v", err)
	}
	if _, err = (nodeModuleHost{node: n, moduleID: "unknown"}).RecognizePage(t.Context(), "scan.png", data, 0); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("unregistered caller: %v", err)
	}
}

func TestOCRPageProviderPDF(t *testing.T) {
	data, err := os.ReadFile("../localmodels/ocr/testdata/shapes.pdf")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	p := &pageFixture{serviceTestModule: "reader", revision: "one"}
	p.authorize = func(r moduleapi.OCRRequest) error {
		if !r.Background || r.ModuleID != "" || r.Page != 2 {
			t.Fatalf("unexpected page request: %+v", r)
		}
		return nil
	}
	p.read = func(r moduleapi.OCRRequest, w, h int, b []byte) (string, error) {
		if w != 2000 || len(b) != w*h*3 {
			t.Fatal("not a rendered page")
		}
		calls++
		return "scan", nil
	}
	n := &Node{modules: moduleapi.Assembly{Modules: []moduleapi.Module{p}}}
	parts := []office.Part{{Text: "embedded"}, {Text: " "}}
	got, err := n.scannedParts(t.Context(), data, parts, moduleapi.OCRRequest{Background: true})
	if err != nil || calls != 1 || got[0].Text != "embedded" || got[1].Text != "scan" {
		t.Fatalf("parts: %+v, %v, calls=%d", got, err, calls)
	}
	if _, err = n.scannedParts(t.Context(), nil, got, moduleapi.OCRRequest{}); err != nil || calls != 1 {
		t.Fatal("unexpected processing of searchable PDF")
	}
}

func TestOCRPageProviderGuards(t *testing.T) {
	data := samplePage(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := &pageFixture{serviceTestModule: "reader", revision: "one"}
	n := &Node{modules: moduleapi.Assembly{Modules: []moduleapi.Module{p}}}
	p.authorize = func(moduleapi.OCRRequest) error { cancel(); return nil }
	if _, err := n.documentParts(ctx, "sample.png", data, localmodels.Interactive); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	p.authorize = func(moduleapi.OCRRequest) error { return nil }
	p.read = func(moduleapi.OCRRequest, int, int, []byte) (string, error) { return string([]byte{0xff}), nil }
	if _, err := n.documentParts(t.Context(), "sample.png", data, localmodels.Interactive); !isFaultCode(err, protocol.ErrorCodeUnavailable) {
		t.Fatalf("bad text: %v", err)
	}
	p.revision = ""
	if _, err := n.documentParts(t.Context(), "sample.png", data, localmodels.Interactive); !isFaultCode(err, protocol.ErrorCodeInvalidRequest) {
		t.Fatalf("empty revision: %v", err)
	}
	n.modules.Modules = append(n.modules.Modules, &pageFixture{serviceTestModule: "second"})
	if _, err := n.documentParts(t.Context(), "sample.png", data, localmodels.Interactive); !isFaultCode(err, protocol.ErrorCodeConflict) {
		t.Fatalf("duplicate: %v", err)
	}
}
