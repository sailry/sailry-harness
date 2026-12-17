//go:build integration && (darwin || linux || windows) && !sailry_no_browser

package node

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"path/filepath"
	"testing"
	"time"

	"charm.land/fantasy"
	hostassembly "github.com/sailry/sailry-harness/internal/assembly/host"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/node/externalbrowser/tabbridge"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Exercise real Node admission, extension framing and cancellation without
// installing anything in a personal browser.
func TestExternalBrowserNodeIntegration(t *testing.T) {
	entered := make(chan struct{})
	tool := func(name string) string { return operations.Alias("external-browser", name) }
	worker := &mediaScript{results: map[string]string{}, steps: [][][3]string{
		{{"discover", "tool_search", `{"query":"select:` + tool("browser_navigate") + `"}`}},
		{{"slow", tool("browser_navigate"), `{"url":"https://site.test/slow"}`}},
	}}
	profile, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	profile = filepath.Join(profile, "profile")
	environment := process.NewEnvironment([]string{"PATH=/usr/bin:/bin"})
	node, err := StartWithOptions(t.Context(), profile, Options{
		Assembly: hostassembly.Harness(), Environment: &environment, Model: func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return worker, nil },
		Process: process.Options{After: func(time.Duration) <-chan time.Time { return make(chan time.Time) }, Run: func(context.Context, process.Launch, func(protocol.ProcessOutputOutputStream, []byte), <-chan []byte) (protocol.ProcessCompletion, error) {
			return protocol.ProcessCompletion{}, errors.New("browser integration must not launch a process through the process service")
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	defer func() {
		if !stopped {
			_ = node.Stop(context.Background())
		}
	}()
	settled := func(what string, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); !done(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s, sessions %v", what, node.externalBrowser.Sessions())
			}
		}
	}
	extCfg := commandFixture(t, node, protocol.Command{Kind: "read_external_browser_settings"}).Data.(protocol.ExternalBrowserSettings)
	commandFixture(t, node, protocol.Command{Kind: "save_external_browser_settings", Data: protocol.ExternalBrowserSettings{Revision: extCfg.Revision, Enabled: true}})
	secret := protocol.NewSecret("browser-key")
	provider := protocol.DefaultConversationProvider()
	provider.ID, provider.Name, provider.Enabled = protocol.NewProviderID(), "Browser fixture", true
	provider.Api, provider.Authentication, provider.Endpoint, provider.DefaultModel = protocol.ConversationModelApiChatCompletions, protocol.AuthenticationApiKey, "http://127.0.0.1:1/v1", "worker"
	entry := protocol.DefaultConversationModel()
	entry.ID, entry.Context, entry.Output, entry.Tools, entry.CustomCapabilities = "worker", 32000, 8000, true, true
	provider.Models = append(provider.Models, entry)
	commandFixture(t, node, protocol.Command{Kind: "save_provider", Data: protocol.CommandSaveProviderPayload{Provider: provider, Secret: &secret}})
	create := func() protocol.Session {
		t.Helper()
		config := protocol.DefaultSessionConfig()
		config.Provider, config.Model, config.Mode, config.Permission = provider.ID, "worker", protocol.WorkModeCode, protocol.PermissionFull
		return commandFixture(t, node, protocol.Command{Kind: "create_session", Data: protocol.CommandCreateSessionPayload{Config: &config}}).Data.(protocol.Session)
	}
	use := func(session protocol.Session, action protocol.ExternalBrowserAction, arguments string) map[string]any {
		t.Helper()
		output := commandFixture(t, node, protocol.Command{Kind: "use_external_browser", Data: &protocol.CommandUseExternalBrowserPayload{
			Session: session.ID, Worktree: session.Worktree, Action: action, Arguments: json.RawMessage(arguments)}})
		body, err := json.Marshal(output.Data)
		if err != nil {
			t.Fatal(err)
		}
		var data map[string]any
		if output.Kind != "external_browser" || json.Unmarshal(body, &data) != nil {
			t.Fatalf("output = %s %s", output.Kind, body)
		}
		return data
	}

	pair := func(session protocol.Session) (*io.PipeReader, *io.PipeWriter, chan struct{}) {
		t.Helper()
		out := use(session, protocol.ExternalBrowserActionSwitchWindow, `{"handle":"background-tabs"}`)
		code := out["result"].(map[string]any)["pair_code"]
		input, send := io.Pipe()
		receive, output := io.Pipe()
		done := make(chan struct{})
		t.Cleanup(func() { send.Close(); receive.Close() })
		go func() {
			defer close(done)
			defer output.Close()
			defer input.Close()
			_ = tabbridge.Host(tabbridge.Origin, input, output)
		}()
		if err := tabbridge.Write(send, map[string]any{"code": code, "control": true, "background": true}); err != nil {
			t.Fatal(err)
		}
		var ack struct{ Paired bool }
		if tabbridge.Read(receive, &ack) != nil || !ack.Paired {
			t.Fatal("extension pairing failed")
		}
		return receive, send, done
	}
	first := create()
	receive, send, disconnected := pair(first)
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 20, 10))); err != nil {
		t.Fatal(err)
	}
	go func() {
		var command struct {
			ID     int
			Action string
		}
		if tabbridge.Read(receive, &command) != nil || command.Action != "screenshot" {
			send.Close()
			return
		}
		_ = tabbridge.Write(send, map[string]any{"id": command.ID, "result": map[string]any{"base64_image": base64.StdEncoding.EncodeToString(pic.Bytes())}})
	}()
	shot := use(first, protocol.ExternalBrowserActionScreenshot, `{}`)
	if data, ok := shot["inline_data"].([]any); !ok || len(data) != 1 || shot["result"].(map[string]any)["width"] != float64(20) {
		t.Fatal("missing inline screenshot")
	}
	// Removing the conversation closes its browser.
	commandFixture(t, node, protocol.Command{Kind: "remove_session", Data: protocol.CommandRemoveSessionPayload{Session: first.ID, ExpectedRevision: first.Revision}})
	settled("removed session kept its browser", func() bool { return len(node.externalBrowser.Sessions()) == 0 })

	// Stopping a turn in the middle of a browser call closes the browser.
	select {
	case <-disconnected:
	case <-time.After(time.Second):
		t.Fatal("extension port not closed")
	}
	second := create()
	page, _, _ := pair(second)
	go func() {
		var command struct{ Action string }
		if tabbridge.Read(page, &command) == nil && command.Action == "navigate" {
			close(entered)
		}
	}()
	commandFixture(t, node, protocol.Command{Kind: "submit_turn", Data: protocol.CommandSubmitTurnPayload{
		Session: second.ID, ExpectedRevision: second.Revision, Message: protocol.ConversationInput{Text: "Open the slow page"},
	}})
	select {
	case <-entered:
	case <-time.After(60 * time.Second):
		t.Fatalf("turn never reached the browser; results %v", worker.results)
	}
	read := func() protocol.ConversationHistory {
		t.Helper()
		var history protocol.ConversationHistory
		if err := node.profile.Store.Node.Read(t.Context(), func(db *sql.Conn) error {
			var err error
			history, err = store.ReadConversation(t.Context(), db, second.ID, nil, 100)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return history
	}
	history := read()
	if len(history.Page.Runs) != 1 {
		t.Fatalf("runs = %+v", history.Page.Runs)
	}
	commandFixture(t, node, protocol.Command{Kind: "stop_turn", Data: protocol.CommandStopTurnPayload{Turn: history.Page.Runs[0].Turn}})
	settled("stopped turn kept its browser", func() bool {
		return read().Page.Runs[0].Status == protocol.ConversationStatusCancelled && len(node.externalBrowser.Sessions()) == 0
	})

	// Stopping the Node closes every remaining browser.
	third := create()
	_, _, stopping := pair(third)
	stopped = true
	if err := node.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stopping:
	case <-time.After(time.Second):
		t.Fatal("extension port survived shutdown")
	}
}
