package model

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/netproxy"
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
	t.Run("edit deadline and parent cancellation", func(t *testing.T) {
		// Inspect the outgoing request before dialing. A server-side context
		// does not carry the client's deadline. Keep this subtest serial.
		transport := netproxy.Transport()
		proxy := transport.Proxy
		defer func() { transport.Proxy = proxy }()
		for _, shorter := range []bool{false, true} {
			parent := t.Context()
			if shorter {
				var stop context.CancelFunc
				parent, stop = context.WithTimeout(parent, time.Minute)
				defer stop()
			}
			ctx, cancel := context.WithCancel(parent)
			defer cancel()
			start := time.Now()
			transport.Proxy = func(req *http.Request) (*url.URL, error) {
				deadline, ok := req.Context().Deadline()
				if req.URL.Path != "/v1/images/edits" || !ok {
					t.Fatalf("missing edit request deadline: %s", req.URL.Path)
				}
				if want, limited := parent.Deadline(); limited {
					if !deadline.Equal(want) {
						t.Errorf("deadline %v, want parent deadline %v", deadline, want)
					}
				} else if deadline.Before(start.Add(10*time.Minute)) || deadline.After(time.Now().Add(10*time.Minute)) {
					t.Errorf("edit deadline %v, want 600 seconds", deadline.Sub(start))
				}
				cancel()
				return nil, context.Canceled
			}
			_, err := EditReferenceImage(ctx, bind("gpt-image-1"), "replace", sourcePath, maskPath)
			var failure *Failure
			if !errors.As(err, &failure) || failure.Kind != Cancelled {
				t.Fatalf("parent cancellation not propagated: %v", err)
			}
		}
	})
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

func TestEditReferenceImagesAndDualFrameVideoWithOptions(t *testing.T) {
	dir := t.TempDir()
	var imgBuf bytes.Buffer
	if err := png.Encode(&imgBuf, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	img1 := imgBuf.Bytes()
	img2 := imgBuf.Bytes()
	p1 := filepath.Join(dir, "model.png")
	p2 := filepath.Join(dir, "garment.png")
	if err := os.WriteFile(p1, img1, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p2, img2, 0o600); err != nil {
		t.Fatal(err)
	}

	var gotImageCount int
	var gotSize, gotRatio string
	var gotStart, gotEnd bool
	var gotVidRes, gotVidSize string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reader, err := r.MultipartReader()
		if err != nil {
			t.Fatalf("multipart: %v", err)
		}
		fields := map[string]string{}
		for {
			part, err := reader.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			data, _ := io.ReadAll(part)
			switch part.FormName() {
			case "image[]":
				gotImageCount++
			case "input_reference":
				gotStart = len(data) > 0
			case "last_frame":
				gotEnd = len(data) > 0
			default:
				fields[part.FormName()] = string(data)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/images/edits":
			gotSize = fields["size"]
			gotRatio = fields["aspect_ratio"]
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"b64_json": base64.StdEncoding.EncodeToString(img1)}}})
		case "/v1/videos":
			gotVidRes = fields["resolution"]
			gotVidSize = fields["size"]
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "vid-dual-1"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	bindManaged := func(name string) Binding {
		p := protocol.DefaultConversationProvider()
		p.ID, p.Name, p.Enabled, p.ManagedSource = protocol.NewProviderID(), "Managed Cloud", true, "managed-cloud"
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

	out, err := EditReferenceImagesWithOptions(t.Context(), bindManaged("image-pro"), "try-on", []string{p1, p2}, "", "3:4", 1536, 2048)
	if err != nil || len(out) == 0 {
		t.Fatalf("EditReferenceImagesWithOptions failed: %v", err)
	}
	if gotImageCount != 2 || gotSize != "1536x2048" || gotRatio != "3:4" {
		t.Fatalf("unexpected edit fields: images=%d size=%q ratio=%q", gotImageCount, gotSize, gotRatio)
	}

	jobID, err := SubmitVideoReferenceWithOptions(t.Context(), bindManaged("video-pro"), "morph smoothly", "idem-dual-1", "16:9", 6000, "1080p", p1, p2)
	if err != nil || jobID != "vid-dual-1" {
		t.Fatalf("SubmitVideoReferenceWithOptions failed: id=%q err=%v", jobID, err)
	}
	if !gotStart || !gotEnd || gotVidRes != "1080p" || gotVidSize != "1920x1080" {
		t.Fatalf("unexpected dual-frame video fields: start=%v end=%v res=%q size=%q", gotStart, gotEnd, gotVidRes, gotVidSize)
	}

	// Reject unsupported resolution on managed provider.
	var failure *Failure
	if _, err := SubmitVideoReferenceWithOptions(t.Context(), bindManaged("video-pro"), "morph", "idem-bad-res", "16:9", 6000, "2160p", p1, ""); !errors.As(err, &failure) || failure.Kind != InvalidRequest {
		t.Fatalf("expected InvalidRequest for unsupported resolution, got %v", err)
	}

	// Reject end frame on non-managed provider.
	nonManaged := bindManaged("sora-2")
	nonManaged.Provider.ManagedSource = ""
	if _, err := SubmitVideoReferenceWithOptions(t.Context(), nonManaged, "morph", "idem-non-managed-end", "16:9", 4000, "", p1, p2); !errors.As(err, &failure) || failure.Kind != InvalidRequest {
		t.Fatalf("expected InvalidRequest for non-managed end frame, got %v", err)
	}
}
