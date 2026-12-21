package files

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestPassThroughImageChecksPixelData(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	good := buf.Bytes()
	bad := good[:bytes.Index(good, []byte("IDAT"))+5]
	if _, err := png.DecodeConfig(bytes.NewReader(bad)); err != nil {
		t.Fatalf("fixture must have a readable header: %v", err)
	}
	for _, prepare := range []struct {
		name  string
		check func([]byte) ([]byte, error)
	}{
		{"file", func(data []byte) ([]byte, error) { _, _, b, err := PrepareImage(data); return b, err }},
		{"capture", func(data []byte) ([]byte, error) { _, _, b, err := PrepareCapture(data); return b, err }},
	} {
		if data, err := prepare.check(bad); err == nil || data != nil {
			t.Fatalf("%s accepted truncated PNG", prepare.name)
		}
		if data, err := prepare.check(good); err != nil || !bytes.Equal(data, good) {
			t.Fatalf("%s changed a valid image: %v", prepare.name, err)
		}
	}
}
