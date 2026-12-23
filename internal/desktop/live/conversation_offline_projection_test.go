package live

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type offlineTranscriptTransport struct {
	liveWorkspaceBenchmarkTransport
	node *offlineTranscriptSubscription
}

func (s *offlineTranscriptTransport) Subscribe(ctx context.Context, topic protocol.Topic) (link.Subscription, error) {
	sub, err := s.liveWorkspaceBenchmarkTransport.Subscribe(ctx, topic)
	if err != nil || topic.Kind != "node" {
		return sub, err
	}
	s.node = &offlineTranscriptSubscription{sub}
	return s.node, nil
}

type offlineTranscriptSubscription struct{ link.Subscription }

func (s *offlineTranscriptSubscription) Next(ctx context.Context) (protocol.Update, error) {
	v, err := s.Subscription.Next(ctx)
	if err != nil && ctx.Err() == nil {
		return v, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "disconnected"}
	}
	return v, err
}

func TestOfflineTranscriptRetainsOnlyPublishedResources(t *testing.T) {
	t.Run("completed", func(t *testing.T) { checkOfflineTranscript(t, false) })
	t.Run("active with attachment", func(t *testing.T) { checkOfflineTranscript(t, true) })
}

func checkOfflineTranscript(t *testing.T, active bool) {
	synctestWithRaster(t, func(t *testing.T) {
		r, source, session := newOfflineTranscriptFixture(t, active)
		controller := r.controller
		cv := r.App.Data.Find(session.ID.String())
		comp := r.App.Composer(cv.ID)
		var actions *conversationActions
		var embeds int
		tt := uitest.Fast(func(c *ui.Context) {
			r.App.BindSession(cv.ID, func() {
				r.beginConversationFrame()
				_, next := r.conversation(c, cv, comp)
				if actions == nil || !actions.RebindConversation(next) {
					actions = next.(*conversationActions)
				}
				// A running reply resolves images before publishing file links.
				cv.Session.Embed = func(_, _, dest, _ string, _ bool) (conversation.Embed, bool) {
					if dest == "report.html" || dest == "report.png" {
						embeds++
					}
					return conversation.Embed{}, false
				}
				r.App.Messages.UpdateSession(cv.ID, cv.Turns, &cv.Session, actions)
				r.finishFrame()
				r.finishConversationFrame()
			})
			conversation.View(c, r.App.Messages, cv.ID, cv.Turns, &cv.Session, actions)
		}, 900, 950, "en")
		defer tt.Close()
		refresh := func() { synctest.Wait(); r.App.NotifySession(cv.ID); tt.Frame() }
		refresh()
		refresh()
		if actions.TranscriptGeneration() == 0 || !tt.HasText("Pass") {
			t.Fatal("missing live table")
		}
		if err := source.node.Close(); err != nil {
			t.Fatal(err)
		}
		refresh()
		refresh()
		if controller.Connected() || !cv.Offline || len(cv.Turns) != 1 || !cv.Turns[0].Controls.NoExport || !tt.HasText("Pass") {
			t.Fatal("missing offline transcript")
		}
		if active && (cv.Turns[0].Reply.Status != conversation.Unsynced || !tt.HasText("guide.txt")) {
			t.Fatal("missing disconnected run or attachment")
		}
		before, initial := len(tt.Remakes()), embeds
		for range 8 {
			refresh()
		}
		for _, rec := range tt.Remakes()[before:] {
			if rec.Remade() && (strings.Contains(rec.At, "transcript_list.go:") || strings.Contains(rec.At, "bound_reply.go:")) {
				t.Fatalf("offline row rebuilt: %+v", rec)
			}
		}
		if initial == 0 || embeds != initial {
			t.Fatalf("file resolutions changed on idle update: %d -> %d", initial, embeds)
		}
		first := actions.TranscriptPreviewRevision()
		if first == 0 || actions.TranscriptGeneration() != 0 || actions.TranscriptResourceRevision() != 0 || actions.TranscriptPageRevision() != 0 {
			t.Fatal("offline snapshot must be distinct from a live feed")
		}
		r.snapshotCopy.Worktrees = slices.Clone(r.snapshotCopy.Worktrees)
		r.snapshotCopy.Worktrees[0].Path = "/moved"
		moved := actions.TranscriptPreviewRevision()
		if moved == 0 || moved == first {
			t.Fatal("worktree change retained old links")
		}
		refresh()
		if embeds == initial {
			t.Fatal("moved worktree kept a stale file resolver")
		}
		initial = embeds
		feed := r.conversationFeeds[session.ID]
		feed.resourceRevision++
		if next := actions.TranscriptPreviewRevision(); next == 0 || next == moved {
			t.Fatal("resource replacement retained old links")
		}
		refresh()
		if embeds == initial {
			t.Fatal("new resources kept a stale file resolver")
		}
		initial = embeds
		bound := feed.bound
		feed.bound = nil
		if actions.TranscriptPreviewRevision() != 0 {
			t.Fatal("unbound sources retained")
		}
		feed.bound = bound
		copied := r.conversationCache[session.ID]
		denied := copied
		denied.state.Err = &protocol.Fault{Code: protocol.ErrorCodePermissionDenied}
		r.conversationCache[session.ID] = denied
		if actions.TranscriptPreviewRevision() != 0 {
			t.Fatal("denied access retained")
		}
		r.conversationCache[session.ID] = copied
		if err := controller.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !controller.Connected() || actions.TranscriptPreviewRevision() != 0 {
			t.Fatal("reconnection retained offline revision")
		}
		refresh()
		refresh()
		if embeds == initial {
			t.Fatal("live handoff kept a stale offline resolver")
		}
		if actions.TranscriptGeneration() == 0 || cv.Turns[0].Controls.NoExport || !tt.HasText("Pass") {
			t.Fatal("reconnection lost the live transcript")
		}
	})
}
