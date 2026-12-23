package live

import (
	"strings"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func newOfflineTranscriptFixture(t *testing.T, active bool) (*Runtime, *offlineTranscriptTransport, protocol.Session) {
	t.Helper()
	session := protocol.DefaultSession()
	session.ID, session.Revision, session.Worktree = protocol.SessionID{1}, 1, protocol.WorktreeID{1}
	source := &offlineTranscriptTransport{}
	source.snapshot = protocol.DefaultSnapshot()
	source.snapshot.Node = protocol.NodeID{1}
	source.snapshot.Sessions = []protocol.Session{session}
	source.snapshot.Worktrees = []protocol.Worktree{{ID: session.Worktree, Path: "/project"}}
	accepted := protocol.DefaultConversationSnapshot()
	accepted.Node, accepted.Sequence = source.snapshot.Node, 1
	accepted.Page = cacheTestPage(session.ID, 1, "Recent question")
	accepted.Page.Runs[0].Worktree = session.Worktree
	accepted.Page.Entries[1].Parts[0].Data = "| File | Status |\n| --- | --- |\n" + strings.Repeat("| [test](file.go) | Pass |\n", 9) + "\n\n[Report](report.html)"
	if active {
		accepted.Page.Runs[0].Status = "running"
		accepted.Page.Entries[1].Parts[0].Data = strings.Replace(accepted.Page.Entries[1].Parts[0].Data.(string), "[Report](report.html)", "![Report](report.png)", 1)
		accepted.Page.Runs[0].FinishedMs = nil
		accepted.Page.Entries[1].Parts = append([]protocol.ConversationPart{transcriptTool("check-tool", "read_file")}, accepted.Page.Entries[1].Parts...)
		file := protocol.Attachment{ID: protocol.AttachmentID{1}, Spec: protocol.AttachmentSpec{Name: "guide.txt", MediaType: "text/plain", Size: 100, Revision: "r1", Worktree: session.Worktree}}
		accepted.Page.Entries[0].Parts = append(accepted.Page.Entries[0].Parts, protocol.ConversationPart{Kind: "attachment", Data: file})
	}
	source.conversations = map[protocol.SessionID]protocol.ConversationSnapshot{session.ID: accepted}
	controller := client.New(source)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { controller.Close() })
	r, err := NewWithPreferences(t.Context(), controller, preferences.Open(t.TempDir()+"/prefs.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r, source, session
}

func TestDockedOfflineTranscript(t *testing.T) {
	t.Run("completed", func(t *testing.T) { checkDockedOfflineTranscript(t, false) })
	t.Run("active with attachment", func(t *testing.T) { checkDockedOfflineTranscript(t, true) })
}

func checkDockedOfflineTranscript(t *testing.T, active bool) {
	synctestWithRaster(t, func(t *testing.T) {
		r, source, session := newOfflineTranscriptFixture(t, active)
		m := &windowDockedConversation{runtime: r, session: session.ID, spec: view.ConversationSpec{
			Session: session.ID, HideTurnMenus: true, HideTurnChanges: true,
			DefaultSpeaker: func() view.ConversationIdentity { return view.ConversationIdentity{Name: "Desk"} },
		}}
		defer m.close()
		tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); m.render(c) }, 1024, 1150, "en")
		defer tt.Close()
		defer assertDockedDiagnostics(t, tt)
		refresh := func() {
			synctest.Wait()
			r.App.NotifySessionOn(source.snapshot.Node.String(), session.ID.String())
			tt.Frame()
			tt.Frame()
		}
		refresh()
		refresh()
		if !tt.HasText("Pass") || active && !tt.HasText("guide.txt") {
			t.Fatal("missing live report or attachment")
		}
		if err := source.node.Close(); err != nil {
			t.Fatal(err)
		}
		refresh()
		refresh()
		if r.controller.Connected() || !tt.HasText("Pass") {
			t.Fatal("missing offline report")
		}
		before := len(tt.Remakes())
		for range 8 {
			refresh()
		}
		for _, rec := range tt.Remakes()[before:] {
			if rec.Remade() && (strings.Contains(rec.At, "transcript_list.go:") || strings.Contains(rec.At, "bound_reply.go:")) {
				t.Fatalf("unchanged offline content rebuilt: %+v", rec)
			}
		}
		if !tt.HasText("Pass") || active && !tt.HasText("guide.txt") {
			t.Fatal("offline report or attachment disappeared")
		}
	})
}
