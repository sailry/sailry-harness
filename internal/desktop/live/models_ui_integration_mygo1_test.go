//go:build integration && mygo1

package live

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	desktop "github.com/sailry/sailry-harness/internal/desktop/testassembly"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/localmodels"
	"github.com/sailry/sailry-harness/internal/node"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// The desktop acceptance drives the headless App over a real Node with
// the pinned native runtimes and the real model files. A loopback TLS server
// stands in for Hugging Face and ModelScope and serves the real files.
//
//	SAILRY_ONNXRUNTIME_DIR      pinned ONNX Runtime and sherpa-onnx libraries
//	SAILRY_CAPTURE_DIR          pinned capture library
//	SAILRY_DECISION_RUNTIME     packaged llama.cpp runtime with llama-runtime.json
//	SAILRY_EMBEDDING_MODEL_DIR  granite-multi: config.json, tokenizer.json, model.onnx
//	SAILRY_OCR_MODEL_DIR        PP-OCRv6 tiny files under their asset names
//	SAILRY_DECISION_JULIA       pinned Julia decision model
//	SAILRY_SPEECH_MODEL_DIR     model.int8.onnx, tokens.txt and test_wavs/en.wav
//
// The runtimes are copied beside the test binary, the only place the
// production code loads them from, so the Node runs the capabilities of the
// build unchanged.

const (
	// modelsUIWait bounds every wait that does not move or load a real model.
	modelsUIWait = 15 * time.Second
	// modelsUIInstallWait bounds an installation: it transfers, hashes and
	// loads up to 415 MB of real model files into a native runtime.
	modelsUIInstallWait = 180 * time.Second

	modelsUIJuliaRepository = "ggml-org/Julia-1-GGUF"
	modelsUIJuliaRevision   = "1e6b48a6983d7467f8eedc2cb0d21267b5fc052d"
	// modelsUIScopeRepository is what the fixture's ModelScope search finds.
	modelsUIScopeRepository = "sailry-fixture/Julia-1-GGUF"

	modelsUISpeechRepository = "csukuangfj/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17"
	modelsUISpeechRevision   = "2365baeacb507f821a0c8120fcee3d484dba7a07"
	modelsUITranscript       = "The tribal chieftain called for the boy and presented him with 50 pieces of code."
)

func modelsUIEnvironment(t *testing.T, name string) string {
	t.Helper()
	value := os.Getenv(name)
	if value == "" {
		t.Fatalf("%s must be set", name)
	}
	return value
}

type modelsUIHubFile struct {
	local string
	size  int64
}

type modelsUIHubRepository struct {
	commit, license, path, local, sha256 string
}

type modelsUIHubRequest struct {
	host, key, ranged string
}

// modelsUIHub is a loopback stand-in for both model hubs.
type modelsUIHub struct {
	t      *testing.T
	server *httptest.Server
	done   chan struct{}
	// stalled receives the key of a response that stopped part way.
	stalled chan string

	mu           sync.Mutex
	files        map[string]modelsUIHubFile
	repositories map[string]modelsUIHubRepository
	stalls       map[string]int64
	requests     []modelsUIHubRequest
}

func modelsUIHubKey(source protocol.ModelsSource, path string) string {
	return fmt.Sprintf("%s/%s/%s/%s", source.Hub, source.Repository, source.Revision, path)
}

func newModelsUIHub(t *testing.T) *modelsUIHub {
	t.Helper()
	hub := &modelsUIHub{
		t: t, done: make(chan struct{}), stalled: make(chan string, 16),
		files: map[string]modelsUIHubFile{}, repositories: map[string]modelsUIHubRepository{}, stalls: map[string]int64{},
	}
	hub.server = httptest.NewTLSServer(http.HandlerFunc(hub.serve))
	t.Cleanup(func() {
		close(hub.done)
		hub.server.Close()
	})
	return hub
}

// RoundTrip sends a request for any host to the loopback server.
func (hub *modelsUIHub) RoundTrip(request *http.Request) (*http.Response, error) {
	redirected := request.Clone(request.Context())
	redirected.Header.Set("X-Hub-Host", request.URL.Host)
	redirected.URL.Host = hub.server.Listener.Addr().String()
	redirected.Host = ""
	return hub.server.Client().Transport.RoundTrip(redirected)
}

func (hub *modelsUIHub) add(key, local string) {
	hub.t.Helper()
	info, err := os.Stat(local)
	if err != nil {
		hub.t.Fatal(err)
	}
	hub.mu.Lock()
	hub.files[key] = modelsUIHubFile{local: local, size: info.Size()}
	hub.mu.Unlock()
}

// definition serves the assets of a pinned definition from a directory that
// holds them under their asset names.
func (hub *modelsUIHub) definition(definition protocol.ModelsDefinition, directory string) {
	hub.t.Helper()
	for _, asset := range definition.Assets {
		hub.add(modelsUIHubKey(asset.Source, asset.Path), filepath.Join(directory, asset.Name))
	}
}

// stall stops the first unranged response for key after bytes; zero lets
// the file through again.
func (hub *modelsUIHub) stall(key string, bytes int64) {
	hub.mu.Lock()
	if bytes > 0 {
		hub.stalls[key] = bytes
	} else {
		delete(hub.stalls, key)
	}
	hub.mu.Unlock()
}

// seen returns the recorded requests for one key.
func (hub *modelsUIHub) seen(key string) []modelsUIHubRequest {
	hub.mu.Lock()
	defer hub.mu.Unlock()
	var found []modelsUIHubRequest
	for _, request := range hub.requests {
		if request.key == key {
			found = append(found, request)
		}
	}
	return found
}

func (hub *modelsUIHub) record(request *http.Request, key string) {
	hub.requests = append(hub.requests, modelsUIHubRequest{host: request.Header.Get("X-Hub-Host"), key: key, ranged: request.Header.Get("Range")})
}

func (hub *modelsUIHub) serve(writer http.ResponseWriter, request *http.Request) {
	path := request.URL.Path
	switch {
	case path == "/api/models":
		query := strings.ToLower(request.URL.Query().Get("search"))
		rows := []map[string]string{}
		hub.mu.Lock()
		for name := range hub.repositories {
			if strings.Contains(strings.ToLower(name), query) {
				rows = append(rows, map[string]string{"id": name})
			}
		}
		hub.record(request, "search:"+query)
		hub.mu.Unlock()
		json.NewEncoder(writer).Encode(rows)
	case path == "/openapi/v1/models":
		// ModelScope's catalog search: one page with one repository of its own.
		query := strings.ToLower(request.URL.Query().Get("search"))
		hub.mu.Lock()
		hub.record(request, "scope:"+query)
		hub.mu.Unlock()
		json.NewEncoder(writer).Encode(map[string]any{"success": true, "data": map[string]any{
			"models": []map[string]string{{"id": modelsUIScopeRepository, "display_name": "Julia on ModelScope"}}, "total_count": 1, "page_number": 1, "page_size": 20}})
	case path == "/openapi/v1/models/"+modelsUIScopeRepository:
		json.NewEncoder(writer).Encode(map[string]any{"success": true, "data": map[string]any{
			"default_branch": "master", "display_name": "Julia on ModelScope", "license": "apache-2.0"}})
	case path == "/"+modelsUIScopeRepository+".git/info/refs":
		// The Git ref advertisement pins the default branch to a commit.
		hub.mu.Lock()
		commit := hub.repositories[modelsUIJuliaRepository].commit
		hub.mu.Unlock()
		for _, line := range []string{"# service=git-upload-pack\n", "", commit + " refs/heads/master\x00multi_ack\n", ""} {
			if line == "" {
				fmt.Fprint(writer, "0000")
			} else {
				fmt.Fprintf(writer, "%04x%s", len(line)+4, line)
			}
		}
	case path == "/api/v1/models/"+modelsUIScopeRepository+"/repo/files":
		// The same GGUF file as the Hugging Face fixture, pinned per file.
		hub.mu.Lock()
		repository := hub.repositories[modelsUIJuliaRepository]
		hub.mu.Unlock()
		info, err := os.Stat(repository.local)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusInternalServerError)
			return
		}
		json.NewEncoder(writer).Encode(map[string]any{"Success": true, "Data": map[string]any{"Files": []map[string]any{
			{"Type": "blob", "Path": repository.path, "Size": info.Size(), "Sha256": repository.sha256, "Revision": repository.commit}}}})
	case strings.HasPrefix(path, "/api/v1/models/") && strings.HasSuffix(path, "/repo"):
		name := strings.TrimSuffix(strings.TrimPrefix(path, "/api/v1/models/"), "/repo")
		query := request.URL.Query()
		source := protocol.ModelsSource{Hub: protocol.ModelsHubModelScope, Repository: name, Revision: query.Get("Revision")}
		hub.file(writer, request, modelsUIHubKey(source, query.Get("FilePath")))
	case strings.HasPrefix(path, "/api/models/"):
		rest := strings.TrimPrefix(path, "/api/models/")
		if name, found := strings.CutSuffix(rest, "/refs"); found {
			hub.mu.Lock()
			repository, known := hub.repositories[name]
			hub.mu.Unlock()
			if !known {
				http.NotFound(writer, request)
				return
			}
			json.NewEncoder(writer).Encode(map[string]any{"branches": []map[string]string{{"name": "main", "targetCommit": repository.commit}}, "tags": []any{}})
			return
		}
		name, revision, found := strings.Cut(rest, "/revision/")
		hub.mu.Lock()
		repository, known := hub.repositories[name]
		hub.record(request, "metadata:"+name+"@"+revision)
		hub.mu.Unlock()
		if !found || !known || revision != "main" && revision != repository.commit {
			http.NotFound(writer, request)
			return
		}
		info, err := os.Stat(repository.local)
		if err != nil {
			http.Error(writer, err.Error(), http.StatusInternalServerError)
			return
		}
		json.NewEncoder(writer).Encode(map[string]any{"sha": repository.commit, "private": false, "gated": false,
			"siblings": []map[string]any{{"rfilename": repository.path, "size": info.Size(),
				"lfs": map[string]any{"sha256": repository.sha256, "size": info.Size()}}},
			"cardData": map[string]string{"license": repository.license}})
	default:
		parts := strings.SplitN(strings.TrimPrefix(path, "/"), "/", 5)
		if len(parts) != 5 || parts[2] != "resolve" {
			http.NotFound(writer, request)
			return
		}
		source := protocol.ModelsSource{Hub: protocol.ModelsHubHuggingFace, Repository: parts[0] + "/" + parts[1], Revision: parts[3]}
		hub.file(writer, request, modelsUIHubKey(source, parts[4]))
	}
}

func (hub *modelsUIHub) file(writer http.ResponseWriter, request *http.Request, key string) {
	hub.mu.Lock()
	file, known := hub.files[key]
	stall := hub.stalls[key]
	if request.Method != http.MethodHead {
		hub.record(request, key)
	}
	hub.mu.Unlock()
	if !known {
		http.NotFound(writer, request)
		return
	}
	source, err := os.Open(file.local)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)
		return
	}
	defer source.Close()
	writer.Header().Set("ETag", fmt.Sprintf(`"%s-%d"`, filepath.Base(file.local), file.size))
	writer.Header().Set("Content-Type", "application/octet-stream")
	if request.Method == http.MethodHead {
		writer.Header().Set("Content-Length", strconv.FormatInt(file.size, 10))
		return
	}
	if stall > 0 && request.Header.Get("Range") == "" {
		writer.Header().Set("Content-Length", strconv.FormatInt(file.size, 10))
		if _, err := io.CopyN(writer, source, stall); err != nil {
			return
		}
		writer.(http.Flusher).Flush()
		select {
		case hub.stalled <- key:
		default:
		}
		select {
		case <-request.Context().Done():
		case <-hub.done:
		case <-time.After(modelsUIInstallWait):
		}
		return
	}
	http.ServeContent(writer, request, "", time.Time{}, source)
}

// awaitStall waits for a response of key to stop part way.
func (hub *modelsUIHub) awaitStall(key string) {
	hub.t.Helper()
	deadline := time.After(modelsUIInstallWait)
	for {
		select {
		case stalled := <-hub.stalled:
			if stalled == key {
				return
			}
		case <-deadline:
			hub.t.Fatalf("the download of %s did not reach its stall", key)
		}
	}
}

// stageModelRuntimes copies the pinned native runtimes beside the test
// binary. The sources are only read.
func stageModelRuntimes(t *testing.T) {
	t.Helper()
	executable, err := os.Executable()
	if err == nil {
		executable, err = filepath.EvalSymlinks(executable)
	}
	if err != nil {
		t.Fatal(err)
	}
	directory := filepath.Dir(executable)
	stage := func(source string) {
		t.Helper()
		info, err := os.Stat(source)
		if err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(directory, filepath.Base(source))
		if staged, err := os.Stat(target); err == nil && staged.Size() == info.Size() {
			return
		}
		data, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"SAILRY_ONNXRUNTIME_DIR", "SAILRY_DECISION_RUNTIME"} {
		source := modelsUIEnvironment(t, name)
		entries, err := os.ReadDir(source)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.Type().IsRegular() {
				stage(filepath.Join(source, entry.Name()))
			}
		}
	}
	stageDictationCapture(t, stage)
}

// modelsUIDesk is a real Node whose Hub requests reach the model hub, a
// Client for the test's own reads and a session to open a window on.
type modelsUIDesk struct {
	t       *testing.T
	ctx     context.Context
	hub     *modelsUIHub
	owner   *node.Node
	profile string
	setup   *client.Client
	session protocol.Session
}

func newModelsUIDesk(t *testing.T, ctx context.Context) *modelsUIDesk {
	t.Helper()
	stageModelRuntimes(t)
	desk := &modelsUIDesk{t: t, ctx: ctx, hub: newModelsUIHub(t), profile: filepath.Join(t.TempDir(), "profile")}
	owner, err := node.StartWithOptions(ctx, desk.profile, node.Options{
		LocalModels: localmodels.Options{Capabilities: node.LocalModelCapabilities(), Transport: desk.hub},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { owner.Stop(context.Background()) })
	desk.owner = owner
	desk.setup = client.New(link.NewLocal(owner.ID(), owner.ID(), owner))
	if err := desk.setup.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { desk.setup.Close() })
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project, valid := detail[protocol.Project](desk.do(protocol.Command{Kind: "create_project", Data: protocol.ProjectsDraft{
		Name: "Models workspace", Path: folder, Appearance: protocol.DefaultProjectsAppearance(), Source: protocol.ProjectsSource{Kind: "local"},
	}}).Data)
	if !valid {
		t.Fatal("registered project was not returned")
	}
	provider, model := fixtureProvider("Models fixture")
	secret := protocol.NewSecret("fixture-key")
	desk.do(protocol.Command{Kind: "save_provider", Data: protocol.CommandSaveProviderPayload{Provider: provider, Secret: &secret}})
	config := protocol.DefaultSessionConfig()
	config.Provider, config.Model, config.Effort = provider.ID, model.ID, model.DefaultEffort
	config.Mode, config.Permission = protocol.WorkModeCode, protocol.PermissionFull
	desk.session, valid = detail[protocol.Session](desk.do(protocol.Command{Kind: "create_session", Data: protocol.CommandCreateSessionPayload{Project: &project.ID, Config: &config}}).Data)
	if !valid {
		t.Fatal("created session was not returned")
	}
	return desk
}

func (desk *modelsUIDesk) do(command protocol.Command) protocol.Output {
	desk.t.Helper()
	output, err := desk.setup.Do(desk.ctx, command)
	if err != nil {
		desk.t.Fatalf("%s: %v", command.Kind, err)
	}
	return output
}

type terminalGate struct {
	link.Transport
	mu      sync.Mutex
	held    map[string]chan struct{}
	refused map[string]error
}

func (gate *terminalGate) refuse(kind string, err error) func() {
	gate.mu.Lock()
	if gate.refused == nil {
		gate.refused = map[string]error{}
	}
	gate.refused[kind] = err
	gate.mu.Unlock()
	return func() {
		gate.mu.Lock()
		delete(gate.refused, kind)
		gate.mu.Unlock()
	}
}

func (gate *terminalGate) hold(kind string) func() {
	wait := make(chan struct{})
	gate.mu.Lock()
	gate.held[kind] = wait
	gate.mu.Unlock()
	return func() {
		gate.mu.Lock()
		if gate.held[kind] == wait {
			delete(gate.held, kind)
			close(wait)
		}
		gate.mu.Unlock()
	}
}

func (gate *terminalGate) Dispatch(ctx context.Context, request protocol.Request) (link.Admission, error) {
	gate.mu.Lock()
	wait := gate.held[request.Command.Kind]
	refused := gate.refused[request.Command.Kind]
	gate.mu.Unlock()
	if refused != nil {
		return link.Admission{}, refused
	}
	if wait != nil {
		select {
		case <-wait:
		case <-ctx.Done():
			return link.Admission{}, ctx.Err()
		}
	}
	return gate.Transport.Dispatch(ctx, request)
}

type terminalUI struct {
	t          *testing.T
	ctx        context.Context
	controller *client.Client
	runtime    *Runtime
	tester     *ui.Tester
	gate       *terminalGate
	closed     bool
}

const terminalWindowWidth = 1440

func openTerminalWindow(t *testing.T, ctx context.Context, owner *node.Node, profile string, session protocol.Session, prefs *shell.Prefs) *terminalUI {
	t.Helper()
	gate := &terminalGate{Transport: link.NewLocal(owner.ID(), owner.ID(), owner), held: map[string]chan struct{}{}}
	controller := client.New(gate)
	if err := controller.Start(ctx); err != nil {
		t.Fatal(err)
	}
	runtime, err := NewWithAssembly(ctx, controller, preferences.Open(filepath.Join(profile, "desktop", "preferences.json")), desktop.Full())
	if err != nil {
		_ = controller.Close()
		t.Fatal(err)
	}
	if prefs != nil {
		runtime.App.SetPrefs(*prefs)
	}
	runtime.OpenSession(session.ID.String())
	runtime.App.NavOpen = true
	tester := uitest.New(runtime.App.View, terminalWindowWidth, 1000, 1, "en", ui.TesterOptions{})
	window := &terminalUI{t: t, ctx: ctx, controller: controller, runtime: runtime, tester: tester, gate: gate}
	t.Cleanup(window.close)
	window.wait("session workspace", func() bool {
		return runtime.App.Sidebar.Selected == session.ID.String() && runtime.workspace != nil && runtime.workspace.selected == session.Worktree
	})
	return window
}

func (w *terminalUI) frame() {
	w.tester.Frame()
}

func (w *terminalUI) wait(label string, ready func() bool) {
	w.t.Helper()
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		w.frame()
		if ready() {
			return
		}
		select {
		case <-w.ctx.Done():
			w.t.Fatalf("%s: %v; visible text: %q", label, w.ctx.Err(), w.tester.Texts())
		case <-deadline.C:
			w.t.Fatalf("%s did not settle; visible text: %q", label, w.tester.Texts())
		case <-ticker.C:
		}
	}
}

func (w *terminalUI) close() {
	if w.closed {
		return
	}
	w.closed = true
	w.tester.Close()
	_ = w.runtime.Close()
	_ = w.controller.Close()
}

func (w *terminalUI) named(role ui.AccessRole, name string) []ui.AccessInfo {
	var found []ui.AccessInfo
	for _, entry := range w.tester.AccessAll() {
		if entry.Role == role && entry.Name == name && entry.Bounds.W > 0 && entry.Bounds.H > 0 {
			found = append(found, entry)
		}
	}
	return found
}

func (w *terminalUI) elements() string {
	var parts []string
	for _, entry := range w.tester.AccessAll() {
		if entry.Bounds.W > 0 && entry.Bounds.H > 0 {
			parts = append(parts, fmt.Sprintf("%v:%q", entry.Role, entry.Name))
		}
	}
	return strings.Join(parts, ", ")
}

func (w *terminalUI) buttons(name string) []ui.AccessInfo {
	return w.named(ui.RoleButton, name)
}

func (w *terminalUI) one(role ui.AccessRole, name string) ui.AccessInfo {
	w.t.Helper()
	found := w.named(role, name)
	if len(found) != 1 {
		w.t.Fatalf("expected 1 %v named %q, got %d; visible text: %q", role, name, len(found), w.tester.Texts())
	}
	return found[0]
}

func (w *terminalUI) clickOn(entry ui.AccessInfo) {
	x, y := center(entry.Bounds)
	w.tester.ClickAt(ui.Point{X: x, Y: y})
	w.frame()
}

func (w *terminalUI) replace(entry ui.AccessInfo, text string) {
	w.clickOn(entry)
	w.tester.Key(ui.Cmd, ui.KeyA)
	w.tester.Key(0, ui.KeyBackspace)
	if text != "" {
		w.tester.Type(text)
	}
	w.frame()
}

func center(bounds ui.Rect) (float32, float32) {
	return bounds.X + bounds.W/2, bounds.Y + bounds.H/2
}

func fixtureProvider(name string) (protocol.ConversationProvider, protocol.ConversationModel) {
	provider := protocol.DefaultConversationProvider()
	provider.ID = protocol.NewProviderID()
	provider.Name, provider.Api = name, protocol.ConversationModelApiChatCompletions
	provider.Authentication, provider.Endpoint = protocol.AuthenticationApiKey, "http://127.0.0.1:9/v1"
	provider.Enabled, provider.DefaultModel = true, "fixture"
	model := protocol.DefaultConversationModel()
	model.ID, model.Context, model.Output = "fixture", 200000, 8192
	model.Reasoning, model.DefaultEffort = true, protocol.Effort{Kind: "none"}
	model.Efforts = []protocol.Effort{model.DefaultEffort}
	provider.Models = []protocol.ConversationModel{model}
	return provider, model
}

// open starts a new Client and Runtime on the Node, as a launch does.
func (desk *modelsUIDesk) open() *terminalUI {
	desk.t.Helper()
	return openTerminalWindow(desk.t, desk.ctx, desk.owner, desk.profile, desk.session, nil)
}

// models are the Node's local models and what it can run.
func (desk *modelsUIDesk) models() protocol.ModelsCatalog {
	desk.t.Helper()
	catalog, valid := detail[protocol.ModelsCatalog](desk.do(protocol.Command{Kind: "read_local_models", Data: protocol.CommandReadLocalModelsPayload{}}).Data)
	if !valid {
		desk.t.Fatal("the Node returned no local models")
	}
	return catalog
}

// model is the Node's model of a source repository and kind.
func (desk *modelsUIDesk) model(kind protocol.ModelsKind, repository string) (protocol.ModelsLocalModel, bool) {
	desk.t.Helper()
	for _, model := range desk.models().Models {
		if modelFormatKind(model.Definition.Format) == kind && model.Definition.Source.Repository == repository {
			return model, true
		}
	}
	return protocol.ModelsLocalModel{}, false
}

func (desk *modelsUIDesk) state(kind protocol.ModelsKind, repository string) string {
	desk.t.Helper()
	model, _ := desk.model(kind, repository)
	return model.State.Kind
}

// installed reports whether the Node holds the model of an ID installed.
func (desk *modelsUIDesk) installed(id string) bool {
	desk.t.Helper()
	return slices.ContainsFunc(desk.models().Models, func(model protocol.ModelsLocalModel) bool {
		return model.ID == id && model.State.Kind == "installed"
	})
}

// choice is the kind's choice as the Node holds it.
func (desk *modelsUIDesk) choice(kind protocol.ModelsKind) protocol.ModelsLocalChoice {
	desk.t.Helper()
	value, valid := detail[protocol.ModelsLocalSettings](desk.do(protocol.Command{Kind: "read_local_model_settings"}).Data)
	if !valid {
		desk.t.Fatal("the Node returned no local model settings")
	}
	return value.Choices[kind]
}

func chose(choice protocol.ModelsLocalChoice, id string) bool {
	return choice.Model != nil && *choice.Model == id
}

// settle builds frames until ready, for at most limit.
func settle(w *terminalUI, label string, limit time.Duration, ready func() bool) {
	w.t.Helper()
	deadline := time.Now().Add(limit)
	for {
		w.frame()
		if ready() {
			return
		}
		if time.Now().After(deadline) || w.ctx.Err() != nil {
			w.t.Fatalf("%s did not settle within %s; visible text: %q; elements: %s", label, limit, w.tester.Texts(), w.elements())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// shown counts the visible texts that are exactly text.
func shown(w *terminalUI, text string) int {
	count := 0
	for _, visible := range w.tester.Texts() {
		if visible == text {
			count++
		}
	}
	return count
}

// showSection opens a settings page.
func showSection(w *terminalUI, section settings.Section) {
	w.runtime.App.Settings.Open(section)
	w.runtime.App.Navigate(shell.SettingsPage)
	w.runtime.App.Notify()
	w.frame()
}

// rowAction is the button named name on the row that shows anchor. The
// anchor may also show elsewhere, as a model's name does in its select.
func rowAction(w *terminalUI, anchor, name string) (ui.AccessInfo, bool) {
	buttons := w.named(ui.RoleButton, name)
	var hits []ui.AccessInfo
	for _, row := range w.named(ui.RoleText, anchor) {
		_, y := center(row.Bounds)
		for _, candidate := range buttons {
			same := func(hit ui.AccessInfo) bool { return hit.Bounds == candidate.Bounds }
			if _, cy := center(candidate.Bounds); cy > y-24 && cy < y+24 && !slices.ContainsFunc(hits, same) {
				hits = append(hits, candidate)
			}
		}
	}
	if len(hits) != 1 {
		return ui.AccessInfo{}, false
	}
	return hits[0], true
}

// clickRow waits for the row's enabled button and clicks it.
func clickRow(w *terminalUI, anchor, name string) {
	w.t.Helper()
	var button ui.AccessInfo
	settle(w, fmt.Sprintf("the %q button of the row %q", name, anchor), modelsUIWait, func() bool {
		found, exists := rowAction(w, anchor, name)
		button = found
		return exists && !found.Disabled
	})
	w.clickOn(button)
}

// press clicks the single enabled element named name.
func press(w *terminalUI, name string) {
	w.t.Helper()
	var target ui.AccessInfo
	settle(w, fmt.Sprintf("one enabled %q", name), modelsUIWait, func() bool {
		var found []ui.AccessInfo
		for _, entry := range w.tester.AccessAll() {
			if entry.Name == name && entry.Role != ui.RoleText && entry.Bounds.W > 0 && entry.Bounds.H > 0 {
				found = append(found, entry)
			}
		}
		if len(found) != 1 || found[0].Disabled {
			return false
		}
		target = found[0]
		return true
	})
	w.clickOn(target)
}

// pickOption opens the select named picker and chooses option.
func pickOption(w *terminalUI, picker, option string) {
	w.t.Helper()
	var chooser ui.AccessInfo
	settle(w, fmt.Sprintf("the enabled select %q", picker), modelsUIWait, func() bool {
		// A select opens a menu; a model select is a button opening a list.
		found := w.named(ui.RoleMenuButton, picker)
		for _, button := range w.named(ui.RoleButton, picker) {
			if button.HasPopup == ui.PopupListBox {
				found = append(found, button)
			}
		}
		if len(found) != 1 || found[0].Disabled {
			return false
		}
		chooser = found[0]
		return true
	})
	w.clickOn(chooser)
	var item ui.AccessInfo
	settle(w, fmt.Sprintf("the option %q of %q", option, picker), modelsUIWait, func() bool {
		var found []ui.AccessInfo
		for _, entry := range w.tester.AccessAll() {
			switch entry.Role {
			case ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio, ui.RoleListItem:
				if entry.Name == option && entry.Bounds.W > 0 && entry.Bounds.H > 0 {
					found = append(found, entry)
				}
			}
		}
		if len(found) != 1 {
			return false
		}
		item = found[0]
		return true
	})
	w.clickOn(item)
}

// toggled is the single switch named name.
func toggled(w *terminalUI, name string) (ui.AccessInfo, bool) {
	found := w.named(ui.RoleSwitch, name)
	if len(found) != 1 {
		return ui.AccessInfo{}, false
	}
	return found[0], true
}

func modelsUIDigest(t *testing.T, path string) string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(digest.Sum(nil))
}

// libraryRow is the library dialog's row of a repository and the text of
// its detail line, which anchors its buttons.
func libraryRow(w *terminalUI, repository string) (viewmodel.LibraryModel, string, bool) {
	rows := w.runtime.App.Settings.Library
	index := slices.IndexFunc(rows, func(row viewmodel.LibraryModel) bool { return row.Repo == repository })
	if index < 0 {
		return viewmodel.LibraryModel{}, "", false
	}
	for _, text := range w.tester.Texts() {
		if strings.HasPrefix(text, repository+" · ") {
			return rows[index], text, true
		}
	}
	return rows[index], "", false
}

// clickLibraryRow clicks a button of the library row of a repository. The
// row's detail line changes as the model is registered, so it is read anew.
func clickLibraryRow(w *terminalUI, repository, name string) {
	w.t.Helper()
	var button ui.AccessInfo
	settle(w, fmt.Sprintf("the %q button of the library row %q", name, repository), modelsUIWait, func() bool {
		_, anchor, visible := libraryRow(w, repository)
		if !visible {
			return false
		}
		found, exists := rowAction(w, anchor, name)
		button = found
		return exists && !found.Disabled
	})
	w.clickOn(button)
}

// searchLibrary shows the page's Available tab, which lists the hub's
// models of the page's kind, and searches the hub for query.
func searchLibrary(w *terminalUI, hub *modelsUIHub, query string) {
	w.t.Helper()
	press(w, "Available")
	settle(w, "the Available tab's hub models", modelsUIWait, func() bool {
		return w.runtime.App.Settings.LibraryRequest().Open && w.runtime.App.Settings.LibraryLoad.Loaded
	})
	var searchField ui.AccessInfo
	settle(w, "the hub search field", modelsUIWait, func() bool {
		found := w.named(ui.RoleTextField, "Search models")
		if len(found) == 0 {
			return false
		}
		searchField = found[0]
		return true
	})
	w.replace(searchField, query)
	w.tester.Key(0, ui.KeyEnter)
	w.frame()
	settle(w, fmt.Sprintf("the hub search for %q", query), modelsUIWait, func() bool {
		return len(hub.seen("search:"+query)) > 0 && w.runtime.App.Settings.LibraryLoad.Loaded
	})
}

// TestModelSettingsUI is the acceptance of Settings › Knowledge, OCR and
// Decisions and of their Available tabs' hub search, against a real Node that runs
// the real ONNX Runtime and llama.cpp engines.
func TestModelSettingsUI(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 900*time.Second)
	defer cancel()
	desk := newModelsUIDesk(t, ctx)
	hub := desk.hub
	catalog := desk.models()
	for _, kind := range []protocol.ModelsKind{protocol.ModelsKindEmbedding, protocol.ModelsKindOcr, protocol.ModelsKindDecision} {
		if catalog.Availability[kind].Kind != "available" {
			t.Fatalf("the Node cannot run %s with the runtimes beside the test binary: %+v", kind, catalog.Availability[kind])
		}
	}
	ocrDefinition := localmodels.OCR()[0]
	var embedding, recognition protocol.ModelsLocalModel
	for _, model := range catalog.Models {
		switch model.ID {
		case localmodels.DefaultEmbedding:
			embedding = model
		case localmodels.ID(&ocrDefinition):
			recognition = model
		}
	}
	if embedding.ID == "" || recognition.ID == "" || embedding.State.Kind != "missing" || recognition.State.Kind != "missing" {
		t.Fatalf("managed models before installation: %+v, %+v", embedding, recognition)
	}
	hub.definition(embedding.Definition, modelsUIEnvironment(t, "SAILRY_EMBEDDING_MODEL_DIR"))
	hub.definition(recognition.Definition, modelsUIEnvironment(t, "SAILRY_OCR_MODEL_DIR"))
	julia := modelsUIEnvironment(t, "SAILRY_DECISION_JULIA")
	juliaInfo, err := os.Stat(julia)
	if err != nil {
		t.Fatal(err)
	}
	juliaSource := protocol.ModelsSource{Hub: protocol.ModelsHubHuggingFace, Repository: modelsUIJuliaRepository, Revision: modelsUIJuliaRevision}
	juliaKey := modelsUIHubKey(juliaSource, filepath.Base(julia))
	hub.add(juliaKey, julia)
	hub.mu.Lock()
	hub.repositories[modelsUIJuliaRepository] = modelsUIHubRepository{commit: modelsUIJuliaRevision, license: "apache-2.0",
		path: filepath.Base(julia), local: julia, sha256: modelsUIDigest(t, julia)}
	hub.mu.Unlock()

	window := desk.open()
	defer func() { window.close() }()
	app := window.runtime.App
	embeddingRepository, embeddingName := embedding.Definition.Source.Repository, embedding.Definition.Name
	recognitionRepository, recognitionName := recognition.Definition.Source.Repository, recognition.Definition.Name

	// (1) Knowledge: the managed embedding model is offered, its download
	// shows a percent, cancels, resumes and installs.
	showSection(window, settings.Knowledge)
	settle(window, "the Knowledge page reads the Node", modelsUIWait, func() bool {
		return !app.Settings.Knowledge.Enabled.Pending && shown(window, "No installed models") == 1
	})
	if len(app.Settings.Knowledge.Installed()) != 0 {
		t.Fatalf("installed embedding models before installation: %+v", app.Settings.Knowledge.Installed())
	}
	if choice := desk.choice(protocol.ModelsKindEmbedding); choice.Enabled || choice.Model != nil || app.Settings.Knowledge.Model != -1 || app.Settings.Knowledge.Missing != "" {
		t.Fatalf("knowledge before installing a model = %+v, want keyword only", choice)
	}
	press(window, "Available")
	var graph protocol.ModelsAsset
	for _, asset := range embedding.Definition.Assets {
		if asset.Bytes > graph.Bytes {
			graph = asset
		}
	}
	graphKey := modelsUIHubKey(graph.Source, graph.Path)
	hub.stall(graphKey, int64(graph.Bytes/2))
	clickRow(window, embeddingRepository, "Install")
	hub.awaitStall(graphKey)
	percent := ""
	settle(window, "the embedding download's percent", modelsUIWait, func() bool {
		for _, row := range app.Settings.Knowledge.Catalog {
			if row.ID == embedding.ID && row.Status == viewmodel.ModelDownloading && row.Percent > 0 && row.Percent < 100 {
				percent = fmt.Sprintf("%.0f%%", row.Percent)
			}
		}
		return percent != "" && shown(window, percent) == 1
	})
	clickRow(window, embeddingRepository, "Cancel")
	requested := false
	settle(window, "the cancelled embedding download", modelsUIWait, func() bool {
		requested = requested || shown(window, "Cancellation requested") > 0
		_, installable := rowAction(window, embeddingRepository, "Install")
		return requested && installable && desk.state(protocol.ModelsKindEmbedding, embeddingRepository) == "missing"
	})
	hub.stall(graphKey, 0)
	clickRow(window, embeddingRepository, "Install")
	saved := false
	settle(window, "the embedding model installs", modelsUIInstallWait, func() bool {
		saved = saved || shown(window, "Saved") > 0
		return saved && desk.state(protocol.ModelsKindEmbedding, embeddingRepository) == "installed" && shown(window, embeddingRepository) == 0
	})
	if requests := hub.seen(graphKey); len(requests) != 2 || requests[0].ranged != "" || requests[1].ranged == "" || requests[1].host != "huggingface.co" {
		t.Fatalf("the resumed embedding download asked %+v", requests)
	}
	t.Logf("step 1 passed: Knowledge › Available installed %s; the row showed %s, Cancel kept the partial file and the second install resumed it", embeddingName, percent)

	// (2) Knowledge: the installed model shows, and the picker and Select
	// save the default.
	press(window, "Installed")
	settle(window, "the installed embedding row", modelsUIWait, func() bool {
		installed := app.Settings.Knowledge.Installed()
		return len(installed) == 1 && installed[0].ID == embedding.ID && shown(window, embeddingRepository) == 1
	})
	if choice := desk.choice(protocol.ModelsKindEmbedding); choice.Enabled || choice.Model != nil || app.Settings.Knowledge.Model != -1 || app.Settings.Knowledge.Missing != "" {
		t.Fatalf("installation changed the keyword-only choice: %+v", choice)
	}
	clickRow(window, embeddingRepository, "Select")
	settle(window, "the Node saves the selected embedding model", modelsUIWait, func() bool {
		choice := desk.choice(protocol.ModelsKindEmbedding)
		_, selected := rowAction(window, embeddingRepository, "Selected")
		return choice.Enabled && chose(choice, embedding.ID) && app.Settings.Knowledge.Model == 0 && selected
	})
	pickOption(window, "Vector model", "Keyword only")
	settle(window, "the picker saves keyword-only knowledge", modelsUIWait, func() bool {
		return !desk.choice(protocol.ModelsKindEmbedding).Enabled && app.Settings.Knowledge.Model == -1 && !app.Settings.Knowledge.Enabled.Pending
	})
	pickOption(window, "Vector model", embeddingName)
	settle(window, "the picker saves the embedding model", modelsUIWait, func() bool {
		choice := desk.choice(protocol.ModelsKindEmbedding)
		return choice.Enabled && chose(choice, embedding.ID) && app.Settings.Knowledge.Model == 0 && !app.Settings.Knowledge.Enabled.Pending
	})
	t.Log("step 2 passed: the Knowledge picker and the row's Select saved keyword-only and the vector model on the Node")

	// (3) OCR: the managed model installs from ModelScope; Select and the
	// switch save.
	showSection(window, settings.OCR)
	settle(window, "the OCR page", modelsUIWait, func() bool {
		return !app.Settings.OCR.Enabled.Pending && shown(window, "No installed models") == 1
	})
	press(window, "Available")
	clickRow(window, recognitionName, "Install")
	saved = false
	settle(window, "the OCR model installs", modelsUIInstallWait, func() bool {
		saved = saved || shown(window, "Saved") > 0
		return saved && desk.installed(recognition.ID) && shown(window, recognitionName) == 0
	})
	for _, asset := range recognition.Definition.Assets {
		if requests := hub.seen(modelsUIHubKey(asset.Source, asset.Path)); len(requests) != 1 || requests[0].host != "modelscope.cn" {
			t.Fatalf("requests for %s = %+v", asset.Path, requests)
		}
	}
	press(window, "Installed")
	settle(window, "the installed OCR row", modelsUIWait, func() bool {
		installed := app.Settings.OCR.Installed()
		return len(installed) == 1 && installed[0].ID == recognition.ID && shown(window, recognitionRepository) == 1
	})
	if !chose(desk.choice(protocol.ModelsKindOcr), recognition.ID) {
		clickRow(window, recognitionName, "Select")
	}
	settle(window, "the Node saves the selected OCR model", modelsUIWait, func() bool {
		_, selected := rowAction(window, recognitionName, "Selected")
		return chose(desk.choice(protocol.ModelsKindOcr), recognition.ID) && app.Settings.OCR.Model == 0 && selected && !app.Settings.OCR.Enabled.Pending
	})
	ocrEnabled := desk.choice(protocol.ModelsKindOcr).Enabled
	guard, found := toggled(window, "Enable OCR")
	if !found || guard.Disabled || guard.Checked != ocrEnabled {
		t.Fatalf("the OCR switch before the change: %+v, Node enabled %v", guard, ocrEnabled)
	}
	window.clickOn(guard)
	settle(window, "the Node saves the OCR switch", modelsUIWait, func() bool {
		guard, found := toggled(window, "Enable OCR")
		choice := desk.choice(protocol.ModelsKindOcr)
		return found && guard.Checked == !ocrEnabled && choice.Enabled == !ocrEnabled && chose(choice, recognition.ID) && !app.Settings.OCR.Enabled.Pending
	})
	t.Logf("step 3 passed: OCR › Available installed %s from modelscope.cn, Select saved it and the switch saved enabled=%v", recognitionName, !ocrEnabled)

	// (4) Decisions: the library searches the hub, shows the result,
	// downloads with progress, cancels, resumes and installs.
	showSection(window, settings.Decision)
	settle(window, "the Decisions page", modelsUIWait, func() bool {
		return !app.Settings.Decision.Enabled.Pending && shown(window, "No installed models") == 1
	})
	searchLibrary(window, hub, "julia")
	settle(window, "the hub's result", modelsUIWait, func() bool {
		row, _, visible := libraryRow(window, modelsUIJuliaRepository)
		return visible && row.Status == viewmodel.ModelMissing && len(app.Settings.Library) == 1
	})
	if requests := hub.seen("search:julia"); len(requests) == 0 || requests[0].host != "huggingface.co" {
		t.Fatalf("the library search asked %+v", requests)
	}
	// SLIB-005: the hub picker switches the search source. ModelScope is
	// asked for the same query and its result replaces Hugging Face's;
	// picking Hugging Face asks it again.
	pickOption(window, "Source", "ModelScope")
	settle(window, "ModelScope's result", modelsUIWait, func() bool {
		row, _, visible := libraryRow(window, modelsUIScopeRepository)
		return visible && row.Name == "Julia on ModelScope" && len(app.Settings.Library) == 1 && app.Settings.LibraryLoad.Loaded
	})
	if requests := hub.seen("scope:julia"); len(requests) != 1 || requests[0].host != "modelscope.cn" && requests[0].host != "www.modelscope.cn" {
		t.Fatalf("the ModelScope search asked %+v", requests)
	}
	if _, _, visible := libraryRow(window, modelsUIJuliaRepository); visible {
		t.Fatal("the Hugging Face result still shows under ModelScope")
	}
	searches := len(hub.seen("search:julia"))
	pickOption(window, "Source", "Hugging Face")
	settle(window, "Hugging Face's result again", modelsUIWait, func() bool {
		row, _, visible := libraryRow(window, modelsUIJuliaRepository)
		return visible && row.Status == viewmodel.ModelMissing && len(app.Settings.Library) == 1 && app.Settings.LibraryLoad.Loaded
	})
	if requests := hub.seen("search:julia"); len(requests) != searches+1 || requests[searches].host != "huggingface.co" || len(hub.seen("scope:julia")) != 1 {
		t.Fatalf("switching back to Hugging Face asked %+v", requests)
	}
	hub.stall(juliaKey, juliaInfo.Size()/2)
	clickLibraryRow(window, modelsUIJuliaRepository, "Install")
	hub.awaitStall(juliaKey)
	var downloading viewmodel.LibraryModel
	settle(window, "the library download's progress", modelsUIWait, func() bool {
		row, _, visible := libraryRow(window, modelsUIJuliaRepository)
		downloading = row
		return visible && row.Status == viewmodel.ModelDownloading && row.Percent > 0 && row.Percent < 100 && shown(window, "Downloading") == 1
	})
	clickLibraryRow(window, modelsUIJuliaRepository, "Cancel")
	requested = false
	settle(window, "the cancelled library download", modelsUIWait, func() bool {
		requested = requested || shown(window, "Cancellation requested") > 0
		row, _, visible := libraryRow(window, modelsUIJuliaRepository)
		return requested && visible && row.Status == viewmodel.ModelMissing && desk.state(protocol.ModelsKindDecision, modelsUIJuliaRepository) == "missing"
	})
	hub.stall(juliaKey, 0)
	clickLibraryRow(window, modelsUIJuliaRepository, "Install")
	saved = false
	var installedRow viewmodel.LibraryModel
	settle(window, "the decision model installs", modelsUIInstallWait, func() bool {
		saved = saved || shown(window, "Saved") > 0
		row, _, visible := libraryRow(window, modelsUIJuliaRepository)
		installedRow = row
		return saved && visible && row.Status == viewmodel.ModelInstalled && desk.state(protocol.ModelsKindDecision, modelsUIJuliaRepository) == "installed"
	})
	if requests := hub.seen(juliaKey); len(requests) != 2 || requests[0].ranged != "" || requests[1].ranged == "" || requests[1].host != "huggingface.co" {
		t.Fatalf("the resumed decision download asked %+v", requests)
	}
	if installedRow.Size == "" || installedRow.License != "apache-2.0" {
		t.Fatalf("the installed library row = %+v", installedRow)
	}
	decision, _ := desk.model(protocol.ModelsKindDecision, modelsUIJuliaRepository)
	t.Logf("step 4 passed: the library found %s on huggingface.co, its download showed the progress bar at %.0f%%, Cancel stopped it and the second install resumed and installed %s (%s)",
		modelsUIJuliaRepository, downloading.Percent, decision.ID, installedRow.Size)

	// (5) Decisions: the switch and the picker save.
	press(window, "Installed")
	settle(window, "the library closes", modelsUIWait, func() bool { return !app.Settings.LibraryRequest().Open })
	var decisionName string
	settle(window, "the installed decision row", modelsUIWait, func() bool {
		installed := app.Settings.Decision.Installed()
		if len(installed) != 1 || installed[0].ID != decision.ID {
			return false
		}
		decisionName = installed[0].Name
		_, selectable := rowAction(window, modelsUIJuliaRepository, "Select")
		return selectable && !app.Settings.Decision.Enabled.Pending
	})
	decisionEnabled := desk.choice(protocol.ModelsKindDecision).Enabled
	// The switch is left on, which the picker needs: from on it goes off
	// and on again, and each change is saved.
	flips := []bool{true}
	if decisionEnabled {
		flips = []bool{false, true}
	}
	for _, want := range flips {
		guard, found = toggled(window, "Enable decisions")
		if !found || guard.Disabled || guard.Checked == want {
			t.Fatalf("the decision switch before turning %v: %+v", want, guard)
		}
		window.clickOn(guard)
		settle(window, fmt.Sprintf("the Node saves the decision switch as %v", want), modelsUIWait, func() bool {
			guard, found := toggled(window, "Enable decisions")
			return found && guard.Checked == want && !guard.Disabled && desk.choice(protocol.ModelsKindDecision).Enabled == want && !app.Settings.Decision.Enabled.Pending
		})
	}
	if !chose(desk.choice(protocol.ModelsKindDecision), decision.ID) {
		pickOption(window, "Model", decisionName)
	}
	settle(window, "the Node saves the decision model", modelsUIWait, func() bool {
		choice := desk.choice(protocol.ModelsKindDecision)
		_, selected := rowAction(window, modelsUIJuliaRepository, "Selected")
		return choice.Enabled && chose(choice, decision.ID) && app.Settings.Decision.Model == 0 && selected
	})
	t.Logf("step 5 passed: the Decisions switch saved %v in turn and the picker saved %s on the Node", flips, decisionName)

	// (6) A new Runtime shows what was saved.
	window.close()
	window = desk.open()
	app = window.runtime.App
	showSection(window, settings.Knowledge)
	settle(window, "the relaunched Knowledge page", modelsUIWait, func() bool {
		page := app.Settings.Knowledge
		installed := page.Installed()
		_, selected := rowAction(window, embeddingRepository, "Selected")
		return !page.Enabled.Pending && len(installed) == 1 && page.Model == 0 && installed[0].ID == embedding.ID && selected && shown(window, embeddingName) == 2
	})
	showSection(window, settings.OCR)
	settle(window, "the relaunched OCR page", modelsUIWait, func() bool {
		page := app.Settings.OCR
		installed := page.Installed()
		guard, found := toggled(window, "Enable OCR")
		_, selected := rowAction(window, recognitionName, "Selected")
		return !page.Enabled.Pending && len(installed) == 1 && page.Model == 0 && installed[0].ID == recognition.ID && selected && found && guard.Checked == !ocrEnabled
	})
	showSection(window, settings.Decision)
	settle(window, "the relaunched Decisions page", modelsUIWait, func() bool {
		page := app.Settings.Decision
		installed := page.Installed()
		guard, found := toggled(window, "Enable decisions")
		_, selected := rowAction(window, modelsUIJuliaRepository, "Selected")
		return !page.Enabled.Pending && len(installed) == 1 && page.Model == 0 && installed[0].ID == decision.ID && selected && found && guard.Checked
	})
	t.Log("step 6 passed: a new Runtime showed the installed models, the saved switches and the saved pickers of all three pages")

	// (7) The library deletes after a confirmation that names the model.
	searchLibrary(window, hub, "julia")
	var listed viewmodel.LibraryModel
	settle(window, "the installed result", modelsUIWait, func() bool {
		row, _, visible := libraryRow(window, modelsUIJuliaRepository)
		listed = row
		return visible && row.Status == viewmodel.ModelInstalled
	})
	named := shown(window, listed.Name)
	_, anchor, _ := libraryRow(window, modelsUIJuliaRepository)
	remove, found := rowAction(window, anchor, "Delete")
	if !found {
		t.Fatalf("the installed library row has no Delete button; elements: %s", window.elements())
	}
	window.clickOn(remove)
	var confirm ui.AccessInfo
	settle(window, "the delete confirmation", modelsUIWait, func() bool {
		var others []ui.AccessInfo
		for _, candidate := range window.named(ui.RoleButton, "Delete") {
			if candidate.Bounds != remove.Bounds {
				others = append(others, candidate)
			}
		}
		if len(others) != 1 || shown(window, listed.Name) != named+1 {
			return false
		}
		confirm = others[0]
		return true
	})
	if desk.state(protocol.ModelsKindDecision, modelsUIJuliaRepository) != "installed" {
		t.Fatal("the model was deleted before the confirmation")
	}
	window.clickOn(confirm)
	deleted := false
	settle(window, "the deleted decision model", modelsUIWait, func() bool {
		deleted = deleted || shown(window, "Deleted") > 0
		row, _, visible := libraryRow(window, modelsUIJuliaRepository)
		return deleted && visible && row.Status == viewmodel.ModelMissing && desk.state(protocol.ModelsKindDecision, modelsUIJuliaRepository) != "installed"
	})
	if len(app.Settings.Decision.Installed()) != 0 {
		t.Fatalf("the Decisions page still lists %+v", app.Settings.Decision.Installed())
	}
	t.Logf("step 7 passed: Delete asked once naming %q, and the confirmation deleted the model with the Deleted toast", listed.Name)
}
