//go:build integration && !sailry_no_computer

package node

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/fantasy"
	hostassembly "github.com/sailry/sailry-harness/internal/assembly/host"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Use the ordinary deferred tool entry point, including discovery. No
// artificial latency: the measured difference is local turn processing.
type sequenceModel struct {
	fantasy.LanguageModel
	width    int
	refs     []string
	requests atomic.Int32
}

func (m *sequenceModel) Stream(_ context.Context, req fantasy.Call) (fantasy.StreamResponse, error) {
	n := int(m.requests.Add(1))
	if n == 2 {
		names := callableTools(req)
		if !slices.Contains(names, "desktop_click") || !slices.Contains(names, "desktop_get") || slices.Contains(names, "desktop_batch") {
			return nil, fmt.Errorf("unexpected desktop discovery: %v", names)
		}
	}
	return func(yield func(fantasy.StreamPart) bool) {
		start := (n - 2) * m.width
		switch {
		case n == 1:
			yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeToolCall, ID: "discover", ToolCallName: "tool_search", ToolCallInput: `{"query":"select:desktop_click,desktop_get"}`})
		case start < len(m.refs):
			for i := start; i < min(start+m.width, len(m.refs)); i++ {
				name := "desktop_get"
				if i == 0 {
					name = "desktop_click"
				}
				args := fmt.Sprintf(`{"name":%q,"arguments":{"ref_id":%q}}`, name, m.refs[i])
				if !yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeToolCall, ID: fmt.Sprintf("op%d", i), ToolCallName: "call_tool", ToolCallInput: args}) {
					return
				}
			}
		default:
			yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeTextDelta, ID: "done", Delta: "Done"})
		}
		yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonStop})
	}, nil
}

func TestComputerSequenceMCP(t *testing.T) {
	helpers, helper := buildComputerHelper(t)
	t.Setenv("SAILRY_HELPERS_DIR", helpers)
	helperGrants(t, helper, "granted", "granted")
	var script atomic.Pointer[sequenceModel]
	n, err := StartWithOptions(t.Context(), filepath.Join(t.TempDir(), "profile"), Options{
		Assembly: hostassembly.Harness(), Model: func(context.Context, model.Binding) (fantasy.LanguageModel, error) { return script.Load(), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Stop(context.Background())
	enableNativeComputer(t, n)
	provider := seedFixtureModelProvider(t, n)
	config := protocol.DefaultSessionConfig()
	config.Provider, config.Model, config.Mode, config.Permission = provider.ID, "fixture", protocol.WorkModeCode, protocol.PermissionAsk
	start := protocol.DefaultConversationStart()
	start.Config, start.Title, start.Execution = &config, "Computer sequence", protocol.ConversationExecutionModel
	start.Message = protocol.ConversationInput{Text: "Check the synthetic button and inspect the simulated screen"}
	run := func(width int, refs []string, want []string, success int) time.Duration {
		t.Helper()
		m := &sequenceModel{width: width, refs: refs}
		script.Store(m)
		before := len(helperCalls(t, helper, "tool "))
		began := time.Now()
		id := runAndApproveSession(t, n, start)
		elapsed := time.Since(began)
		if got := helperCalls(t, helper, "tool ")[before:]; !slices.Equal(got, want) {
			t.Fatalf("helper executed %v, want %v", got, want)
		}
		if got := int(m.requests.Load()); got != 2+(len(refs)+width-1)/width {
			t.Fatalf("unexpected model requests: %d", got)
		}
		if err := n.profile.Store.Node.Read(t.Context(), func(db *sql.Conn) error {
			state, err := store.LoadAgentState(t.Context(), db, id)
			if err != nil {
				return err
			}
			var count int
			for _, rec := range state.Records {
				if msg := rec.Message(); msg != nil {
					for _, block := range msg.Content {
						resp, ok := block.Data.(*canonical.ToolResponse)
						if !ok || resp.ID == "discover" {
							continue
						}
						if resp.ID != fmt.Sprintf("op%d", count) || (resp.Status == canonical.ToolSuccess) != (count < success) {
							return fmt.Errorf("unexpected receipt %d: %+v", count, resp)
						}
						count++
					}
				}
			}
			if count != len(refs) {
				return fmt.Errorf("got %d receipts for %d calls", count, len(refs))
			}
			history, err := store.ReadConversation(t.Context(), db, id, nil, 100)
			if err == nil && len(history.Page.Approvals) != len(want) {
				return fmt.Errorf("unexpected approvals: %v", history.Page.Approvals)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return elapsed
	}
	run(4, []string{"button", "stale", "skip"}, []string{"tool desktop_click button", "tool desktop_get stale"}, 1)
	run(5, []string{"button", "1", "2", "3", "4"}, nil, 0)
	refs := []string{"button", "left", "middle", "right"}
	want := []string{"tool desktop_click button", "tool desktop_get left", "tool desktop_get middle", "tool desktop_get right"}
	var separate, ordered []time.Duration
	for i := range 6 {
		for _, width := range [2]int{1 + 3*(i%2), 4 - 3*(i%2)} {
			elapsed := run(width, refs, want, 4)
			if width == 1 {
				separate = append(separate, elapsed)
			} else {
				ordered = append(ordered, elapsed)
			}
		}
	}
	t.Logf("four calls, four approvals; six model requests vs three (discovery and answer included); separate=%v ordered=%v", separate, ordered)
}
