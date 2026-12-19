package engine

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/feed"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/agent/observation"
	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestResponsesObservationHandoffAndRestart(t *testing.T) {
	t.Parallel()
	response, err := os.ReadFile("../model/testdata/responses-text.sse")
	if err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/v1/responses" {
			writer.WriteHeader(http.StatusNotFound)
			return
		}
		if _, err := io.Copy(io.Discard, request.Body); err != nil {
			t.Error(err)
			return
		}
		requests.Add(1)
		writer.Header().Set("Content-Type", "text/event-stream")
		_, _ = writer.Write(response)
	}))
	t.Cleanup(server.Close)
	f := newFixture(t, nil)
	if err := f.db.Node.Write(f.ctx, func(db *sql.Conn) error {
		_, err := db.ExecContext(f.ctx, `UPDATE providers SET body=json_set(body,'$.provider.api','responses','$.provider.endpoint',?1)`, server.URL+"/v1")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.r.model = model.New
	f.r.nativeSkills = []operations.NativeSkillPackage{{
		Package: "fixture", Skills: []protocol.PluginSkill{{Name: "inspect", Description: "Inspect a fixture", Path: "skills/inspect/SKILL.md"}},
		Tree: fstest.MapFS{"skills/inspect/SKILL.md": {Data: []byte("Fixture instructions")}},
	}}
	f.r.responsesCheckpoint = observation.NewResponsesCheckpoint(f.r.profile, [32]byte{1})
	finished := make(chan struct{})
	gate, release := context.WithCancel(f.ctx)
	defer release()
	var turns atomic.Int32
	f.r.afterTurn = func(context.Context, *store.AgentInvocation, protocol.ConversationRun, TurnObservation) {
		if turns.Add(1) == 1 {
			close(finished)
			<-gate.Done()
		}
	}
	readObservation := func(turn protocol.TurnID) *protocol.ConversationObservationRequest {
		t.Helper()
		var observation *protocol.ConversationObservationRequest
		for _, record := range f.state().Records {
			if execution := record.Metadata.Execution; record.Turn == turn && execution != nil && execution.Observation != nil {
				if observation != nil {
					t.Fatal("expected exactly one persisted request for the turn")
				}
				observation = execution.Observation
			}
		}
		if observation == nil || len(observation.Attempts) != 1 {
			t.Fatal("missing persisted attempt")
		}
		return observation
	}

	f.start()
	first := f.submit("Initial request")
	select {
	case <-finished:
	case <-f.ctx.Done():
		t.Fatal("first execution did not settle")
	}
	firstObservation := readObservation(first)
	if skillsEnabled {
		var found bool
		for _, c := range firstObservation.Attempts[0].Categories {
			if c.Kind == protocol.ConversationObservationCategoryKindSkills && c.Characters != nil && *c.Characters > 0 {
				found = true
			}
		}
		if !found {
			t.Fatal("the skill catalog was not attributed separately")
		}
	}
	if firstObservation.Attempts[0].ResponsesBoundary != nil {
		t.Fatal("first attempt has no predecessor")
	}
	// Start and finish the next turn while the first worker is still unwinding.
	second := f.submit("Follow-up request")
	f.waitRun(second, protocol.ConversationStatusCompleted)
	secondObservation := readObservation(second)
	boundary := secondObservation.Attempts[0].ResponsesBoundary
	if boundary == nil || boundary.AfterRestart || boundary.PreviousTurn != first || boundary.PreviousRequestID != firstObservation.ID || boundary.PreviousAttempt != 1 || boundary.PreviousCachedInput == nil || *boundary.PreviousCachedInput != 8 {
		t.Fatalf("persisted cross-turn boundary = %+v", boundary)
	}
	var userAdded, assistantAdded bool
	for _, change := range boundary.InputChanges {
		if change.Added.Items > 0 && change.Added.Bytes > 0 {
			userAdded = userAdded || change.Kind == protocol.ConversationResponsesInputUser
			assistantAdded = assistantAdded || change.Kind == protocol.ConversationResponsesInputAssistant
		}
	}
	if !userAdded || !assistantAdded {
		t.Fatalf("follow-up omitted the added user and assistant item sizes: %+v", boundary.InputChanges)
	}

	prior := f.r
	release()
	prior.Stop()
	prior.SaveResponsesCheckpoint()
	records := f.state().Records
	current := protocol.NewTurnID()
	if got := restartPredecessor(records, current); got == nil || got.ID != secondObservation.ID {
		t.Fatal("latest record is not the last observed response")
	}
	for _, scenario := range []string{"deleted reply", "interrupted", "another turn", "current attempt", "hidden"} {
		history := append([]canonical.Record(nil), records...)
		for i := range history {
			exec := history[i].Metadata.Execution
			if exec == nil || exec.Observation == nil || exec.Observation.ID != secondObservation.ID {
				continue
			}
			switch scenario {
			case "deleted reply":
				history[i].Metadata.Execution = nil
			case "interrupted":
				m := *history[i].Message()
				m.Finish = new(canonical.Interrupted)
				history[i].Data = &m
			case "another turn", "current attempt":
				extra := history[i]
				extra.Turn = protocol.NewTurnID()
				if scenario == "current attempt" {
					extra.Turn = current
				}
				history = append(history, extra)
			case "hidden":
				history[i].Metadata.Runtime = &canonical.Runtime{AgentVisible: false}
			}
			break
		}
		if restartPredecessor(history, current) != nil {
			t.Fatalf("used a stale predecessor: %s", scenario)
		}
	}
	f.r = New(f.db.Node, f.node, prior.profile, feed.New(f.node), prior.publish, Options{Clock: prior.clock, Model: model.New, NativeSkills: prior.nativeSkills, ResponsesCheckpoint: observation.NewResponsesCheckpoint(prior.profile, [32]byte{1})})
	if err := f.r.Recover(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.start()
	third := f.submit("Request after restart")
	f.waitRun(third, protocol.ConversationStatusCompleted)
	if got := readObservation(third).Attempts[0].ResponsesBoundary; got == nil || !got.AfterRestart || got.PreviousTurn != second || got.PreviousRequestID != secondObservation.ID || got.SharedInputItems != got.PreviousInputItems || got.SharedInputItems == 0 || !got.ToolsEqual || !got.CacheOptionsEqual || got.Transport == nil || !got.Transport.RouteEqual || !got.Transport.AffinityEqual || requests.Load() != 3 {
		t.Fatalf("restart comparison = %+v, requests = %d", got, requests.Load())
	}
	if got := readObservation(second).Attempts[0].ResponsesBoundary; got == nil || got.PreviousRequestID != firstObservation.ID {
		t.Fatal("runtime restart lost the persisted comparison")
	}

	// Simulate an exit that never reached the clean checkpoint stage.
	prior = f.r
	prior.Stop()
	f.r = New(f.db.Node, f.node, prior.profile, feed.New(f.node), prior.publish, Options{Clock: prior.clock, Model: model.New, NativeSkills: prior.nativeSkills, ResponsesCheckpoint: observation.NewResponsesCheckpoint(prior.profile, [32]byte{1})})
	if err := f.r.Recover(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.start()
	fourth := f.submit("No clean handoff")
	f.waitRun(fourth, protocol.ConversationStatusCompleted)
	if readObservation(fourth).Attempts[0].ResponsesBoundary != nil || requests.Load() != 4 {
		t.Fatal("runtime restart invented a predecessor or replayed a request")
	}
}
