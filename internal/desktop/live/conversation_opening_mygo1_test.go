//go:build mygo1

package live

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type slowOpeningTransport struct {
	liveWorkspaceBenchmarkTransport
	resume  chan struct{}
	reads   int
	failure error
}

func (s *slowOpeningTransport) Subscribe(ctx context.Context, topic protocol.Topic) (link.Subscription, error) {
	if topic.Kind == "conversation" {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-s.resume:
			if s.failure != nil {
				return nil, s.failure
			}
		}
	}
	return s.liveWorkspaceBenchmarkTransport.Subscribe(ctx, topic)
}

func TestOpeningTranscriptBeforeLiveSubscription(t *testing.T) {
	for _, scenario := range []string{"handoff", "immediate", "late", "denied", "wrong-session", "empty", "closed"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				id := protocol.SessionID{1}
				node := protocol.DefaultSnapshot()
				node.Node = protocol.NodeID{3}
				s := protocol.DefaultSession()
				s.ID, s.Revision = id, 1
				node.Sessions = []protocol.Session{s}
				source := &slowOpeningTransport{resume: make(chan struct{})}
				source.snapshot = node
				late := make(chan struct{})
				if scenario == "immediate" {
					close(source.resume)
				}
				if scenario == "denied" {
					source.failure = &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "access denied"}
				}
				source.handle = func(req protocol.Request) (link.Response, bool) {
					if req.Command.Kind != "read_conversation" {
						return link.Response{}, false
					}
					query, ok := detail[protocol.CommandReadConversationPayload](req.Command.Data)
					if !ok || !query.OpeningPreview || query.Session != id || query.Before != nil || query.Limit != 3 {
						t.Error("unexpected preview request")
					}
					source.reads++
					if scenario == "late" {
						<-late
					}
					h := protocol.DefaultConversationHistory()
					h.Page = cacheTestPage(id, 1, "Recent message")
					if scenario == "wrong-session" {
						h.Page.Session = protocol.SessionID{2}
					}
					if scenario == "empty" {
						h.Page = protocol.DefaultConversationPage()
						h.Page.Session = id
					}
					return link.Response{Output: protocol.Output{Kind: "conversation", Data: h}}, true
				}
				latest := protocol.DefaultConversationSnapshot()
				latest.Node, latest.Page = node.Node, cacheTestPage(id, 2, "Live message")
				source.conversations = map[protocol.SessionID]protocol.ConversationSnapshot{id: latest}
				controller := client.New(source)
				if err := controller.Start(t.Context()); err != nil {
					t.Fatal(err)
				}
				defer controller.Close()
				r, err := NewWithPreferences(t.Context(), controller, preferences.Open(t.TempDir()+"/prefs.json"))
				if err != nil {
					t.Fatal(err)
				}
				defer r.Close()
				cv := r.App.Data.Find(id.String())
				comp := r.App.Composer(cv.ID)
				comp.Draft = "keep draft"
				tt := uitest.Fast(func(c *ui.Context) {
					var actions shell.ConversationActions
					r.App.BindSession(cv.ID, func() {
						r.beginConversationFrame()
						_, actions = r.conversation(c, cv, comp)
						r.App.Messages.UpdateSession(cv.ID, cv.Turns, &cv.Session, actions)
						r.finishFrame()
						r.finishConversationFrame()
					})
					conversation.View(c, r.App.Messages, cv.ID, cv.Turns, &cv.Session, actions)
				}, 800, 450, "en")
				defer tt.Close()
				tt.Frame()
				synctest.Wait()
				if source.reads != 0 || (scenario != "immediate" && !cv.Session.Loading) {
					t.Fatal("unexpected immediate history read")
				}
				time.Sleep(150 * time.Millisecond)
				synctest.Wait()
				r.App.NotifySession(cv.ID)
				tt.Frame()
				if scenario == "immediate" {
					if source.reads != 0 || len(cv.Turns) != 1 || cv.Turns[0].User != "Live message" {
						t.Fatal("fast path requested preview or lost snapshot")
					}
					return
				}
				if scenario == "late" || scenario == "wrong-session" || scenario == "empty" {
					if !cv.Session.Loading || len(cv.Turns) != 0 {
						t.Fatal("invalid preview rendered")
					}
				} else {
					tt.Frame()
					if cv.Session.Loading || len(cv.Turns) != 1 || cv.Turns[0].User != "Recent message" || source.reads != 1 || !tt.HasText("Recent message") {
						t.Fatalf("no visible history while waiting: loading=%v rows=%d reads=%d", cv.Session.Loading, len(cv.Turns), source.reads)
					}
					controls := cv.Turns[0].Controls
					if !cv.Session.ReadOnly || !controls.NoEdit || !controls.NoFork || !controls.NoExport || !controls.NoRewind || !controls.NoWorktree {
						t.Fatal("preview enabled actions")
					}
				}
				if live, _ := controller.Conversation(id); live.Connected || len(live.Snapshot.Page.Entries) != 0 {
					t.Fatal("preview became authoritative")
				}
				if scenario == "closed" {
					r.conversationWatches[id]()
					synctest.Wait()
					if r.conversationFeeds[id] != nil {
						t.Fatal("feed survived close")
					}
					return
				}
				if scenario == "handoff" {
					// A slow live stream must not blank a successful preview when
					// the preview read's own deadline has passed.
					time.Sleep(10 * time.Second)
					synctest.Wait()
					r.App.NotifySession(cv.ID)
					tt.Frame()
					if cv.Session.Loading || !tt.HasText("Recent message") || source.reads != 1 {
						t.Fatal("lost the preview while waiting for the first snapshot")
					}
				}
				close(source.resume)
				synctest.Wait()
				r.App.NotifySession(cv.ID)
				tt.Frame()
				if scenario == "denied" {
					if len(cv.Turns) != 0 || r.conversationPresentations[cv].preview {
						t.Fatal("preview survived denial")
					}
					return
				}
				if scenario == "late" {
					close(late)
					synctest.Wait()
					r.App.NotifySession(cv.ID)
					tt.Frame()
				}
				if cv.Session.Loading || len(cv.Turns) != 1 || cv.Turns[0].User != "Live message" || comp.Draft != "keep draft" || source.reads != 1 {
					t.Fatal("live handoff lost or duplicated history", cv.Session)
				}
			})
		})
	}
}
