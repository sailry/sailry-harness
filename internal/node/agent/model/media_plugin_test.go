package model

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPluginMediaChannels(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	var pixels bytes.Buffer
	if err := png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer fixture-access" {
			t.Error("request lacked the captured credential")
			w.WriteHeader(401)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/responses":
			var req struct {
				Model  string
				Stream bool
				Tools  []struct{ Type string }
				Choice struct{ Type string } `json:"tool_choice"`
				Input  []struct {
					Role    string
					Content []struct{ Type, Text string }
				}
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "captured" || !req.Stream || req.Choice.Type != "image_generation" ||
				len(req.Tools) != 1 || req.Tools[0].Type != "image_generation" || len(req.Input) != 1 || req.Input[0].Role != "user" ||
				len(req.Input[0].Content) != 1 || req.Input[0].Content[0].Type != "input_text" || req.Input[0].Content[0].Text != "fixture" {
				t.Error("incorrect hosted image request")
				w.WriteHeader(400)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, `event: response.output_item.done
data: {"type":"response.output_item.done","item":{"type":"image_generation_call","status":"completed","result":"%s"}}

event: response.completed
data: {"type":"response.completed","response":{"status":"completed"}}

`, base64.StdEncoding.EncodeToString(pixels.Bytes()))
		case "POST /v1/images/generations":
			fmt.Fprintf(w, `{"data":[{"b64_json":"%s"}]}`, base64.StdEncoding.EncodeToString(pixels.Bytes()))
		case "POST /v1/videos":
			fmt.Fprint(w, `{"id":"job","status":"completed"}`)
		case "GET /v1/videos/job/content":
			fmt.Fprint(w, "0000ftyp0000")
		case "POST /v1/audio/speech":
			w.Header().Set("Content-Type", "audio/mpeg")
			fmt.Fprint(w, "ID3 fixture audio")
		default:
			t.Error("unexpected media route")
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	_, binding, _ := pluginFixture(t, "", nil)
	p := &binding.Provider
	p.Endpoint = server.URL + "/v1"
	p.Authentication = protocol.AuthenticationPlugin
	selection := *p.Binding
	selection.Auth = &protocol.PluginModelAuthBinding{Flow: "member"}
	capabilities := &selection.Adapter.Capabilities
	capabilities.Images, capabilities.Videos, capabilities.Speech = true, true, true
	m := protocol.DefaultConversationModel()
	m.ID = binding.Config.Model
	m.Generates = []protocol.MediaGeneration{protocol.MediaGenerationImage, protocol.MediaGenerationVideo, protocol.MediaGenerationSpeech}
	p.Models = []protocol.ConversationModel{m}
	credential := protocol.RuntimeCredential{
		Authentication: p.Authentication, Provider: &p.ID, Endpoint: p.Endpoint, Flow: selection.Auth.Flow, Package: selection.Package,
		Access: protocol.NewSecret("fixture-access"), Headers: map[string]protocol.Secret{"Authorization": protocol.NewSecret("Bearer fixture-access")},
	}
	var err error
	binding.Secret, err = providers.RuntimeAccountSecret(credential)
	if err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[protocol.MediaKind]MediaChannel{protocol.MediaKindImage: MediaImages, protocol.MediaKindVideo: MediaVideos, protocol.MediaKindSpeech: MediaSpeech} {
		if got, ok := MediaChannelFor(kind, *p, m); !ok || got != want {
			t.Fatalf("missing %s route", kind)
		}
	}
	if got, err := GenerateImage(t.Context(), binding, MediaImages, "image"); err != nil || !bytes.Equal(got.Data, pixels.Bytes()) {
		t.Fatalf("plugin image failed: %v", err)
	}
	if got, err := GenerateVideo(t.Context(), binding, "video", time.Millisecond); err != nil || got.MediaType != "video/mp4" {
		t.Fatalf("plugin video failed: %v", err)
	}
	if got, err := SynthesizeSpeech(t.Context(), binding, "speak", "alloy"); err != nil || got.MediaType != "audio/mpeg" {
		t.Fatalf("plugin speech failed: %v", err)
	}
	if _, _, err := PostAI(t.Context(), binding, "/images/generations", "application/json", []byte("{}")); err == nil {
		t.Fatal("media permission opened arbitrary POST requests")
	}
	if _, err := GenerateImage(t.Context(), binding, MediaImageTool, "fixture"); err == nil {
		t.Fatal("media permission opened Responses")
	}
	refuse := func(b Binding) {
		t.Helper()
		if _, err := GenerateImage(t.Context(), b, MediaImages, "fixture"); err == nil || strings.Contains(err.Error(), "fixture-access") {
			t.Fatal("plugin image call was not safely refused")
		}
	}
	capabilities.Images = false
	refuse(binding)
	capabilities.Images = true
	p.Models[0].Generates = nil
	refuse(binding)
	p.Models[0] = m
	p.Models[0].Locked = true
	refuse(binding)
	p.Models[0] = m
	for _, change := range []func(*protocol.RuntimeCredential){
		func(c *protocol.RuntimeCredential) { c.Endpoint += "/unrelated" },
		func(c *protocol.RuntimeCredential) { c.Flow = "other" },
		func(c *protocol.RuntimeCredential) { c.Package = &protocol.PluginReference{Name: "other"} },
		func(c *protocol.RuntimeCredential) { c.ExpiresAtMs = new(uint64(1)) },
	} {
		other := credential
		change(&other)
		b := binding
		b.Secret, err = providers.RuntimeAccountSecret(other)
		if err != nil {
			t.Fatal(err)
		}
		refuse(b)
	}
	var declaration protocol.PluginModelAuthDeclaration
	if err := json.Unmarshal([]byte(`{"id":"member","display":{"label":"Member"},"flow":{"kind":"pkce","authorize":"https://example.test/oauth/authorize","redirect":"loopback","token":{"url":"https://example.test/oauth/token","method":"POST"}},"inject":[{"header":"Authorization","template":"Bearer {access}"}]}`), &declaration); err != nil {
		t.Fatal(err)
	}
	grant := providers.AccountGrant{Kind: protocol.AuthenticationPlugin, Record: &providers.AccountRecord{
		Target: providers.AccountTarget{
			Provider: p.ID, Package: *selection.Package, Endpoint: p.Endpoint, Flow: selection.Auth.Flow,
			Origin:      protocol.ConversationConsentOrigin{Kind: "imported", Data: protocol.DefaultConversationConsentOriginImportedPayload()},
			Declaration: declaration,
		},
	}}
	grant.Record.Issued.Access, grant.Record.Issued.Refresh = "fixture-access", new("private-renewal")
	localBinding := func() Binding {
		t.Helper()
		encoded, err := json.Marshal(grant)
		if err != nil {
			t.Fatal(err)
		}
		b := binding
		b.Secret = new(protocol.NewSecret(string(encoded)))
		return b
	}
	if _, err := GenerateImage(t.Context(), localBinding(), MediaImages, "image"); err != nil {
		t.Fatalf("plugin image with local grant failed: %v", err)
	}
	p.Models[0].Generates = []protocol.MediaGeneration{protocol.MediaGenerationImageTool}
	if _, ok := MediaChannelFor(protocol.MediaKindImage, *p, p.Models[0]); ok {
		t.Fatal("undeclared hosted image transport")
	}
	capabilities.ImageTool = true
	capabilities.Images = false
	refuse(localBinding())
	for _, b := range []Binding{binding, localBinding()} {
		if got, err := GenerateImage(t.Context(), b, MediaImageTool, "fixture"); err != nil || !bytes.Equal(got.Data, pixels.Bytes()) {
			t.Fatalf("hosted generation failed: %v", err)
		}
	}
	p.Models[0] = m
	capabilities.Images = true
	grant.Record.Issued.ExpiresAtMs = new(uint64(1))
	refuse(localBinding())
	selection.Package = nil
	refuse(binding)
	if n := calls.Load(); n != 7 {
		t.Fatalf("expected seven authorized requests, got %d", n)
	}
}
