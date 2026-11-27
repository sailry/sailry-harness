package model

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestStudioInputMediaHTTPFixture(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, img image.Image) (string, []byte) {
		t.Helper()
		var data bytes.Buffer
		if err := png.Encode(&data, img); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		return path, data.Bytes()
	}
	sourcePath, source := write("source.png", image.NewRGBA(image.Rect(0, 0, 2, 1)))
	mask := image.NewGray(image.Rect(0, 0, 2, 1))
	mask.SetGray(0, 0, color.Gray{Y: 255})
	maskPath, _ := write("brush.png", mask)
	framePath, frame := write("frame.png", image.NewGray(image.Rect(0, 0, 1280, 720)))
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			http.Error(w, "expected multipart", http.StatusBadRequest)
			return
		}
		defer r.MultipartForm.RemoveAll()
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer fixture-only-key" {
			t.Error("missing BYOK fixture authorization")
		}
		check := func(field string) []byte {
			part, header, err := r.FormFile(field)
			if err != nil {
				t.Error(err)
				return nil
			}
			defer part.Close()
			if header.Header.Get("Content-Type") != "image/png" {
				t.Errorf("wrong %s type: %s", field, header.Header.Get("Content-Type"))
			}
			b, err := io.ReadAll(part)
			if err != nil {
				t.Error(err)
			}
			return b
		}
		switch r.URL.Path {
		case "/v1/images/edits":
			if r.FormValue("model") != "gpt-image-1" || r.FormValue("prompt") != "replace" || !bytes.Equal(check("image[]"), source) {
				t.Error("incorrect edit capability or reference part")
			}
			alpha, err := png.Decode(bytes.NewReader(check("mask")))
			if err != nil {
				t.Error(err)
			} else {
				_, _, _, editable := alpha.At(0, 0).RGBA()
				_, _, _, protected := alpha.At(1, 0).RGBA()
				if editable != 0 || protected != 65535 {
					t.Errorf("incorrect brush alpha: editable=%d protected=%d", editable, protected)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"b64_json": base64.StdEncoding.EncodeToString(source)}}})
		case "/v1/videos":
			if r.FormValue("model") != "sora-2" || r.FormValue("prompt") != "pan" || r.FormValue("seconds") != "4" || r.FormValue("size") != "1280x720" || r.Header.Get("Idempotency-Key") != "fixture-attempt" || !bytes.Equal(check("input_reference"), frame) {
				t.Error("incorrect frame submission fields")
			}
			_, _ = io.WriteString(w, `{"id":"fixture-video"}`)
		default:
			t.Error("unexpected fixture request", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	bind := func(name string) Binding {
		t.Helper()
		p := protocol.DefaultConversationProvider()
		p.ID, p.Name, p.Enabled = protocol.NewProviderID(), "Fixture", true
		p.Api, p.Authentication, p.Endpoint = protocol.ConversationModelApiResponses, protocol.AuthenticationApiKey, server.URL+"/v1"
		cfg := protocol.DefaultSessionConfig()
		cfg.Provider, cfg.Model, cfg.Mode, cfg.Permission = p.ID, name, protocol.WorkModeCode, protocol.PermissionAsk
		secret := protocol.NewSecret("fixture-only-key")
		binding, err := Capture(p, cfg, &secret, protocol.NewSessionID())
		if err != nil {
			t.Fatal(err)
		}
		return binding
	}
	edit, err := EditReferenceImage(t.Context(), bind("gpt-image-1"), "replace", sourcePath, maskPath)
	if err != nil || !bytes.Equal(edit, source) {
		t.Fatalf("edit output: %v", err)
	}
	v := bind("sora-2")
	job, err := SubmitVideoReference(t.Context(), v, "pan", "fixture-attempt", "16:9", 4000, framePath)
	if err != nil || job != "fixture-video" {
		t.Fatalf("video job %q: %v", job, err)
	}
	var failure *Failure
	_, err = SubmitVideoReference(t.Context(), v, "pan", "fixture-attempt", "16:9", 3000, framePath)
	if !errors.As(err, &failure) || failure.Kind != InvalidRequest || calls.Load() != 2 {
		t.Fatalf("invalid input reached provider or lost validation: calls=%d err=%v", calls.Load(), err)
	}
}
