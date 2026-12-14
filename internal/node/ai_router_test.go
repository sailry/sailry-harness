package node

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/localmodels/pageimage"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const aiFixtureKey = "fixture-inference-private-key"

func aiFixture(t *testing.T, node *Node, api protocol.ConversationModelApi, url string) (context.Context, protocol.ProviderID) {
	t.Helper()
	var user protocol.User
	if err := node.profile.Store.Node.Read(t.Context(), func(db *sql.Conn) error {
		var err error
		user, err = store.LocalUser(t.Context(), db)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	p := protocol.DefaultConversationProvider()
	p.ID, p.Name, p.Api, p.Endpoint, p.Enabled = protocol.NewProviderID(), "AI fixture", api, url, true
	p.Authentication, p.DefaultModel = protocol.AuthenticationApiKey, "chat"
	m := protocol.DefaultConversationModel()
	m.ID, m.Context, m.Output, m.CustomCapabilities = "chat", 32000, 8000, true
	p.Models = []protocol.ConversationModel{m}
	secret := protocol.NewSecret(aiFixtureKey)
	commandFixture(t, node, protocol.Command{Kind: "save_provider", Data: protocol.CommandSaveProviderPayload{Provider: p, Secret: &secret}})
	return store.WithUser(t.Context(), user), p.ID
}

func saveAIProfile(t *testing.T, n *Node, ctx context.Context, settings protocol.AISettings) protocol.AISettings {
	t.Helper()
	var saved protocol.AISettings
	if err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		saved, err = store.SaveAISettings(ctx, db, settings)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return saved
}

func aiTestAssembly(extra ...moduleapi.Module) moduleapi.Assembly {
	features := moduleapi.AIProviderModule("test-ai", protocol.AIOCR, protocol.AITranscription, protocol.AISpeech, protocol.AIVision, protocol.AIImage, protocol.AIVideo, protocol.AIEmbedding, protocol.AIRerank, protocol.AIDecision)
	return moduleapi.Assembly{Modules: append([]moduleapi.Module{features}, extra...)}
}

func TestAIRouterCompatible(t *testing.T) {
	var posts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+aiFixtureKey || r.Method != "POST" {
			t.Error("missing host authorization")
		}
		if r.URL.Path == "/v1/audio/transcriptions" {
			file, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				return
			}
			defer file.Close()
			audio, _ := io.ReadAll(file)
			if string(audio) != "fixture audio" || r.FormValue("model") != "org/asr" {
				t.Error("invalid transcription multipart request")
			}
			fmt.Fprint(w, `{"text":"hello"}`)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var body struct{ Model, Voice string }
		if json.Unmarshal(raw, &body) != nil || !strings.HasPrefix(body.Model, "org/") {
			t.Error("invalid model")
		}
		switch r.URL.Path {
		case "/v1/chat/completions":
			if body.Model == "org/decision" {
				if !bytes.Contains(raw, []byte("probabilities")) {
					t.Error("missing decision schema")
				}
				fmt.Fprint(w, `{"choices":[{"message":{"content":"{\"probabilities\":{\"q\":[0.25,0.75]}}"}}],"usage":{"prompt_tokens":17,"completion_tokens":5}}`)
			} else {
				if !bytes.Contains(raw, []byte("data:image/png;base64,")) {
					t.Error("missing image")
				}
				fmt.Fprint(w, `{"choices":[{"message":{"content":"Read this"}}]}`)
			}
		case "/v1/audio/speech":
			if body.Voice != "org/speech:alex" {
				t.Errorf("voice %q", body.Voice)
			}
			w.Header().Set("Content-Type", "audio/mpeg")
			fmt.Fprint(w, "ID3fixture")
		case "/v1/embeddings":
			fmt.Fprint(w, `{"data":[{"index":1,"embedding":[0,1]},{"index":0,"embedding":[1,0]}]}`)
		case "/v1/rerank":
			fmt.Fprint(w, `{"results":[{"index":1,"relevance_score":0.9},{"index":0,"relevance_score":0.2}]}`)
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
		}
	}))
	defer server.Close()
	n := serviceTestNode(t, aiTestAssembly())
	ctx, id := aiFixture(t, n, protocol.ConversationModelApiChatCompletions, server.URL+"/v1")
	s := protocol.DefaultAISettings()
	for k, m := range map[protocol.AICapability]string{protocol.AIOCR: "ocr", protocol.AISpeech: "speech", protocol.AITranscription: "asr", protocol.AIEmbedding: "vectors", protocol.AIRerank: "ranking", protocol.AIDecision: "decision"} {
		s.Bindings[k] = protocol.AIBinding{Provider: id, Model: "org/" + m, Adapter: "siliconflow"}
	}
	s.Drivers = n.aiDrivers(n.aiCapabilities())
	s = saveAIProfile(t, n, ctx, s)
	if len(s.Drivers) != 0 || s.Revision != 1 || s.Bindings[protocol.AIOCR].ProviderRevision == 0 {
		t.Fatal("unsanitized AI settings")
	}
	call := func(r protocol.AIRequest) protocol.AIResult {
		t.Helper()
		r.ExpectedRevision = &s.Revision
		out, err := n.runAI(ctx, r, false)
		if err != nil {
			t.Fatalf("%s call failed: %v", r.Capability, err)
		}
		return out
	}
	audio := protocol.AIRequest{Capability: protocol.AITranscription, MIME: "audio/wav", Data: []byte("fixture audio")}
	if got := call(audio); got.Text != "hello" || got.Model != "org/asr" {
		t.Fatal(got)
	}
	if got := call(protocol.AIRequest{Capability: protocol.AIOCR, MIME: "image/png", Data: []byte{8}}); got.Text != "Read this" {
		t.Fatal(got)
	}
	if got := call(protocol.AIRequest{Capability: protocol.AISpeech, Text: "hi"}); got.MIME != "audio/mpeg" || string(got.Data) != "ID3fixture" {
		t.Fatal(got)
	}
	texts := []string{"first", "second"}
	if got := call(protocol.AIRequest{Capability: protocol.AIEmbedding, Texts: texts}); !slices.Equal(got.Vectors[0], []float32{1, 0}) {
		t.Fatal(got)
	}
	if got := call(protocol.AIRequest{Capability: protocol.AIRerank, Texts: texts, Text: "second"}); !slices.Equal(got.Scores, []float64{0.2, 0.9}) {
		t.Fatal(got)
	}
	decision := protocol.DecisionRequest{State: "ready", Questions: map[string]protocol.DecisionQuestion{"q": {Kind: "noul", Data: protocol.DecisionQuestionNoulPayload{Instructions: "ready?"}}}}
	if got := call(protocol.AIRequest{Capability: protocol.AIDecision, Decision: &decision}); got.Decision.Answers["q"].Data.(protocol.DecisionAnswerNoulPayload).Noul != 0.75 || got.Decision.Usage.InputTokens != 17 {
		t.Fatal(got)
	}
	if _, err := n.runAI(ctx, audio, true); err == nil {
		t.Fatal("background disclosure without consent")
	}
	if _, err := n.runAI(t.Context(), audio, false); err == nil {
		t.Fatal("anonymous disclosure")
	}
	rev := s.Revision
	audio.ExpectedRevision = &rev
	asr := s.Bindings[audio.Capability]
	asr.AllowBackground = true
	s.Bindings[audio.Capability] = asr
	s = saveAIProfile(t, n, ctx, s)
	if _, err := n.runAI(ctx, audio, true); err == nil {
		t.Fatal("stale recording admitted")
	}
	if posts.Load() != 6 {
		t.Fatalf("unexpected requests %d", posts.Load())
	}
	audio.ExpectedRevision = &s.Revision
	if _, err := n.runAI(ctx, audio, true); err != nil {
		t.Fatal(err)
	}
	if err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		other, err := store.CreateUser(ctx, db, "other")
		if err != nil {
			return err
		}
		actor := store.WithUser(ctx, other)
		own, err := store.ReadAISettings(actor, db)
		if err != nil || len(own.Bindings) != 0 {
			return errors.New("settings leaked")
		}
		if store.ValidateAIBinding(actor, db, audio.Capability, asr) == nil {
			return errors.New("foreign provider exposed")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAIRequestDimensions(t *testing.T) {
	for _, r := range []protocol.AIRequest{
		{Capability: protocol.AIEmbedding, Texts: []string{"text"}, Dimension: -1},
		{Capability: protocol.AIEmbedding, Texts: []string{"text"}, Dimension: 65536},
		{Capability: protocol.AISpeech, Text: "text", Dimension: 256},
	} {
		if validateAIRequest(r) == nil {
			t.Errorf("accepted invalid dimension for %s: %d", r.Capability, r.Dimension)
		}
	}
}

func TestAIRouterGemini(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != aiFixtureKey || r.Header.Get("Authorization") != "" {
			t.Error("incorrect Gemini credential")
		}
		raw, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/v1beta/models/voice:generateContent":
			if !bytes.Contains(raw, []byte("voiceName")) {
				t.Error("missing native voice setting")
			}
			fmt.Fprint(w, `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"audio/L16;codec=pcm;rate=24000","data":"AQACAAMA"}}]}}]}`)
		case "/v1beta/models/visual:generateContent":
			if !bytes.Contains(raw, []byte("inlineData")) || !(bytes.Contains(raw, []byte("audio/wav")) || bytes.Contains(raw, []byte("image/jpeg"))) {
				t.Error("invalid native media input")
			}
			fmt.Fprint(w, `{"candidates":[{"content":{"parts":[{"thought":true,"text":"private"},{"text":"test"},{"text":" text"}]}}]}`)
		case "/v1beta/models/vector:batchEmbedContents":
			if !bytes.Contains(raw, []byte("RETRIEVAL_QUERY")) || !bytes.Contains(raw, []byte("outputDimensionality")) {
				t.Error("missing retrieval intent")
			}
			fmt.Fprint(w, `{"embeddings":[{"values":[0.5,0.5]}]}`)
		default:
			t.Errorf("unexpected Gemini path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	n := serviceTestNode(t, aiTestAssembly())
	ctx, id := aiFixture(t, n, protocol.ConversationModelApiGemini, server.URL+"/v1beta")
	saveAIProfile(t, n, ctx, protocol.AISettings{Bindings: map[protocol.AICapability]protocol.AIBinding{
		protocol.AITranscription: {Provider: id, Model: "visual"}, protocol.AIOCR: {Provider: id, Model: "visual"},
		protocol.AISpeech: {Provider: id, Model: "voice"}, protocol.AIEmbedding: {Provider: id, Model: "vector"},
	}})
	for _, r := range []protocol.AIRequest{{Capability: protocol.AITranscription, MIME: "audio/wav", Data: []byte("mock")}, {Capability: protocol.AIOCR, MIME: "image/jpeg", Data: []byte("mock")}} {
		out, err := n.runAI(ctx, r, false)
		if err != nil || out.Text != "test text" {
			t.Fatalf("invalid Gemini response %+v %v", out, err)
		}
	}
	out, err := n.runAI(ctx, protocol.AIRequest{Capability: protocol.AISpeech, Text: "mock"}, false)
	if err != nil || out.MIME != "audio/wav" || len(out.Data) != 50 || string(out.Data[:4]) != "RIFF" {
		t.Fatalf("invalid Gemini audio %+v %v", out, err)
	}
	out, err = n.runAI(ctx, protocol.AIRequest{Capability: protocol.AIEmbedding, Texts: []string{"mock"}, Query: true, Dimension: 2}, false)
	if err != nil || len(out.Vectors) != 1 || len(out.Vectors[0]) != 2 {
		t.Fatalf("invalid Gemini vectors %+v %v", out, err)
	}
}

type aiAdapterFixture struct {
	serviceTestModule
	path    string
	prepare func()
}

const aiFixtureKind protocol.AICapability = "acme.extract"

func (a *aiAdapterFixture) AIManifest() protocol.AIDriver {
	return protocol.AIDriver{ID: "ignored", Label: "Fixture", Capabilities: []protocol.AICapability{protocol.AIVision, protocol.AIImage, protocol.AIVideo, aiFixtureKind},
		Schema: json.RawMessage(`{"type":"object","required":["language"],"properties":{"language":{"enum":["en","zh"]}},"additionalProperties":false}`)}
}

func (a *aiAdapterFixture) PrepareAI(_ context.Context, b protocol.AIBinding, r protocol.AIRequest) (moduleapi.AIHTTPInput, error) {
	if a.prepare != nil {
		a.prepare()
	}
	return aiJSON(a.path, map[string]any{"model": b.Model, "action": r.Capability, "input": r.Input, "job": r.Job})
}
func (a *aiAdapterFixture) DecodeAI(_ context.Context, _ protocol.AIBinding, _ protocol.AIRequest, resp moduleapi.AIHTTPOutput) (protocol.AIResult, error) {
	var result protocol.AIResult
	err := json.Unmarshal(resp.Body, &result)
	return result, err
}

func TestAIRouterModule(t *testing.T) {
	adapter := &aiAdapterFixture{serviceTestModule: "acme/adapter", path: "/process"}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+aiFixtureKey {
			t.Error("module POST not authorized")
		}
		if r.URL.Path == "/v1/echo" {
			fmt.Fprintf(w, `{"text":%q}`, aiFixtureKey)
			return
		}
		if r.URL.Path == "/v1/redirect" {
			http.Redirect(w, r, "/should-never-run", http.StatusTemporaryRedirect)
			return
		}
		if r.URL.Path != "/v1/process" {
			t.Errorf("unexpected module URL %s", r.URL.Path)
			return
		}
		var request struct {
			Action protocol.AICapability
			Job    string
			Input  json.RawMessage
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil {
			t.Error("invalid module payload")
		}
		switch request.Action {
		case protocol.AIVision:
			fmt.Fprint(w, `{"text":"seen"}`)
		case protocol.AIImage:
			fmt.Fprint(w, `{"mime":"image/png","data":"AQID"}`)
		case protocol.AIVideo:
			if request.Job == "" {
				fmt.Fprint(w, `{"job":"movie-1"}`)
			} else {
				fmt.Fprint(w, `{"mime":"video/mp4","data":"AQID"}`)
			}
		case aiFixtureKind:
			if string(request.Input) != `{"prompt":"extract"}` {
				t.Error("custom input changed")
			}
			fmt.Fprint(w, `{"output":{"ok":true}}`)
		}
	}))
	defer server.Close()
	spec := protocol.AICapabilitySpec{ID: aiFixtureKind, Label: "Extract", Input: json.RawMessage(`{"type":"object","required":["prompt"],"properties":{"prompt":{"type":"string"}}}`), Output: json.RawMessage(`{"type":"object","required":["ok"],"properties":{"ok":{"type":"boolean"}}}`)}
	n := serviceTestNode(t, aiTestAssembly(moduleapi.AIExtension("features", spec), adapter))
	ctx, id := aiFixture(t, n, protocol.ConversationModelApiChatCompletions, server.URL)
	descriptor := commandFixture(t, n, protocol.Command{Kind: "read_ai_settings"}).Data.(protocol.AISettings)
	if len(descriptor.Specs) != 1 || descriptor.Specs[0].Label != "Extract" || descriptor.Specs[0].ID != aiFixtureKind {
		t.Fatal("extension schema missing from settings")
	}
	drivers := descriptor.Drivers
	if len(drivers) != 3 || drivers[2].ID != "module:acme/adapter" || !slices.Contains(drivers[2].Capabilities, aiFixtureKind) {
		t.Fatal("adapter not advertised")
	}
	b := protocol.AIBinding{Provider: id, Adapter: drivers[2].ID, Model: "custom", Options: `{"language":"zh"}`}
	if n.validateAIAdapter(protocol.AIOCR, b) == nil {
		t.Fatal("unsupported capability admitted")
	}
	opts := b
	for _, raw := range []string{`{}`, `{"language":"de"}`, `{"language":"zh","allow_background":true}`} {
		opts.Options = raw
		if n.validateAIAdapter(aiFixtureKind, opts) == nil {
			t.Fatalf("accepted invalid options %s", raw)
		}
	}
	s := protocol.DefaultAISettings()
	for _, k := range drivers[2].Capabilities {
		s.Bindings[k] = b
	}
	s = saveAIProfile(t, n, ctx, s)
	call := func(r protocol.AIRequest) protocol.AIResult {
		t.Helper()
		out, err := n.runAI(ctx, r, false)
		if err != nil {
			t.Fatalf("%s failed: %v", r.Capability, err)
		}
		return out
	}
	vision := protocol.AIRequest{Capability: protocol.AIVision, MIME: "image/png", Data: []byte("image"), Text: "Describe"}
	if call(vision).Text != "seen" {
		t.Fatal("vision failed")
	}
	if len(call(protocol.AIRequest{Capability: protocol.AIImage, Text: "Draw"}).Data) != 3 {
		t.Fatal("image failed")
	}
	n.mediaPoll = time.Millisecond
	video, err := n.generateWithDriver(ctx, protocol.AIRequest{Capability: protocol.AIVideo, Text: "Movie", ExpectedRevision: &s.Revision})
	if err != nil || video.Job != "movie-1" || video.MediaType != "video/mp4" || len(video.Data) != 3 {
		t.Fatalf("video polling failed: %v", err)
	}
	if _, err := n.runAI(ctx, protocol.AIRequest{Capability: aiFixtureKind, Input: json.RawMessage(`{"prompt":true}`)}, false); err == nil {
		t.Fatal("invalid extension input sent")
	}
	if validateAIPayload(spec.Output, json.RawMessage(`{"ok":1}`)) || validateAIPayload(json.RawMessage(`{"$ref":"https://invalid.invalid/schema"}`), json.RawMessage(`{}`)) {
		t.Fatal("invalid extension output or external schema accepted")
	}
	request := &protocol.AIRequest{Capability: aiFixtureKind, Input: json.RawMessage(`{"prompt":"extract"}`)}
	if string(commandFixture(t, n, protocol.Command{Kind: "run_ai", Data: request}).Data.(protocol.AIResult).Output) != `{"ok":true}` {
		t.Fatal("custom response failed")
	}
	for _, path := range []string{"/echo", "/redirect", "https://outside.invalid", "//outside.invalid", "/../other", "/%2fother", "/process?key=bad"} {
		adapter.path = path
		if _, err := n.runAI(ctx, vision, false); err == nil || strings.Contains(err.Error(), aiFixtureKey) {
			t.Fatal("unsafe adapter request or response")
		}
	}
	adapter.path = "/process"
	adapter.prepare = func() { saveAIProfile(t, n, ctx, s) }
	if _, err := n.runAI(ctx, vision, false); err == nil {
		t.Fatal("stale in-flight binding")
	}
	if calls.Load() != 7 {
		t.Fatalf("unexpected HTTP calls %d", calls.Load())
	}
}

func TestAIRouterCommands(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			if bytes.Contains(body, []byte("image/png")) {
				fmt.Fprint(w, `{"choices":[{"message":{"content":"fixture OCR"}}]}`)
			} else {
				fmt.Fprint(w, `{"choices":[{"message":{"content":"{\"probabilities\":{\"check\":[0.9,0.1]}}"}}]}`)
			}
		case "/v1/audio/transcriptions":
			file, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				return
			}
			defer file.Close()
			raw, _ := io.ReadAll(file)
			if !bytes.HasPrefix(raw, []byte("RIFF")) {
				t.Error("missing WAV header")
			}
			fmt.Fprint(w, `{"text":"voice note"}`)
		case "/v1/audio/speech":
			w.Header().Set("Content-Type", "audio/mpeg")
			fmt.Fprint(w, "ID3audio")
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	n := serviceTestNode(t, aiTestAssembly())
	ctx, id := aiFixture(t, n, protocol.ConversationModelApiChatCompletions, server.URL+"/v1")
	read := func() protocol.AISettings {
		return commandFixture(t, n, protocol.Command{Kind: "read_ai_settings"}).Data.(protocol.AISettings)
	}
	start := read()
	if len(start.Drivers) == 0 || len(start.Bindings) != 0 {
		t.Fatal("unexpected initial route list")
	}
	s := protocol.DefaultAISettings()
	for _, k := range []protocol.AICapability{protocol.AIOCR, protocol.AITranscription, protocol.AIDecision, protocol.AISpeech} {
		s.Bindings[k] = protocol.AIBinding{Provider: id, Model: "fixture-" + string(k)}
	}
	commandFixture(t, n, protocol.Command{Kind: "save_ai_settings", Data: &s})
	current := read()
	if current.Revision != 1 || len(current.Bindings) != 4 {
		t.Fatal("bindings not persisted")
	}
	if raw, _ := json.Marshal(current); bytes.Contains(raw, []byte(aiFixtureKey)) {
		t.Fatal("credential in settings")
	}
	speak := protocol.Command{Kind: "run_ai", Data: &protocol.AIRequest{Capability: protocol.AISpeech, Text: "offline", ExpectedRevision: &current.Revision}}
	if got := commandFixture(t, n, speak).Data.(protocol.AIResult); string(got.Data) != "ID3audio" {
		t.Fatal("speech output lost")
	}
	decision := protocol.DecisionRequest{State: "fixture", Questions: map[string]protocol.DecisionQuestion{"check": {Kind: "noul", Data: protocol.DecisionQuestionNoulPayload{Instructions: "ready?"}}}}
	if got := commandFixture(t, n, protocol.Command{Kind: "decide", Data: &decision}).Data.(protocol.DecisionResponse); got.Answers["check"].Data.(protocol.DecisionAnswerNoulPayload).Noul != 0.1 {
		t.Fatal("decision lost")
	}
	host := n.moduleHostByID("test-ai")
	if _, text, err := host.Transcribe(ctx, []float32{0.1, 0.5}); err != nil || text != "voice note" {
		t.Fatalf("transcription failed: %v", err)
	}
	reader, err := n.resolveOCR(ctx, moduleapi.OCRRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if text, err := reader.read(ctx, moduleapi.OCRRequest{}, &pageimage.RGB{W: 1, H: 1, Pix: []byte{1, 2, 3}}); err != nil || text != "fixture OCR" {
		t.Fatalf("OCR failed: %v", err)
	}
	if _, err := n.resolveOCR(ctx, moduleapi.OCRRequest{Background: true}); err == nil {
		t.Fatal("background OCR enabled implicitly")
	}
	var provider protocol.ConversationProvider
	if err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		list, _, err := store.ReadProviderSnapshot(ctx, db, n.ID())
		for _, entry := range list {
			if entry.ID == id {
				provider = entry
			}
		}
		return err
	}); err != nil || provider.ID != id || len(provider.Models) != 1 {
		t.Fatal("provider catalog changed")
	}
	provider.Name = "Changed"
	commandFixture(t, n, protocol.Command{Kind: "save_provider", Data: protocol.CommandSaveProviderPayload{Provider: provider, ExpectedRevision: provider.Revision}})
	result := dispatchFixture(t, n, n.ID(), protocol.NewRequest(n.ID(), speak))
	if result.Fault == nil || result.Fault.Code != protocol.ErrorCodeRevisionConflict {
		t.Fatalf("changed provider used: %+v", result.Fault)
	}
	if calls.Load() != 4 {
		t.Fatalf("unexpected external calls %d", calls.Load())
	}
}

func TestAIRouterInactive(t *testing.T) {
	// A driver is not permission to use a capability. Persisted settings
	// can outlive a removed feature or a switch to a different assembly.
	a := &aiAdapterFixture{serviceTestModule: "acme/adapter", path: "/process"}
	n := serviceTestNode(t, moduleapi.Assembly{Modules: []moduleapi.Module{a}})
	calls := atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer server.Close()
	ctx, id := aiFixture(t, n, protocol.ConversationModelApiChatCompletions, server.URL)
	settings := protocol.DefaultAISettings()
	settings.Bindings[aiFixtureKind] = protocol.AIBinding{Provider: id, Model: "acme", Adapter: "module:" + a.ID(), Options: `{"language":"en"}`}
	saveAIProfile(t, n, ctx, settings)
	if _, found, err := n.aiBinding(ctx, aiFixtureKind); err != nil || found || len(n.aiDrivers(n.aiCapabilities())) != 0 {
		t.Fatal("unregistered capability exposed")
	}
	if _, err := n.runAI(ctx, protocol.AIRequest{Capability: aiFixtureKind, Input: json.RawMessage(`{}`)}, false); err == nil || calls.Load() != 0 {
		t.Fatal("unregistered capability disclosed input")
	}
}

func TestAIRouterInvalidResponses(t *testing.T) {
	const dim = 2
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		switch r.URL.Path {
		case "/v1/embeddings":
			fmt.Fprint(w, `{"data":[{"index":0,"embedding":[0,1]},{"index":0,"embedding":[1,0]}]}`)
		case "/v1/rerank":
			fmt.Fprint(w, `{"results":[{"index":0,"relevance_score":0.2}]}`)
		case "/v1/audio/speech":
			w.Header().Set("Content-Type", "application/octet-stream")
			fmt.Fprint(w, "<html>Bad gateway</html>")
		case "/v1/chat/completions":
			fmt.Fprint(w, `{"choices":[{"message":{"content":"{\"probabilities\":{\"q\":[0.3,0.8]}}"}}]}`)
		}
	}))
	defer server.Close()
	n := serviceTestNode(t, aiTestAssembly())
	ctx, id := aiFixture(t, n, protocol.ConversationModelApiChatCompletions, server.URL)
	b := protocol.AIBinding{Provider: id, Model: "mock"}
	saveAIProfile(t, n, ctx, protocol.AISettings{Bindings: map[protocol.AICapability]protocol.AIBinding{
		protocol.AIEmbedding: {Provider: id, Model: "mock", Dimension: dim}, protocol.AIRerank: b, protocol.AISpeech: b, protocol.AIDecision: b,
	}})
	decision := protocol.DecisionRequest{State: "mock", Questions: map[string]protocol.DecisionQuestion{"q": {Kind: "noul", Data: protocol.DecisionQuestionNoulPayload{Instructions: "ready?"}}}}
	for _, request := range []protocol.AIRequest{
		{Capability: protocol.AIEmbedding, Texts: []string{"one", "two"}},
		{Capability: protocol.AIRerank, Text: "query", Texts: []string{"one", "two"}},
		{Capability: protocol.AISpeech, Text: "test"},
		{Capability: protocol.AIDecision, Decision: &decision},
	} {
		if _, err := n.runAI(ctx, request, false); err == nil {
			t.Errorf("invalid response for %s accepted", request.Capability)
		}
	}
	if count.Load() != 4 {
		t.Fatalf("requests = %d, want four", count.Load())
	}
}
