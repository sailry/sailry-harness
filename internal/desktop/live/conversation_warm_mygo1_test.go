//go:build mygo1

package live

import (
	"strings"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestConversationWarmTabAndSplit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b, d := protocol.SessionID{1}, protocol.SessionID{2}, protocol.SessionID{3}
		source := &liveWorkspaceBenchmarkTransport{conversations: map[protocol.SessionID]protocol.ConversationSnapshot{}}
		source.snapshot = protocol.DefaultSnapshot()
		source.snapshot.Node = protocol.NodeID{5}
		for _, id := range []protocol.SessionID{a, b, d} {
			s := protocol.DefaultSession()
			s.ID, s.Revision = id, 1
			source.snapshot.Sessions = append(source.snapshot.Sessions, s)
			source.conversations[id] = fragmentedSnapshot(source.snapshot.Node, id, 20, 4096)
		}
		controller := client.New(source)
		if err := controller.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer controller.Close()
		r, err := NewWithPreferences(t.Context(), controller, preferences.Open(t.TempDir()+"/preferences.json"))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		selected := a
		mounted := []protocol.SessionID{a}
		tt := uitest.Fast(func(c *ui.Context) {
			project := func() {
				r.beginConversationFrame()
				for _, id := range mounted {
					cv := r.App.Data.Find(id.String())
					r.conversation(c, cv, r.App.Composer(cv.ID))
				}
				r.finishFrame()
				r.finishConversationFrame()
			}
			r.App.OnSession(a.String(), project)
			r.App.OnSession(b.String(), project)
			r.App.OnSession(d.String(), project)
			project()
		}, 800, 450, "en")
		defer tt.Close()
		open := func(id protocol.SessionID) {
			selected = id
			r.App.OpenConversation(id.String())
			mounted = []protocol.SessionID{selected}
			r.App.NotifySession(selected.String())
			tt.Frame()
		}
		settle := func() {
			t.Helper()
			synctest.Wait()
			r.App.NotifySession(selected.String())
			tt.Frame()
			synctest.Wait()
			r.App.NotifySession(selected.String())
			tt.Frame()
			cv := r.App.Data.Find(selected.String())
			if cv.Session.Loading || len(cv.Turns) != 1 || cv.Turns[0].User != selected.String() {
				t.Fatal("missing prepared rows", selected)
			}
		}
		open(a)
		settle()
		first := r.conversationFeeds[a]
		row := &r.App.Data.Find(a.String()).Turns[0]
		// Occupy one producer slot. A second pane still has to deliver without
		// waiting for the first one, even when rendering both in the same frame.
		r.conversationLane <- struct{}{}
		r.App.OpenConversation(b.String())
		mounted = []protocol.SessionID{a, b}
		selected = b
		r.App.NotifySession(selected.String())
		tt.Frame()
		settle()
		<-r.conversationLane
		open(b)
		settle()
		if r.warmConversation != a || first != r.conversationFeeds[a] {
			t.Fatalf("first tab was released: tab=%v kept=%v", r.App.HasConversationTab(a.String()), r.warmConversation)
		}
		open(a)
		if cv := r.App.Data.Find(a.String()); cv.Session.Loading || len(cv.Turns) != 1 || row != &cv.Turns[0] || r.conversationFeeds[a] != first {
			t.Fatal("reopening a warm tab required preparation")
		}
		open(d)
		settle()
		if len(r.conversationFeeds) != 2 || r.warmConversation != a || r.conversationFeeds[b] != nil {
			t.Fatal("did not bound idle subscriptions")
		}
		r.App.Data.Find(a.String()).Offline = true
		r.App.NotifySession(selected.String())
		tt.Frame()
		synctest.Wait()
		if _, ok := controller.Conversation(a); ok || r.conversationFeeds[a] != nil || len(r.App.Data.Find(a.String()).Turns) > 0 {
			t.Fatal("offline tab retained data")
		}
		mounted = nil
		r.App.NotifySession(selected.String())
		tt.Frame()
		synctest.Wait()
		if len(r.conversationFeeds) != 0 {
			t.Fatal("unmounted window retained subscriptions")
		}
	})
}

func TestConversationWarmBudget(t *testing.T) {
	page := cacheTestPage(protocol.SessionID{1}, 1, strings.Repeat("x", 512<<10))
	if idleOpeningPage(page) {
		t.Fatal("oversized text retained")
	}
	page.Runs[0].Status = protocol.ConversationStatusRunning
	page.Entries = nil
	if idleOpeningPage(page) {
		t.Fatal("running conversation retained")
	}
}
