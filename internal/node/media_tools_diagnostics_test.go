package node

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestInspectMediaToolDiagnostics(t *testing.T) {
	t.Setenv("SAILRY_TELEMETRY", "off")
	profile := filepath.Join(t.TempDir(), "profile")
	closeLog, err := logging.Install(profile, "host")
	if err != nil {
		t.Fatal(err)
	}
	defer closeLog()
	synctest.Test(t, func(t *testing.T) { testInspectMediaToolDiagnostics(t, profile) })
}

func testInspectMediaToolDiagnostics(t *testing.T, profile string) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Minute)
	defer cancel()
	var calls [][3]string
	for _, prompt := range []string{"upstream", "throttled", "stream_error", "truncated", "stalled", "active", "oversized", "empty", "empty_recovered", "rejected", "cancelled"} {
		calls = append(calls, [3]string{prompt, "inspect_image", fmt.Sprintf(`{"path":"image.png","prompt":%q}`, prompt)})
	}
	calls = append(calls, [3]string{"bad_file", "inspect_image", `{"path":"bad.dat","prompt":"invalid image"}`})
	main := &mediaScript{steps: [][][3]string{calls}, results: map[string]string{}}
	language := &inspectMediaDiagnosticModel{main: main, vision: map[string][]time.Time{}}
	environment := process.NewEnvironment([]string{"PATH=/usr/bin:/bin"})
	node, err := StartWithOptions(ctx, profile, Options{Assembly: fixtureModuleAssembly(), MCP: fixtureMCPOptions(), Environment: &environment,
		Model: func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return language, nil }})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := node.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	node.knowledge.Close()
	var mu sync.Mutex
	var observed []logging.Fields
	logging.SetReport(func(level slog.Level, fields logging.Fields) {
		if level >= slog.LevelWarn && fields["area"] == "agent" && (fields["operation"] == "tool_execution" || fields["operation"] == "model_request") {
			mu.Lock()
			observed = append(observed, fields)
			mu.Unlock()
		}
	})
	defer logging.SetReport(nil)

	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "image.png"), picture.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bad.dat"), []byte("not an image"), 0o600); err != nil {
		t.Fatal(err)
	}
	draft := protocol.DefaultProjectsDraft()
	draft.Name, draft.Path, draft.Source = "Media fixture", root, protocol.ProjectsSource{Kind: "local"}
	project := diagnosticCommand(t, node, protocol.Command{Kind: "create_project", Data: draft}).Data.(protocol.Project)
	key := protocol.NewSecret("fixture-key")
	provider := protocol.DefaultConversationProvider()
	provider.ID, provider.Name, provider.Enabled = protocol.NewProviderID(), "Private fixture provider", true
	provider.Api, provider.Authentication, provider.Endpoint, provider.DefaultModel = protocol.ConversationModelApiChatCompletions, protocol.AuthenticationApiKey, "https://fixture.invalid/v1", "fixture"
	vision := protocol.DefaultConversationModel()
	vision.ID, vision.Tools, vision.Vision, vision.CustomCapabilities, vision.Context, vision.Output = provider.DefaultModel, true, true, true, 32000, 8000
	provider.Models = []protocol.ConversationModel{vision}
	provider = diagnosticCommand(t, node, protocol.Command{Kind: "save_provider", Data: protocol.CommandSaveProviderPayload{Provider: provider, Secret: &key}}).Data.(protocol.ConversationProvider)
	config := protocol.DefaultSessionConfig()
	config.Provider, config.Model, config.Credential, config.Mode, config.Permission = provider.ID, provider.DefaultModel, provider.Credential, protocol.WorkModeCode, protocol.PermissionFull
	language.cooldowns = node.cooldowns
	language.credential = model.CredentialCooldownKey(model.Binding{Provider: provider, Config: config, Secret: &key})
	session := diagnosticCommand(t, node, protocol.Command{Kind: "create_session", Data: &protocol.CommandCreateSessionPayload{Config: &config, Project: &project.ID}}).Data.(protocol.Session)
	turn := diagnosticCommand(t, node, protocol.Command{Kind: "submit_turn", Data: protocol.CommandSubmitTurnPayload{
		Session: session.ID, ExpectedRevision: session.Revision, Message: protocol.ConversationInput{Text: "Inspect the fixture images"},
	}}).Data.(protocol.QueuedTurn).ID
	for {
		changed := node.agent.ActivitySignal()
		var run protocol.ConversationRun
		if err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			run, err = store.ReadAgentRun(ctx, db, turn)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if run.FinishedMs != nil {
			if run.Status != protocol.ConversationStatusCompleted {
				t.Fatalf("turn did not recover from tool failures: %+v", run)
			}
			break
		}
		select {
		case <-changed:
		case <-ctx.Done():
			t.Fatal("turn did not settle")
		}
	}
	language.mu.Lock()
	requests := map[string]int{}
	for prompt, times := range language.vision {
		requests[prompt] = len(times)
	}
	throttled := language.vision["throttled"]
	language.mu.Unlock()
	want := map[string]int{
		"upstream": 2, "throttled": 2, "stream_error": model.MainRetries + 1, "truncated": 2, "stalled": 2,
		"active": 1, "oversized": 1, "empty": 4, "empty_recovered": 2, "rejected": 2, "cancelled": 1,
	}
	if !maps.Equal(requests, want) {
		t.Fatalf("vision requests = %v, want %v", requests, want)
	}
	if delay := throttled[1].Sub(throttled[0]); delay < 130*time.Second {
		t.Fatalf("vision retry shortened Retry-After to %v", delay)
	}
	if active := node.cooldowns.InFlight(language.credential); active != 0 {
		t.Fatalf("vision requests left %d active credential slots", active)
	}
	main.mu.Lock()
	defer main.mu.Unlock()
	if len(main.offered) != 2 {
		t.Fatalf("vision retries re-executed the main step: %d calls", len(main.offered))
	}
	for id, want := range map[string]string{
		"upstream": "Recovered", "throttled": "Recovered", "truncated": "Recovered", "stalled": "Recovered", "active": "Still active",
		"stream_error": "Model stream ended before a completion event", "oversized": "vision model response exceeds the size limit",
		"empty": "vision model returned no text", "empty_recovered": "Recovered", "bad_file": "image could not be decoded",
	} {
		if got := main.results[id]; !strings.Contains(got, want) || strings.Contains(got, "Discard me") {
			t.Fatalf("tool response %s = %q, want %q", id, got, want)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	// Each logical request produces one sanitized diagnostic, even when the
	// tool handles the failure and the main conversation continues.
	diagnostic := func(outcome model.RequestOutcome, kind model.FailureKind, attempts, status uint64, class model.UpstreamErrorClass) logging.Fields {
		phase := logging.Completed
		if outcome == model.RequestFailed {
			phase = logging.Failed
		}
		fields := logging.Fields{"area": "agent", "operation": "model_request", "phase": phase, "code": "unavailable",
			"retry_outcome": string(outcome), "reason_code": "model_" + string(kind), "attempts": attempts}
		if status != 0 {
			fields["http_status"], fields["response_format"] = status, "empty"
		}
		if class != "" {
			fields["upstream_error_class"] = string(class)
		}
		return fields
	}
	expected := []logging.Fields{
		diagnostic(model.RequestRecovered, model.Unavailable, 2, http.StatusBadGateway, ""),
		diagnostic(model.RequestRecovered, model.RateLimited, 2, http.StatusTooManyRequests, model.UpstreamErrorRateLimit),
		diagnostic(model.RequestRecovered, model.InvalidResponse, 2, 0, model.UpstreamErrorTruncated),
		diagnostic(model.RequestRecovered, model.Network, 2, 0, model.UpstreamErrorStreamStalled),
		diagnostic(model.RequestRecovered, model.InvalidResponse, 2, 0, ""),
		diagnostic(model.RequestFailed, model.InvalidResponse, 4, 0, ""),
		diagnostic(model.RequestFailed, model.InvalidRequest, 2, http.StatusBadRequest, ""),
		diagnostic(model.RequestFailed, model.InvalidResponse, model.MainRetries+1, 0, model.UpstreamErrorTruncated),
	}
	for _, fields := range observed {
		index := slices.IndexFunc(expected, func(want logging.Fields) bool { return maps.Equal(fields, want) })
		if index == -1 {
			t.Fatalf("unexpected diagnostics: %v", fields)
		}
		expected = slices.Delete(expected, index, index+1)
	}
	if len(expected) != 0 {
		t.Fatalf("missing vision diagnostics: %v", expected)
	}
}

type inspectMediaDiagnosticModel struct {
	fantasy.LanguageModel
	main       *mediaScript
	mu         sync.Mutex
	vision     map[string][]time.Time
	cooldowns  *model.Cooldowns
	credential string
}

func (m *inspectMediaDiagnosticModel) Stream(ctx context.Context, call fantasy.Call) (fantasy.StreamResponse, error) {
	for _, message := range call.Prompt {
		var prompt string
		var image bool
		for _, part := range message.Content {
			switch part := part.(type) {
			case fantasy.TextPart:
				prompt = part.Text
			case fantasy.FilePart:
				image = true
			}
		}
		if !image {
			continue
		}
		if m.cooldowns.InFlight(m.credential) == 0 {
			return nil, fmt.Errorf("vision model was invoked without a credential slot")
		}
		m.mu.Lock()
		m.vision[prompt] = append(m.vision[prompt], time.Now())
		attempt := len(m.vision[prompt])
		m.mu.Unlock()
		if attempt == 2 && (prompt == "upstream" || prompt == "throttled" || prompt == "truncated" || prompt == "stalled" || prompt == "empty_recovered") {
			return func(yield func(fantasy.StreamPart) bool) {
				if yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeTextDelta, Delta: "Recovered"}) {
					yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonStop})
				}
			}, nil
		}
		switch prompt {
		case "upstream":
			return nil, &fantasy.ProviderError{StatusCode: http.StatusBadGateway, Message: "private provider error"}
		case "throttled":
			// The shared cooldown exceeds the per-attempt idle timeout.
			return nil, &fantasy.ProviderError{StatusCode: http.StatusTooManyRequests, Message: "private rate limit", ResponseHeaders: map[string]string{"Retry-After": "130"}}
		case "stream_error":
			return func(yield func(fantasy.StreamPart) bool) {
				yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: io.ErrUnexpectedEOF})
			}, nil
		case "truncated":
			return func(yield func(fantasy.StreamPart) bool) {
				yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeTextDelta, Delta: "Discard me"})
			}, nil
		case "stalled":
			<-ctx.Done()
			return nil, ctx.Err()
		case "active":
			return func(yield func(fantasy.StreamPart) bool) {
				for _, part := range []string{"Still ", "active"} {
					time.Sleep(mediaInspectIdle - time.Second)
					if !yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeTextDelta, Delta: part}) {
						return
					}
				}
				yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonStop})
			}, nil
		case "oversized":
			return func(yield func(fantasy.StreamPart) bool) {
				yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeTextDelta, Delta: strings.Repeat("x", mediaAnswerBytes+1)})
			}, nil
		case "empty", "empty_recovered":
			return func(yield func(fantasy.StreamPart) bool) {
				yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonStop})
			}, nil
		case "rejected":
			return nil, &fantasy.ProviderError{StatusCode: http.StatusBadRequest, Message: "private invalid input"}
		case "cancelled":
			return nil, context.Canceled
		default:
			return nil, fmt.Errorf("unexpected vision request %q", prompt)
		}
	}
	return m.main.Stream(ctx, call)
}
