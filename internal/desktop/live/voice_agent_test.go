package live

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestVoiceAgentTurn(t *testing.T) {
	for _, scenario := range []string{"stream", "interrupt", "late receipt", "foreign receipt"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { testVoiceTurn(t, scenario) })
		})
	}
}

func voiceFixture(t *testing.T, scenario string) (*conversationActions, *callbackTestTransport, protocol.TurnID) {
	node, id, provider, turn := protocol.NodeID{1}, protocol.SessionID{2}, protocol.ProviderID{3}, protocol.TurnID{4}
	session := protocol.DefaultSession()
	session.ID, session.Revision = id, 1
	config := protocol.DefaultSessionConfig()
	config.Provider, config.Model, config.Mode, config.Permission = provider, "fixture", protocol.WorkModeCode, protocol.PermissionAsk
	config.Effort = protocol.Effort{Kind: "default"}
	session.Config = config
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = node
	snapshot.Sessions = []protocol.Session{session}
	snapshot.Providers = []protocol.ConversationProvider{{ID: provider, Revision: 1, Enabled: true, Name: "Fixture", Api: "responses", Authentication: "api_key", Models: []protocol.ConversationModel{{ID: "fixture", DefaultEffort: config.Effort}}}}
	history := protocol.DefaultConversationSnapshot()
	history.Node, history.Sequence, history.Page.Session, history.Page.Revision = node, 1, id, 1
	transport := &callbackTestTransport{conversationTestTransport: conversationTestTransport{snapshot: snapshot}, history: &conversationTestSubscription{updates: make(chan protocol.Update, 4), closed: make(chan struct{})}}
	transport.history.updates <- protocol.Update{Kind: "conversation_snapshot", Data: history}
	transport.handle = func(req protocol.Request) (link.Response, bool) {
		switch req.Command.Kind {
		case "submit_turn":
			ack := protocol.DefaultQueuedTurn()
			ack.ID, ack.Session, ack.Request, ack.Kind, ack.Config = turn, id, req.ID, protocol.ConversationRunKindTask, config
			if scenario == "foreign receipt" {
				ack.Request = protocol.NewRequestID()
			}
			return link.Response{Output: protocol.Output{Kind: "queued_turn", Data: ack}}, true
		case "stop_turn":
			return link.Response{Output: protocol.Output{Kind: "accepted"}}, true
		}
		return link.Response{}, false
	}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	controller := client.New(transport)
	if err := controller.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })
	release, err := controller.WatchRecentConversation(ctx, id, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	synctest.Wait()
	cv := &viewmodel.Conversation{Node: node.String(), ID: id.String()}
	r := &Runtime{controller: controller, ctx: ctx, busy: map[string]bool{}, uncertain: map[string]protocol.Request{}, composerBases: map[*composer.State]protocol.SessionConfig{}, Preferences: preferences.Open(t.TempDir() + "/preferences.json"), App: shell.NewLive(&viewmodel.Data{Unassigned: []*viewmodel.Conversation{cv}, Workspace: &viewmodel.Workspace{}})}
	comp := r.App.Composer(cv.ID)
	r.applyComposer(comp, config)
	comp.Draft = "unfinished keyboard draft"
	comp.Attachments = []*composer.Attachment{{Name: "private.png", Status: composer.Preparing}}
	comp.References = []composer.Reference{{ID: "private.txt", Kind: composer.File}}
	return &conversationActions{r: r, cv: cv, comp: comp}, transport, turn
}

func testVoiceTurn(t *testing.T, scenario string) {
	actions, transport, turn := voiceFixture(t, scenario)
	r, comp := actions.r, actions.comp
	ctx, node, id := r.ctx, transport.snapshot.Node, transport.snapshot.Sessions[0].ID
	original := composerFingerprint(comp)
	agent := actions.voiceAgent()
	tester := mountRuntimeTest(t, func(c *ui.Context) {
		runtimeTestFrame(func() {
			drainRuntimeQueue(r, c)
		})
	}, 480, 320, 1, "", ui.TesterOptions{})
	agentCtx, interrupt := context.WithCancel(ctx)
	defer interrupt()
	result := make(chan error, 1)
	var deltas []string
	go func() {
		result <- agent(agentCtx, "voice input", func(delta string) error { deltas = append(deltas, delta); return nil })
	}()
	synctest.Wait()
	tester.Frame()
	synctest.Wait()
	if scenario == "late receipt" {
		interrupt()
		synctest.Wait()
	}
	tester.Frame()
	synctest.Wait()
	if scenario == "stream" || scenario == "interrupt" {
		sequence := uint64(1)
		frame := func(kind string, data any) {
			sequence++
			transport.history.updates <- protocol.Update{Kind: "conversation_frame", Data: protocol.ConversationFrame{Node: node, Session: id, Sequence: sequence, Change: protocol.ConversationChange{Kind: kind, Data: data}}}
			synctest.Wait()
		}
		run := protocol.ConversationRun{Session: id, Turn: turn, Kind: "task", Status: "running", Sequence: 1, Revision: 1}
		frame("run", run)
		draft := protocol.ConversationDraft{ID: "answer", Turn: turn, Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Hello"}}}
		frame("delta", draft)
		if scenario == "interrupt" {
			interrupt()
			synctest.Wait()
		} else {
			frame("entry", protocol.ConversationEntry{ID: draft.ID, Turn: turn, Sequence: 1, Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Hello world"}}})
			run.Status = protocol.ConversationStatusCompleted
			frame("run", run)
		}
	}
	for range 3 {
		tester.Frame()
		synctest.Wait()
	}
	select {
	case err := <-result:
		if scenario == "stream" && (err != nil || !slices.Equal(deltas, []string{"Hello", " world"})) {
			t.Fatalf("stream = %v, %v", deltas, err)
		}
		if scenario == "foreign receipt" && !errors.Is(err, errVoiceSession) {
			t.Fatalf("foreign receipt = %v", err)
		}
		if (scenario == "late receipt" || scenario == "interrupt") && !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel = %v", err)
		}
	default:
		t.Fatalf("agent did not finish: requests=%v, deltas=%v", len(transport.requests), deltas)
	}
	if composerFingerprint(comp) != original {
		t.Fatal("voice input changed the draft")
	}
	var sent, stops int
	for _, request := range transport.requests {
		switch request.Command.Kind {
		case "submit_turn":
			sent++
			submitted := request.Command.Data.(protocol.CommandSubmitTurnPayload)
			if submitted.Session != id || submitted.Message.Text != "voice input" || len(submitted.Message.References) != 0 || len(submitted.Message.Attachments) != 0 {
				t.Fatalf("incorrect submission: %+v", submitted)
			}
		case "stop_turn":
			stops++
			if request.Command.Data.(protocol.CommandStopTurnPayload).Turn != turn {
				t.Fatal("stopped an unrelated turn")
			}
		}
	}
	if sent != 1 || stops > 1 || (stops == 1) != (scenario == "interrupt" || scenario == "late receipt") {
		t.Fatalf("submitted=%d stopped=%d", sent, stops)
	}
}

func TestVoiceAgentFiltersTranscript(t *testing.T) {
	session, turn := protocol.SessionID{1}, protocol.TurnID{2}
	part := func(text string) []protocol.ConversationPart {
		return []protocol.ConversationPart{{Kind: "text", Data: text}}
	}
	snap := protocol.ConversationSnapshot{Page: protocol.ConversationPage{Session: session, Entries: []protocol.ConversationEntry{
		{Author: "user", Turn: turn, Parts: part("question")},
		{Author: "assistant", Turn: protocol.TurnID{3}, Parts: part("unrelated")},
		{Author: "assistant", Turn: turn, Parts: []protocol.ConversationPart{{Kind: "reasoning", Data: "private"}, {Kind: "text", Data: "response"}}},
	}}, Drafts: []protocol.ConversationDraft{{Turn: turn, Author: "assistant", Parts: part("more")}}}
	if text, done, err := voiceReply(snap, session, turn); err != nil || done || text != "response\nmore" {
		t.Fatalf("voice reply = %q %t %v", text, done, err)
	}
}
