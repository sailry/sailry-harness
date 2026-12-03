//go:build integration

package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/fantasy"
	hostassembly "github.com/sailry/sailry-harness/internal/assembly/host"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type screenQueueModel struct {
	fantasy.LanguageModel
	first, second, files *harnessToolScript
	release              <-chan struct{}
}

func (m *screenQueueModel) Stream(ctx context.Context, call fantasy.Call) (fantasy.StreamResponse, error) {
	script := m.first
	for _, message := range call.Prompt {
		for _, part := range message.Content {
			text, ok := fantasy.AsMessagePart[fantasy.TextPart](part)
			if !ok {
				continue
			}
			switch {
			case strings.Contains(text.Text, "SECOND-SCREEN"):
				script = m.second
			case strings.Contains(text.Text, "PARALLEL-FILES"):
				script = m.files
			}
		}
	}
	if script == m.first {
		for _, message := range call.Prompt {
			for _, part := range message.Content {
				if result, ok := fantasy.AsMessagePart[fantasy.ToolResultPart](part); ok && strings.HasPrefix(result.ToolCallID, "harness-call-") {
					select {
					case <-ctx.Done():
						return nil, ctx.Err()
					case <-m.release:
					}
				}
			}
		}
	}
	return script.Stream(ctx, call)
}

// The helper is a real MCP subprocess with a simulated screen. Both turns use
// the native module; neither a pointer nor any application window is controlled.
func TestScreenWaitsAcrossAgentTurnsWhileFileToolsRun(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	helpers, helper := buildComputerHelper(t)
	t.Setenv("SAILRY_HELPERS_DIR", helpers)
	helperGrants(t, helper, "granted", "granted")
	gate := make(chan struct{})
	modelScript := &screenQueueModel{
		first:   &harnessToolScript{calls: [][2]string{{"desktop_snapshot", `{"ref_id":"first"}`}}},
		second:  &harnessToolScript{calls: [][2]string{{"desktop_snapshot", `{"ref_id":"second"}`}}},
		files:   &harnessToolScript{calls: [][2]string{{"run_command", `{"command":"cat fixture.txt","timeout_ms":5000}`}}},
		release: gate,
	}
	n, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{
		Assembly: hostassembly.Harness(),
		Model:    func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return modelScript, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Stop(context.Background())
	defer cancel()
	enableNativeComputer(t, n)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "fixture.txt"), []byte("parallel file read verified"), 0600); err != nil {
		t.Fatal(err)
	}
	project := commandFixture(t, n, protocol.Command{Kind: "create_project", Data: protocol.ProjectsDraft{Name: "Screen acceptance", Path: root, Source: protocol.ProjectsSource{Kind: "local"}, Appearance: protocol.DefaultProjectsAppearance()}}).Data.(protocol.Project)
	provider := seedFixtureModelProvider(t, n)
	config := protocol.DefaultSessionConfig()
	config.Provider, config.Model, config.Mode, config.Permission = provider.ID, provider.DefaultModel, protocol.WorkModeCode, protocol.PermissionFull
	start := func(text string) protocol.Session {
		s := commandFixture(t, n, protocol.Command{Kind: "create_session", Data: protocol.CommandCreateSessionPayload{Project: &project.ID, Config: &config}}).Data.(protocol.Session)
		commandFixture(t, n, protocol.Command{Kind: "submit_turn", Data: protocol.CommandSubmitTurnPayload{Session: s.ID, ExpectedRevision: s.Revision, Message: protocol.ConversationInput{Text: text}}})
		return s
	}
	wait := func(what string, check func() bool) {
		t.Helper()
		for !check() {
			select {
			case <-ctx.Done():
				t.Fatalf("waiting for %s: %v", what, ctx.Err())
			case <-time.After(20 * time.Millisecond):
			}
		}
	}
	complete := func(id protocol.SessionID) bool {
		var history protocol.ConversationHistory
		err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var e error
			history, e = store.ReadConversation(ctx, db, id, nil, 10)
			return e
		})
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(history.Page.Runs, func(r protocol.ConversationRun) bool { return r.Status == protocol.ConversationStatusCompleted })
	}
	first := start("FIRST-SCREEN")
	wait("the first screen call", func() bool { return len(helperCalls(t, helper, "tool desktop_snapshot first")) == 1 })
	second := start("SECOND-SCREEN")
	wait("the second turn's queue notice", func() bool {
		sub, err := n.subscribeConversation(ctx, second.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer sub.Close()
		update, err := sub.Next(ctx)
		if err != nil {
			t.Fatal(err)
		}
		snap, ok := dispatchPayload[protocol.ConversationSnapshot](update.Data)
		if !ok {
			t.Fatalf("invalid snapshot %T", update.Data)
		}
		body, _ := json.Marshal(snap.Drafts)
		return strings.Contains(string(body), "computer_screen_wait")
	})
	files := start("PARALLEL-FILES")
	wait("the parallel file command", func() bool { return complete(files.ID) })
	modelScript.files.mu.Lock()
	output := strings.Join(modelScript.files.results, " ")
	modelScript.files.mu.Unlock()
	if !strings.Contains(output, "parallel file read verified") || len(helperCalls(t, helper, "tool desktop_snapshot second")) != 0 {
		t.Fatalf("unexpected parallel command output or premature screen call: %s", output)
	}
	close(gate)
	wait("both settled turns", func() bool { return complete(second.ID) && complete(first.ID) })
	if calls := helperCalls(t, helper, "tool desktop_snapshot "); !slices.Equal(calls, []string{"tool desktop_snapshot first", "tool desktop_snapshot second"}) {
		t.Fatal(calls)
	}
}
