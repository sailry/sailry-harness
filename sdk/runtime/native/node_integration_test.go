package native_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/fantasy"
	node "github.com/sailry/sailry-harness/sdk/native/node/runtime"
	"github.com/sailry/sailry-harness/sdk/native/process"
	"github.com/sailry/sailry-harness/sdk/native/protocol"
	"github.com/sailry/sailry-harness/sdk/runtime"
	"github.com/sailry/sailry-harness/sdk/runtime/native"
	"github.com/sailry/sailry-harness/sdk/sdktest"
	fixture "github.com/sailry/sailry-harness/sdk/sdktest/protocol"
)

const greeting = "offline-first-123"
const waiting = "offline-wait-456"

type scriptedModel struct {
	fantasy.LanguageModel
	started   chan string
	cancelled chan struct{}
}

func (m *scriptedModel) Stream(ctx context.Context, call fantasy.Call) (fantasy.StreamResponse, error) {
	var prompt strings.Builder
	for _, msg := range call.Prompt {
		for _, part := range msg.Content {
			if text, ok := fantasy.AsMessagePart[fantasy.TextPart](part); ok {
				prompt.WriteString(text.Text)
			}
		}
	}
	input := prompt.String()
	return func(yield func(fantasy.StreamPart) bool) {
		select {
		case m.started <- input:
		case <-ctx.Done():
			return
		}
		if strings.Contains(input, waiting) {
			<-ctx.Done()
			m.cancelled <- struct{}{}
			return
		}
		for _, chunk := range []string{"real ", "node reply"} {
			if !yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeTextDelta, ID: "reply", Delta: chunk}) {
				return
			}
		}
		yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonStop})
	}, nil
}

func TestNativeNodeIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	script := &scriptedModel{started: make(chan string, 4), cancelled: make(chan struct{}, 4)}
	dir := t.TempDir()
	env := process.NewEnvironment([]string{"PATH=/usr/bin:/bin", "HOME=" + dir})
	// No network scope, external providers, MCP processes or telemetry.
	n, err := node.StartWithOptions(ctx, filepath.Join(dir, "profile"), node.Options{
		Environment: &env, MCP: sdktest.MCPOptions(),
		Telemetry: sdktest.TelemetryOptions{Lookup: func(key string) string {
			if key == "SAILRY_TELEMETRY" {
				return "off"
			}
			return ""
		}},
		Model: func(context.Context, sdktest.Binding) (fantasy.LanguageModel, error) { return script, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stop, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		if err := n.Stop(stop); err != nil {
			t.Error(err)
		}
	})
	controller := sdktest.NewLocalClient(n)
	if err := controller.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer controller.Close()
	provider := fixture.DefaultConversationProvider()
	provider.ID, provider.Enabled, provider.Name = fixture.NewProviderID(), true, "Offline fixture"
	provider.Api, provider.Authentication = fixture.ConversationModelApiChatCompletions, fixture.AuthenticationApiKey
	provider.Endpoint, provider.DefaultModel = "http://fixture.invalid/v1", "fixture"
	model := fixture.DefaultConversationModel()
	model.ID, model.Context, model.Output, model.Tools = "fixture", 200000, 8000, true
	provider.Models = []fixture.ConversationModel{model}
	secret := fixture.NewSecret("offline-fixture")
	if _, err := controller.Do(ctx, fixture.Command{Kind: "save_provider", Data: fixture.CommandSaveProviderPayload{Provider: provider, Secret: &secret}}); err != nil {
		t.Fatal(err)
	}
	config := fixture.DefaultSessionConfig()
	config.Provider, config.Model, config.Mode, config.Permission = provider.ID, "fixture", fixture.WorkModeCode, fixture.PermissionAsk
	output, err := controller.Do(ctx, fixture.Command{Kind: "create_session", Data: fixture.CommandCreateSessionPayload{Config: &config}})
	if err != nil {
		t.Fatal(err)
	}
	session := output.Data.(protocol.Session)
	req := runtime.Request{SessionID: session.ID.String(), Model: config.Model, Text: greeting}

	other, err := native.New(n, protocol.NodeID{77})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	err = other.Run(ctx, req, func(runtime.Event) error { return errors.New("unexpected event") })
	var fault *protocol.Fault
	if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodePermissionDenied {
		t.Fatalf("unexpected unauthorized result %T %v", err, err)
	}
	if len(script.started) != 0 {
		t.Fatal("unauthorized call reached the model")
	}

	client, err := native.New(n, n.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	var reply string
	var kinds []string
	var done runtime.Event
	err = client.Run(ctx, req, func(e runtime.Event) error {
		kinds = append(kinds, e.Kind+"/"+e.Name)
		if e.Kind == runtime.Text {
			reply += e.Text
		}
		if e.Kind == runtime.Done {
			done = e
		}
		return nil
	})
	if err != nil || reply != "real node reply" || done.ID == "" || done.Status != "completed" ||
		!slices.Contains(kinds, "update/entry") || !slices.Contains(kinds, "update/run") || kinds[len(kinds)-1] != "done/run" {
		t.Fatalf("events %v text %q status %q error %v", kinds, reply, done.Status, err)
	}
	select {
	case prompt := <-script.started:
		if !strings.Contains(prompt, greeting) {
			t.Fatal("first prompt missing")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	t.Logf("native events %v", kinds)

	req.Text = waiting
	second, interrupt := context.WithCancel(ctx)
	defer interrupt()
	result := make(chan error, 1)
	go func() {
		result <- client.Run(second, req, func(e runtime.Event) error {
			if e.Kind == runtime.Done {
				return errors.New("unexpected completion")
			}
			return nil
		})
	}()
	select {
	case prompt := <-script.started:
		if !strings.Contains(prompt, waiting) || !strings.Contains(prompt, "real node reply") {
			t.Fatal("missing second prompt or prior conversation")
		}
	case err := <-result:
		t.Fatalf("second turn ended early: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	interrupt()
	select {
	case err := <-result:
		if err != context.Canceled {
			t.Fatalf("interrupted turn: %v", err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case <-script.cancelled:
	case <-ctx.Done():
		t.Fatal("model did not observe cancellation")
	}

	// The model context can be cancelled before the final transaction lands.
	// Observe native changes while reading the canonical statuses, without polling.
	updates, err := n.Subscribe(ctx, n.ID(), protocol.Topic{Kind: "node"})
	if err != nil {
		t.Fatal(err)
	}
	defer updates.Close()
	for {
		out, err := controller.Do(ctx, protocol.Command{Kind: "read_conversation", Data: protocol.CommandReadConversationPayload{Session: session.ID, Limit: 10}})
		if err != nil {
			t.Fatal(err)
		}
		runs := out.Data.(protocol.ConversationHistory).Page.Runs
		if len(runs) != 2 {
			t.Fatalf("got %d submitted turns, want 2", len(runs))
		}
		var completed, cancelled bool
		for _, r := range runs {
			if r.Turn.String() == done.ID {
				completed = r.Status == protocol.ConversationStatusCompleted
			} else {
				cancelled = r.Status == protocol.ConversationStatusCancelled
			}
		}
		if completed && cancelled {
			return
		}
		if _, err := updates.Next(ctx); err != nil {
			t.Fatalf("stored statuses %s and %s: %v", runs[0].Status, runs[1].Status, err)
		}
	}
}
