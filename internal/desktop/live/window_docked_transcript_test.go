package live

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Use the same Client projection, prepared feed, mounted actions and session
// notification as a real delta. Keep an older reply in the viewport too.
func TestWindowDockedTranscriptDuringOutput(t *testing.T) {
	for _, test := range []struct {
		name                 string
		bot, named, readonly bool
	}{
		{"bot", true, true, false}, {"group", true, false, false},
		{"history", true, true, true}, {"task", false, false, true},
		{"database", false, false, false}, {"footer", false, false, false}, {"footer-history", false, false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			id, node, turn := protocol.SessionID{1}, protocol.NodeID{1}, protocol.TurnID{2}
			snapshot := protocol.DefaultSnapshot()
			snapshot.Node = node
			session := protocol.DefaultSession()
			session.ID, session.Revision = id, 1
			snapshot.Sessions = []protocol.Session{session}
			r, _, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}, nil)
			r.beginConversationFrame()
			r.conversationWatches[id] = func() {}
			feed := &conversationFeed{}
			r.conversationFeeds = map[protocol.SessionID]*conversationFeed{id: feed}
			m := &windowDockedConversation{runtime: r, session: id, readOnlyHistory: test.readonly, spec: view.ConversationSpec{
				Session: id, ReadOnly: test.readonly, HideTurnMenus: true, HideTurnChanges: test.bot,
			}}
			avatarDraws, footerDraws := 0, 0
			if test.bot {
				m.spec.DefaultSpeaker = func() view.ConversationIdentity {
					return view.ConversationIdentity{Name: "Desk", Avatar: func(*ui.Context, float32) { avatarDraws++; ui.Text("D") }}
				}
			}
			footer := ui.NewSignal("Usage pending")
			if strings.HasPrefix(test.name, "footer") {
				m.spec.ReplyFooter = func(_ *ui.Context, _ string, _ bool) {
					footerDraws++
					ui.Text(footer.Get())
				}
				m.spec.Tools = &view.ConversationToolObserver{
					Publish: func(view.ConversationToolHistory) {},
					Present: func(view.ConversationToolCall) *view.ActionCard { return nil },
				}
			}
			if test.name == "database" {
				m.spec.Tools = &view.ConversationToolObserver{Names: []string{"database_query", "database_execute"}, Publish: func(view.ConversationToolHistory) {}}
				m.tools = newDockedToolObserver(t.Context(), *m.spec.Tools)
			}
			t.Cleanup(m.close)
			draft := protocol.ConversationDraft{ID: "answer", Turn: turn, Author: "assistant"}
			if test.named {
				draft.Speaker, draft.SpeakerRole = "Member", &protocol.RoleID{3}
			}
			source := protocol.DefaultConversationSnapshot()
			source.Node, source.Page = node, cacheTestPage(id, 1, "Previous")
			source.Page.Entries[1].Speaker, source.Page.Entries[1].SpeakerRole = draft.Speaker, draft.SpeakerRole
			started := int64(2000)
			source.Page.Runs = append(source.Page.Runs, protocol.ConversationRun{Session: id, Worktree: protocol.WorktreeID{1}, Turn: turn, Sequence: 2, Revision: 1, Kind: "task", Status: "running", StartedMs: &started})
			entry := func(key, author string, parts ...protocol.ConversationPart) {
				e := protocol.ConversationEntry{ID: key, Author: author, Turn: turn, Sequence: uint64(len(source.Page.Entries) + 1), Parts: parts}
				if author == "assistant" {
					e.Speaker, e.SpeakerRole = draft.Speaker, draft.SpeakerRole
				}
				source.Page.Entries = append(source.Page.Entries, e)
			}
			file := protocol.Attachment{ID: protocol.AttachmentID{1}, Spec: protocol.AttachmentSpec{Name: "guide.txt", MediaType: "text/plain", Size: 100, Revision: "r1", Worktree: protocol.WorktreeID{1}}}
			entry("input", "user", protocol.ConversationPart{Kind: "text", Data: "Inspect this file"}, protocol.ConversationPart{Kind: "attachment", Data: file})
			for i := range 4 {
				key := fmt.Sprintf("call-%d", i)
				entry(key, "assistant", transcriptTool(key, "read_file"))
				result := transcriptResult(key, "read_file")
				summary := result.Data.(protocol.ConversationPartToolResultPayload).Summary
				summary.HasDetails, summary.Path = true, &key
				entry(key+"-result", "tool", result)
			}
			source.Sequence = uint64(len(source.Page.Entries))
			p := client.NewConversationProjection(node, id, 1)
			apply := func(update protocol.Update) {
				t.Helper()
				if got, err := p.Apply(1, update); err != nil || got != client.Applied {
					t.Fatalf("apply %s: %v %v", update.Kind, got, err)
				}
			}
			apply(protocol.Update{Kind: "conversation_snapshot", Data: source})
			seq := source.Sequence
			var prepared *preparedConversation
			publish := func(text string) {
				t.Helper()
				seq++
				draft.Parts = []protocol.ConversationPart{{Kind: "text", Data: text}}
				apply(protocol.Update{Kind: "conversation_frame", Data: protocol.ConversationFrame{Node: node, Session: id, Sequence: seq, Change: protocol.ConversationChange{Kind: "delta", Data: draft}}})
				prepared = r.prepareConversationWith(id, client.ConversationState{Connected: true, Snapshot: *p.Snapshot()}, "en", prepared)
				feed.latest.Store(prepared)
				r.takeSessionUpdate(id)
			}
			publish(strings.Repeat("```go\nfmt.Println(42)\n```\n\n", 3) + "Start here")
			tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); m.render(c) }, 1024, 1300, "en")
			defer tt.Close()
			defer assertDockedDiagnostics(t, tt)
			frame := func() { tt.Frame(); tt.Frame() }
			frame()
			if !tt.HasText("Start here") || !tt.HasText("Accepted reply") || !tt.HasText("guide.txt") {
				t.Fatal(tt.Texts())
			}
			label := i18n.In("en", "tool_summary_explored") + " " + i18n.In("en", "tool_summary_read", "count", 4)
			button, ok := tt.AccessByRole(ui.RoleButton, label)
			if !ok || button.Expanded {
				t.Fatalf("missing tool summary %q in %q", label, tt.Texts())
			}
			before := len(tt.Remakes())
			point := button.Bounds.Center()
			tt.Press(point, 0)
			tt.Frame()
			r.App.NotifySessionOn(node.String(), id.String())
			frame()
			publish(" next")
			frame()
			tt.Release(point)
			frame()
			avatars, footers := avatarDraws, footerDraws
			for range 8 {
				publish(" next")
				frame()
			}
			if avatarDraws != avatars || footerDraws != footers {
				t.Fatalf("unrelated stream redrew %d avatars and %d footers", avatarDraws-avatars, footerDraws-footers)
			}
			if m.spec.ReplyFooter != nil {
				if footers == 0 || !tt.HasText("Usage pending") {
					t.Fatal("missing usage footer")
				}
				footer.Set("Usage available")
				frame()
				if !tt.HasText("Usage available") || tt.HasText("Usage pending") {
					t.Fatal("footer ignored its own update")
				}
			}
			button, ok = tt.AccessByRole(ui.RoleButton, label)
			if !ok || !button.Expanded || !tt.HasText("Start here"+strings.Repeat(" next", 9)) {
				t.Fatalf("lost expansion or text: %q", tt.Texts())
			}
			for _, rec := range tt.Remakes()[before:] {
				if rec.Remade() && strings.Contains(rec.At, "/conversation/transcript_list.go:") {
					t.Fatalf("docked message replaced during text output: %+v", rec)
				}
			}
		})
	}
}
