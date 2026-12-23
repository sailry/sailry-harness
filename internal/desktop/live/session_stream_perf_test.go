package live

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/node/agent/compact"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const sessionStreamPrompt = "Stream a table and a checklist"

type incrementalReplyModel struct {
	staticReplyModel
	chunks <-chan string
}

func (m incrementalReplyModel) Stream(ctx context.Context, call fantasy.Call) (fantasy.StreamResponse, error) {
	prompt := sessionPerfPrompt(call)
	if strings.HasPrefix(prompt, compact.Request) {
		return staticReplyModel{reply: fixtureHandoff}.Stream(ctx, call)
	}
	if !strings.Contains(prompt, sessionStreamPrompt) {
		return nil, fmt.Errorf("missing post-restart input in %.200q", prompt)
	}
	return func(yield func(fantasy.StreamPart) bool) {
		if !yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeTextStart, ID: "answer"}) {
			return
		}
		for {
			select {
			case <-ctx.Done():
				return
			case text, ok := <-m.chunks:
				if !ok {
					if yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeTextEnd, ID: "answer"}) {
						yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonStop})
					}
					return
				}
				if !yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeTextDelta, ID: "answer", Delta: text}) {
					return
				}
			}
		}
	}, nil
}

// Cold-open a persisted session, then send through the local Node. Keep the
// model waiting between chunks so unrelated window and session notifications
// reach the actual mounted view, including animations and the composer.
func TestPerfLiveTranscriptUpdates(t *testing.T) {
	if os.Getenv("SAILRY_PERF") == "" {
		t.Skip("set SAILRY_PERF=quick, full or soak")
	}
	t.Setenv("SAILRY_TELEMETRY", "off")
	profile := filepath.Join(t.TempDir(), "profile")
	turns := 100
	if os.Getenv("SAILRY_PERF") == "quick" {
		turns = 8
	}
	targets := sessionPerfSeed(t, profile, sessionPerfPositive(t, "SAILRY_PERF_TURNS", turns))
	chunks := make(chan string)
	ctrl, link, stop := sessionPerfStart(t, profile, incrementalReplyModel{chunks: chunks})
	defer stop()
	rt, err := NewWithPreferences(t.Context(), ctrl, preferences.ForStartup(profile))
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	p := &sessionPerfUI{rt: rt, link: link, wake: make(chan struct{}, 1)}
	rt.SetInvalidate(func() {
		select {
		case p.wake <- struct{}{}:
		default:
		}
	})
	p.tester = uitest.New(rt.App.View, 1280, 920, 0.5, "en", ui.TesterOptions{})
	defer p.tester.Close()
	target := targets[0]
	if rt.App.Sidebar.Selected == target.id {
		target = targets[1]
	}
	p.open(t, target)
	id, err := protocol.ParseSessionID(target.id)
	if err != nil {
		t.Fatal(err)
	}
	current := func() protocol.Session {
		for _, s := range ctrl.Snapshot().Sessions {
			if s.ID == id {
				return s
			}
		}
		t.Fatal("fixture session missing after restart")
		return protocol.Session{}
	}
	out, err := ctrl.Do(t.Context(), protocol.Command{Kind: "submit_turn", Data: protocol.CommandSubmitTurnPayload{
		Session: id, ExpectedRevision: current().Revision, Message: protocol.ConversationInput{Text: sessionStreamPrompt},
	}})
	if err != nil {
		t.Fatal(err)
	}
	ack, ok := detail[protocol.QueuedTurn](out.Data)
	if !ok {
		t.Fatalf("submit_turn returned %T", out.Data)
	}
	wait := func(label string, ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for !ready() {
			if time.Now().After(deadline) || t.Context().Err() != nil {
				t.Fatalf("timed out waiting for %s", label)
			}
			p.idle(time.Second / 60)
		}
	}
	wait(sessionStreamPrompt, func() bool { return p.tester.HasText(sessionStreamPrompt) })
	send := func(text string) {
		t.Helper()
		select {
		case chunks <- text:
		case <-time.After(10 * time.Second):
			t.Fatal("fixture stream did not accept a chunk")
		}
	}
	send("Starting the report\n\n| Name | Status |\n|---|---|\n")
	wait("first token", func() bool { return p.tester.HasText("Starting the report") })
	before := len(p.tester.Remakes())
	for i := range 40 {
		marker := fmt.Sprintf("entry-%03d", i)
		send("| " + marker + " | Ready |\n")
		if i%8 == 7 {
			wait(marker, func() bool { return p.tester.HasText(marker) })
		}
		rt.App.NotifySession(target.id)
		p.tester.Frame()
	}
	for range 8 {
		rt.App.Notify()
		p.tester.Frame()
	}
	send("\n```go\nvar ready = true\n```\n\n- **Checklist complete**")
	wait("list", func() bool { return p.tester.HasText("Checklist complete") })
	checkRows := func(stage string) {
		t.Helper()
		for _, r := range p.tester.Remakes()[before:] {
			if r.Remade() && r.Retired > 0 && strings.Contains(r.At, "/conversation/transcript_list.go:") {
				t.Errorf("replaced a mounted turn %s: %+v", stage, r)
			}
		}
	}
	checkRows("during streaming")
	close(chunks)
	wait("committed answer", func() bool {
		run := current().Activity.Run
		return run != nil && run.Turn == ack.ID && run.Status == protocol.ConversationStatusCompleted &&
			!rt.App.Composer(target.id).Running && p.tester.HasText("Checklist complete")
	})
	// Finishing changes the actions and folds work. Subsequent notices
	// should leave that newly completed answer mounted.
	before = len(p.tester.Remakes())
	for range 8 {
		rt.App.NotifySession(target.id)
		p.tester.Frame()
	}
	checkRows("after completion")
}
