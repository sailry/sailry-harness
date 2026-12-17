package externalbrowser

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestExtensionArtifacts(t *testing.T) {
	b := New(Options{})
	defer b.Shutdown()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var original bytes.Buffer
	if err := png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 128, int(protocol.MAX_IMAGE_SIDE)+300))); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		action protocol.ExternalBrowserAction
		field  string
		data   []byte
	}{
		{"screenshot", "base64_image", original.Bytes()},
		{"print_to_pdf", "pdf_base64", []byte("%PDF-1.7\n%%EOF")},
	} {
		call := Call{Request: protocol.NewRequestID(), Root: root, Action: tc.action}
		result := map[string]any{tc.field: base64.StdEncoding.EncodeToString(tc.data)}
		media, err := b.artifact(t.Context(), call, result, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := result[tc.field]; ok {
			t.Fatal("encoded capture leaked into text")
		}
		if tc.action == "screenshot" && (media["data"] == nil || result["height"].(uint32) > uint32(protocol.MAX_IMAGE_SIDE)) {
			t.Fatal("missing bounded preview")
		}
		saved, err := os.ReadFile(filepath.Join(root, result["path"].(string)))
		if err != nil || !bytes.Equal(saved, tc.data) {
			t.Fatal("saved file differs from original", err)
		}
	}
}
