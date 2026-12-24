package live

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestMountedSendAdmissionFrames(t *testing.T) {
	const message = "Check the remaining files"
	const earlier = "Inspect the project"
	const locale = "en"
	for _, tc := range []struct {
		name, command                         string
		history, busy, ackFirst, reduceMotion bool
	}{
		{"empty session", "submit_turn", false, false, false, false},
		{"idle with history", "submit_turn", true, false, true, false},
		{"idle with reduced motion", "submit_turn", true, false, true, true},
		{"guide during child call", "guide_turn", true, true, true, false},
		{"queue during child call", "queue_turn", true, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, owner, sent := protocol.SessionID{1}, protocol.TurnID{1}, protocol.TurnID{2}
			snapshot := protocol.DefaultConversationSnapshot()
			snapshot.Node, snapshot.Sequence = protocol.NodeID{1}, 10
			snapshot.Page.Session, snapshot.Page.Revision = id, 1
			if tc.history {
				snapshot.Page = cacheTestPage(id, 1, earlier)
				if !tc.busy {
					// A finished answer remains visible through local submission,
					// queue admission, claim and the canonical input handoff.
					snapshot.Page.Entries[1].Parts = []protocol.ConversationPart{{Kind: "text", Data: strings.Repeat("Previous answer.\n\n", 180)}}
				}
			}
			if tc.busy {
				parent := &snapshot.Page.Runs[0]
				parent.Status, parent.FinishedMs = protocol.ConversationStatusRunning, nil
				call := &snapshot.Page.Entries[1]
				call.Parts = []protocol.ConversationPart{transcriptTool("child", "spawn_agent")}
				snapshot.Page.Children = []protocol.ConversationChild{{
					Origin: protocol.Delegation{Session: id, Turn: owner, Entry: call.ID},
					Run:    protocol.ConversationRun{Session: protocol.SessionID{3}, Turn: protocol.TurnID{3}, Kind: "task", Status: "running", Revision: 1, Sequence: 2},
				}}
			}
			r, cv, transport, publish := watchCallbackTranscript(t, snapshot)
			model := protocol.DefaultConversationModel()
			model.ID = "fixture"
			session, _ := r.session(cv.ID)
			session.Config.Provider, session.Config.Model = protocol.ProviderID{1}, model.ID
			session.Config.Mode, session.Config.Permission = protocol.WorkModeCode, protocol.PermissionAsk
			r.snapshotCopy, r.snapshotRead = r.snapshot(), true
			r.snapshotCopy.Sessions = []protocol.Session{session}
			r.snapshotCopy.Providers = []protocol.ConversationProvider{{ID: session.Config.Provider, Enabled: true, Models: []protocol.ConversationModel{model}}}
			comp := r.App.Composer(cv.ID)
			longTask := !tc.history
			r.App.LongTaskMode = longTask || tc.busy
			r.composerBases = make(map[*composer.State]protocol.SessionConfig)
			r.applyComposer(comp, session.Config)
			models := []composer.Model{{ID: comp.Model, Name: model.ID}}
			list := r.App.Messages.List(cv.ID)
			requests := make(chan protocol.Request, 1)
			transport.handle = func(req protocol.Request) (link.Response, bool) {
				switch req.Command.Kind {
				case "count_feature":
					return link.Response{Output: protocol.Output{Kind: "accepted"}}, true
				case "submit_turn", "guide_turn", "queue_turn":
					requests <- req
					return link.Response{Output: protocol.Output{Kind: "queued_turn", Data: protocol.QueuedTurn{ID: sent, Session: id, Request: req.ID}}}, true
				}
				return link.Response{}, false
			}
			ctx := &composer.Context{}
			var ack bool
			var deliverAck func()
			tt := uitest.New(func(c *ui.Context) {
				deliverAck = func() { applyOverviewCallbacks(r, c) }

				theme.Apply(c, "", theme.Light)
				x := &conversationActions{r: r, c: c, cv: cv, comp: comp}
				r.App.BindSession(cv.ID, func() {
					if ack {
						applyOverviewCallbacks(r, c)
					}
					r.beginConversationFrame()
					defer r.finishConversationFrame()
					r.conversationSeen[id] = true
					state, _ := r.conversationState(id)
					r.projectWatchedConversation(c, cv, id, state)
					r.projectControls(c, cv, comp)
					comp.Running = cv.Running()
					*ctx = composer.Context{LongTaskMode: &r.App.LongTaskMode, Models: models, Queue: cv.Queue, Activity: composer.Activity{Connected: true}}
					r.projectComposerQueue(x, ctx)
					r.App.Messages.UpdateSession(cv.ID, cv.Turns, &cv.Session, x)
					comp.Refresh()
				})
				ui.Column().Style(style.Size(style.Fill)).Children(func() {
					conversation.Docked(c, r.App.Messages, cv.ID, cv.Turns, &cv.Session, x, func() { composer.View(c, comp, ctx, x) })
				})
			}, 1050, 950, 1, locale, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: tc.reduceMotion, ReduceTransparency: true}})
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.SetFocused(true)
			tt.MoveTo(ui.Point{X: -1, Y: -1})
			comp.Focus()
			tt.Frame()
			tt.Advance(time.Second / 60)
			editor := i18n.In(locale, "composer")
			field, ok := tt.AccessByRole(ui.RoleTextField, editor)
			if !ok || !field.Focused || field.Bounds.W <= 0 || field.Bounds.H <= 0 {
				t.Fatalf("draft editor hidden or unfocused before typing: %+v", field)
			}
			tt.Type(message)
			tt.Frame()
			if comp.Draft != message || comp.Running != tc.busy {
				t.Fatalf("draft %q, running %t", comp.Draft, comp.Running)
			}
			if tc.busy {
				blocks := cv.Turns[0].Reply.Blocks
				if len(blocks) != 1 || len(blocks[0].Children) != 1 || blocks[0].Children[0].Status != conversation.ChildRunning {
					t.Fatal("the parent's child call is missing from the mounted transcript")
				}
			}
			// Let the initial editor and dock settle before measuring the send.
			tt.Advance(time.Second)
			beforeSend := len(tt.Remakes())
			if tc.command == "queue_turn" {
				tt.Key(0, ui.KeyTab)
			} else {
				tt.Key(0, ui.KeyEnter)
			}
			tt.Frame()
			sending, queued := i18n.In(locale, "turn_sending"), i18n.In(locale, "turn_queued")
			if !tc.busy && (!tt.HasText(sending) || comp.Running) {
				t.Fatalf("no immediate delivery feedback before receipt: %q", tt.Texts())
			}
			if tc.busy {
				singleQueued(t, tt, message)
			}
			// Admission can replace the local row while its entrance animation
			// would still be in progress. Neither the bubble nor history moves.
			firstBubble, _ := tt.Find(message)
			firstHistory, _ := tt.Find(earlier)
			checkPosition := func(stage string) {
				t.Helper()
				if tc.busy {
					return
				}
				if bubble, ok := tt.Find(message); !ok || bubble != firstBubble || !list.AtEnd() {
					t.Fatalf("%s: outgoing bubble moved from %v to %v, at end %v", stage, firstBubble, bubble, list.AtEnd())
				}
				if history, _ := tt.Find(earlier); tc.history && history != firstHistory {
					t.Fatalf("%s: previous turn moved from %v to %v", stage, firstHistory, history)
				}
				if n := strings.Count(strings.Join(tt.Texts(), "\n"), message); n != 1 {
					t.Fatalf("%s: got %d copies of the outgoing message", stage, n)
				}
			}
			checkPosition("first frame")
			r.workers.Wait()
			var req protocol.Request
			select {
			case req = <-requests:
			default:
				t.Fatal("the editor did not submit the draft")
			}
			if req.Command.Kind != tc.command {
				t.Fatalf("editor sent %q, want %q", req.Command.Kind, tc.command)
			}
			if tc.command == "submit_turn" {
				submit, ok := detail[protocol.CommandSubmitTurnPayload](req.Command.Data)
				if !ok || submit.Message.LongTask != longTask {
					t.Fatal("submission did not preserve long task selection")
				}
			}
			if tc.command == "guide_turn" {
				guide, ok := detail[protocol.CommandGuideTurnPayload](req.Command.Data)
				if !ok || guide.Recipient != owner || guide.Message.LongTask {
					t.Fatalf("guidance sent to %v, want %v", guide.Recipient, owner)
				}
			} else if tc.command == "queue_turn" {
				queued, ok := detail[protocol.CommandQueueTurnPayload](req.Command.Data)
				if !ok || !queued.AutoStart || !queued.Message.LongTask {
					t.Fatalf("Tab during a run must queue an automatically starting turn: %+v", req.Command.Data)
				}
			}

			// Render the first frame of every publication, including the frames
			// with only the run preview or the canonical entry before Joined.
			wantLongTask := longTask
			parentActive := tc.busy
			check := func(stage string, rows int, localTray, admittedTray bool) {
				t.Helper()
				r.App.NotifySession(cv.ID)
				tt.Frame()
				checkPosition(stage)
				if tc.history && !tc.busy {
					for _, remade := range tt.Remakes()[beforeSend:] {
						if remade.Remade() && remade.Made > 100 {
							t.Errorf("%s rebuilt the previous answer at %s (%d elements)", stage, remade.At, remade.Made)
						}
					}
					beforeSend = len(tt.Remakes())
				}
				field, ok := tt.AccessByRole(ui.RoleTextField, editor)
				if !ok || !field.Focused || field.Bounds.H <= 0 || r.App.Composer(cv.ID) != comp {
					t.Fatalf("%s: composer hidden, unfocused or remounted: %+v", stage, field)
				}
				_, toggle := tt.AccessByRole(ui.RoleButton, i18n.In(locale, "composer_long_task"))
				if ctx.ActiveLongTask != wantLongTask || toggle == wantLongTask {
					t.Fatalf("%s: unexpected long task indicator, want %v, got %v: %v", stage, wantLongTask, ctx.ActiveLongTask, tt.Texts())
				}
				if log, ok := tt.AccessByRole(ui.RoleLog, ""); !ok || log.Bounds.H <= 0 || r.App.Messages.List(cv.ID) != list {
					t.Fatalf("%s: transcript hidden or remounted", stage)
				}
				if len(cv.Turns) != rows || (ctx.Outgoing != nil) != localTray || len(ctx.Queue) > 1 || (len(ctx.Queue) == 1) != admittedTray {
					t.Fatalf("%s: %d transcript rows, local tray %v, queue %+v", stage, len(cv.Turns), ctx.Outgoing, ctx.Queue)
				}
				if tc.history && (cv.Turns[0].ID != owner.String() || !tt.HasText(earlier)) {
					t.Fatalf("%s: earlier input displaced: %q", stage, tt.Texts())
				}
				if parentActive && (cv.Turns[0].Reply.Status != conversation.Running || !comp.Running) {
					t.Fatalf("%s: lost the running parent", stage)
				}
				if localTray || admittedTray {
					if ctx.Outgoing != nil && ctx.Outgoing.Text != message || admittedTray && (ctx.Queue[0].ID != sent.String() || ctx.Queue[0].Text != message) || cv.Turns[0].User != earlier {
						t.Fatalf("%s: pending input escaped its tray: %+v", stage, cv.Turns)
					}
					singleQueued(t, tt, message)
				} else if !tt.HasText(message) || (tc.command != "guide_turn" && cv.Turns[rows-1].User != message) {
					t.Fatalf("%s: missing input from transcript: %q", stage, tt.Texts())
				}
			}
			base := len(snapshot.Page.Runs)
			waiting := func(stage string, local bool) {
				if tc.busy {
					check(stage, base, local, !local)
				} else {
					check(stage, base+1, false, false)
					admitted := ack || !local
					if tt.HasText(sending) == admitted || tt.HasText(queued) != admitted {
						t.Fatalf("%s: incorrect delivery state: %q", stage, tt.Texts())
					}
					if !cv.Turns[base].InputOnly || comp.Running {
						t.Fatalf("%s: admission started an assistant before claim", stage)
					}
				}
			}
			waiting("local submission", true)
			// Type into the real editor while the receipt is still in flight.
			// An intentional repeat is a new draft even with identical bytes.
			next := "Ask the second question"
			if tc.command == "guide_turn" {
				next = message
			}
			field, _ = tt.AccessByRole(ui.RoleTextField, editor)
			if comp.Draft != "" || field.Value != "" {
				t.Fatalf("submitted input returned before receipt: %q, %q", comp.Draft, field.Value)
			}
			tt.Type(next)
			tt.Frame()
			if tc.ackFirst {
				ack = true
				if !tc.busy {
					// No feed or explicit view refresh accompanies this receipt.
					deliverAck()
					tt.Frame()
					checkPosition("receipt")
					if !tt.HasText(queued) || tt.HasText(sending) || comp.Running {
						t.Fatalf("receipt alone did not refresh delivery state: %q", tt.Texts())
					}
				}
				waiting("response before publication", true)
			}
			run := protocol.ConversationRun{Session: id, Turn: sent, Kind: "task", Status: "queued", Sequence: 3, Revision: 1}
			input := protocol.ConversationSentInput{Message: protocol.ConversationInput{Text: message}}
			item := protocol.ConversationPending{Turn: sent, Request: &req.ID, Kind: "task", Preview: message, Revision: 1, ConfigRevision: 1, Ready: true}
			if tc.command == "guide_turn" {
				run.Guidance, run.Input, item.Guidance = &owner, &input, &owner
			} else if !tc.busy {
				item.Preview, item.Truncated = "Check the", true
			}
			publish("run", run)
			waiting("run before queue", true)
			queue := protocol.ConversationQueue{Revision: snapshot.Page.Queue.Revision + 1, Items: []protocol.ConversationPending{item}}
			publish("queue", queue)
			waiting("admitted queue", false)
			ack = true
			waiting("acknowledged queue", false)
			field, _ = tt.AccessByRole(ui.RoleTextField, editor)
			if comp.Draft != next || field.Value != next {
				t.Fatalf("receipt changed the next question: %q, %q", comp.Draft, field.Value)
			}
			entry := protocol.ConversationEntry{ID: "sent", Sequence: 3, Turn: sent, Author: "user", Parts: []protocol.ConversationPart{{Kind: "text", Data: message}}}
			if tc.command == "guide_turn" {
				publish("entry", entry)
				waiting("entry before joined run", false)
				run.Status, run.Joined, run.Input = protocol.ConversationStatusCompleted, &owner, nil
				run.StartedMs, run.FinishedMs = snapshot.Page.Runs[0].StartedMs, snapshot.Page.Runs[0].StartedMs
				publish("run", run)
				check("joined with stale queue", 1, false, false)
				if !outgoingInputShown(cv, sent.String()) {
					t.Fatal("consumed guidance missing from the parent's input segment")
				}
			} else {
				if tc.busy {
					parentActive = false
					parent := snapshot.Page.Runs[0]
					parent.Status, parent.FinishedMs = protocol.ConversationStatusCompleted, new(int64(2000))
					publish("run", parent)
					waiting("parent finished", false)
				}
				run.LongTask = r.App.LongTaskMode
				wantLongTask = run.LongTask
				run.Status, run.StartedMs = protocol.ConversationStatusRunning, new(int64(3000))
				publish("run", run)
				check("claimed before input with stale queue", base+1, false, false)
				if tt.HasText(sending) || tt.HasText(queued) {
					t.Fatalf("delivery status outlived admission: %q", tt.Texts())
				}
				if cv.Turns[base].ID != sent.String() || cv.Turns[base].Reply.Status != conversation.Running {
					t.Fatalf("claim did not adopt the sent input: %+v", cv.Turns[base])
				}
				publish("entry", entry)
				check("canonical input", base+1, false, false)
			}
			queue.Items, queue.Revision = nil, queue.Revision+1
			publish("queue", queue)
			if tc.command == "guide_turn" {
				check("queue removal", base, false, false)
			} else {
				check("queue removal", base+1, false, false)
				if longTask {
					if !r.App.LongTaskMode {
						t.Fatal("task admission cleared the long task preference")
					}
					run.Status, run.FinishedMs = protocol.ConversationStatusCompleted, new(int64(4000))
					publish("run", run)
					wantLongTask = false
					check("completed", base+1, false, false)
					if !r.App.LongTaskMode || !tt.HasText(i18n.In(locale, "composer_long_task")) {
						t.Fatal("completion cleared the long task toggle")
					}
				}
			}
			// An Enter during stopping queues the new input independently.
			if tc.command == "queue_turn" {
				run.Status = protocol.ConversationStatusStopping
				publish("run", run)
				r.App.NotifySession(cv.ID)
				tt.Frame()
			}
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			r.workers.Wait()
			select {
			case second := <-requests:
				var input protocol.ConversationInput
				switch {
				case !tc.history:
					payload, ok := detail[protocol.CommandSubmitTurnPayload](second.Command.Data)
					if !ok || payload.Session != id {
						t.Fatalf("next turn after completion: %+v", second.Command)
					}
					input = payload.Message
				case tc.command == "queue_turn":
					payload, ok := detail[protocol.CommandQueueTurnPayload](second.Command.Data)
					if !ok || payload.Session != id {
						t.Fatalf("next turn during stop: %+v", second.Command)
					}
					input = payload.Message
				default:
					payload, ok := detail[protocol.CommandGuideTurnPayload](second.Command.Data)
					want := sent
					if tc.command == "guide_turn" {
						want = owner
					}
					if !ok || payload.Recipient != want {
						t.Fatalf("next guidance to %v: %+v", want, second.Command)
					}
					input = payload.Message
				}
				if second.ID == req.ID || input.Text != next || len(input.Attachments)+len(input.References) != 0 {
					t.Fatalf("second request reused the previous input: %+v", second)
				}
			default:
				t.Fatal("no second request")
			}
		})
	}
}

// Reopening a running session has neither the original draft nor an outgoing
// overlay. The run still owns its long task flag after input becomes history.
func TestLongTaskFromSessionSnapshot(t *testing.T) {
	id := protocol.SessionID{1}
	snapshot := protocol.DefaultConversationSnapshot()
	snapshot.Node, snapshot.Sequence = protocol.NodeID{1}, 10
	snapshot.Page = cacheTestPage(id, 1, "Review")
	run := &snapshot.Page.Runs[0]
	run.Status, run.FinishedMs, run.LongTask = protocol.ConversationStatusRunning, nil, true
	r, cv, transport, publish := watchCallbackTranscript(t, snapshot)
	cacheTestFrame(t, r, cv, id)
	comp := r.App.Composer(cv.ID)
	x := &conversationActions{r: r, cv: cv, comp: comp}
	ctx := &composer.Context{LongTaskMode: &r.App.LongTaskMode}
	r.projectComposerQueue(x, ctx)
	if !ctx.ActiveLongTask || r.App.LongTaskMode {
		t.Fatal("an active long task should be visible without arming the draft")
	}
	x.Stop()
	r.workers.Wait()
	select {
	case cmd := <-transport.commands:
		if cmd != "stop_turn" {
			t.Fatalf("unexpected stop command %q", cmd)
		}
	default:
		t.Fatal("Stop did not target the running turn")
	}
	stopped := *run
	stopped.Status, stopped.FinishedMs = protocol.ConversationStatusCancelled, new(int64(4000))
	publish("run", stopped)
	r.projectComposerQueue(x, ctx)
	if ctx.ActiveLongTask || r.App.LongTaskMode {
		t.Fatal("cancelled task remained active")
	}
}
