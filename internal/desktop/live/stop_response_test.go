package live

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestLongHistoryStopBeforeAcknowledgement(t *testing.T) {
	id := protocol.SessionID{1}
	snapshot := protocol.DefaultConversationSnapshot()
	snapshot.Node, snapshot.Sequence = protocol.NodeID{1}, 1
	page := &snapshot.Page
	page.Session, page.Revision = id, 1
	const count = 1000
	for i := 1; i <= count; i++ {
		turn := protocol.TurnID{byte(i), byte(i >> 8)}
		start, end := int64(2*i), int64(2*i+1)
		page.Runs = append(page.Runs, protocol.ConversationRun{Session: id, Turn: turn, Sequence: uint64(i), Revision: 1, Kind: protocol.ConversationRunKindTask, Status: protocol.ConversationStatusCompleted, StartedMs: &start, FinishedMs: &end})
		for _, author := range []string{"user", "assistant"} {
			page.Entries = append(page.Entries, protocol.ConversationEntry{ID: fmt.Sprintf("%d/%s", i, author), Turn: turn, Sequence: uint64(len(page.Entries) + 1), Author: author, Parts: []protocol.ConversationPart{{Kind: "text", Data: "Message"}}})
		}
	}
	run := &page.Runs[count-1]
	run.Status, run.FinishedMs = protocol.ConversationStatusRunning, nil
	for i := range 256 {
		key := fmt.Sprintf("inspect-%d", i)
		page.Entries = append(page.Entries, protocol.ConversationEntry{ID: key, Turn: run.Turn, Sequence: uint64(len(page.Entries) + 1), Author: "assistant", Parts: []protocol.ConversationPart{transcriptTool(key, "read_file")}})
		page.Entries = append(page.Entries, protocol.ConversationEntry{ID: key + "-result", Turn: run.Turn, Sequence: uint64(len(page.Entries) + 1), Author: "tool", Parts: []protocol.ConversationPart{transcriptResult(key, "read_file")}})
	}
	r, cv, transport, publish := watchCallbackTranscript(t, snapshot)
	r.initAttachments()
	defer r.closeAttachments()
	sent := make(chan protocol.TurnID, 4)
	answers := make(chan link.Response, 4)
	defer close(answers)
	transport.handle = func(req protocol.Request) (link.Response, bool) {
		if req.Command.Kind != "stop_turn" {
			return link.Response{}, false
		}
		sent <- req.Command.Data.(protocol.CommandStopTurnPayload).Turn
		return <-answers, true
	}
	comp := r.App.Composer(cv.ID)
	var actions *conversationActions
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		actions = &conversationActions{r: r, c: c, cv: cv, comp: comp}
		ctx := &composer.Context{}
		r.App.BindSession(cv.ID, func() {
			r.beginConversationFrame()
			defer r.finishConversationFrame()
			r.conversationSeen[id] = true
			state, _ := r.conversationState(id)
			r.projectWatchedConversation(c, cv, id, state)
			if running := cv.Running(); comp.Running != running {
				comp.Running = running
				comp.Refresh(composer.RunPart)
			}
			r.projectControls(c, cv, comp)
			r.App.Messages.UpdateSession(cv.ID, cv.Turns, &cv.Session, actions)
			comp.Refresh(composer.ActivityPart)
		})
		conversation.Docked(c, r.App.Messages, cv.ID, cv.Turns, &cv.Session, actions, func() { composer.View(c, comp, ctx, actions) })
	}, 1040, 760, 1, "en", uitest.Quiet)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	if len(cv.Turns) != count {
		t.Fatalf("mounted %d turns", len(cv.Turns))
	}
	button := func(key string, disabled bool) ui.Point {
		t.Helper()
		// The reply header can have the same accessible name as the button.
		for _, b := range tt.AccessAll() {
			if b.Role == ui.RoleButton && b.Name == i18n.In("en", key) && b.Disabled == disabled && b.Bounds.W == 32 {
				return b.Bounds.Center()
			}
		}
		t.Fatalf("missing composer action %s (disabled %v)", key, disabled)
		return ui.Point{}
	}
	update := func(kind string, value any) {
		publish(kind, value)
		r.App.NotifySession(cv.ID)
		tt.Frame()
	}
	release := func(at ui.Point) {
		t.Helper()
		before := len(tt.Remakes())
		start := time.Now()
		tt.Release(at)
		tt.Frame()
		button("chat_stopping", true)
		feedback := time.Since(start)
		for _, rec := range tt.Remakes()[before:] {
			if rec.Remade() && strings.Contains(rec.At, "transcript_list.go:") {
				t.Fatalf("stop rebuilt transcript: %+v", rec)
			}
		}
		select {
		case target := <-sent:
			if target != run.Turn {
				t.Fatalf("stop targeted %v", target)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("stop request missing")
		}
		t.Logf("release to first feedback frame %v, receipt still held", feedback)
	}
	r.SetUpdate(actions.c.Post)
	respond := func(answer link.Response) {
		t.Helper()
		answers <- answer
		r.workers.Wait()
		tt.Frame()
		if len(r.busy) != 0 {
			t.Fatal("the receipt needed a window projection to settle")
		}
		if answer.Fault != nil {
			drainRuntimeQueue(r, actions.c)
			tt.Frame()
		}
	}
	at := button("chat_stop", false)
	tt.Press(at, 0)
	update("delta", protocol.ConversationDraft{ID: "next", Turn: run.Turn, Author: "assistant", Parts: []protocol.ConversationPart{{Kind: "text", Data: "Streaming reply"}}})
	release(at)
	respond(link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeConflict, Message: "try again"}})
	at = button("chat_stop", false)
	tt.Press(at, 0)
	release(at)
	respond(link.Response{Output: protocol.Output{Kind: "accepted"}})
	button("chat_stopping", true)
	comp.Escape(actions)
	run.Status = protocol.ConversationStatusStopping
	update("run", *run)
	button("chat_stopping", true)
	actions.Stop()
	run.Status, run.FinishedMs = protocol.ConversationStatusCancelled, new(int64(3000))
	update("run", *run)
	button("send", true)
	if len(r.busy) != 0 || len(sent) != 0 || comp.Stopping(run.Turn.String()) {
		t.Fatal("stop was sent twice or remained pending after cancellation")
	}
}
