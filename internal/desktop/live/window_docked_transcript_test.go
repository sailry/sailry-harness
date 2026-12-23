package live

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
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
		{"bot", true, true, false}, {"handoff", true, true, false}, {"group", true, false, false},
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
			input := "guide.txt"
			if test.name == "handoff" {
				// The run has started but the page has not supplied its user entry.
				input = "Local message"
				r.composerOutgoing = map[string]*conversationOutgoing{id.String(): {turn: turn, input: conversation.Turn{ID: "outgoing/" + id.String(), User: input, InputOnly: true, Arriving: true}}}
			} else {
				entry("input", "user", protocol.ConversationPart{Kind: "text", Data: "Inspect this file"}, protocol.ConversationPart{Kind: "attachment", Data: file})
			}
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
			if !tt.HasText("Start here") || !tt.HasText("Accepted reply") || !tt.HasText(input) {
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

// Hold a table larger than the remount warning threshold in view while
// the sidebar opens, receives the live page and handles Node notifications.
func TestBotSidebarTranscript(t *testing.T) {
	for _, tc := range []struct{ history, active bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		history := tc.history
		t.Run(fmt.Sprintf("history=%v/active=%v", history, tc.active), func(t *testing.T) {
			id := protocol.SessionID{1}
			snapshot := protocol.DefaultSnapshot()
			snapshot.Node = protocol.NodeID{1}
			session := protocol.DefaultSession()
			session.ID, session.Revision = id, 1
			snapshot.Sessions = []protocol.Session{session}
			src := &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snapshot}}
			r, _, _ := newWindowServicesFixture(t, src, nil)
			r.beginConversationFrame()
			r.conversationWatches[id] = func() {}
			feed := &conversationFeed{}
			r.conversationFeeds = map[protocol.SessionID]*conversationFeed{id: feed}
			m := &windowDockedConversation{runtime: r, session: id, readOnlyHistory: history, spec: view.ConversationSpec{
				Session: id, ReadOnly: history, HideTurnMenus: true, HideTurnChanges: true,
				DefaultSpeaker: func() view.ConversationIdentity {
					return view.ConversationIdentity{Name: "Desk", AvatarKey: "desk", Avatar: func(*ui.Context, float32) { ui.Text("D") }}
				},
			}}
			t.Cleanup(m.close)
			page := cacheTestPage(id, 1, "Bot report")
			page.Entries[0].TimestampMs = *page.Runs[0].StartedMs
			page.Entries[1].TimestampMs = *page.Runs[0].FinishedMs
			page.Entries[1].Parts[0].Data = "|A|B|C|\n|---|---|---|\n" + strings.Repeat("|one|two|three|\n", 10)
			if tc.active {
				page.Runs[0].Status = "running"
				page.Runs[0].FinishedMs = nil
				page.Entries[1].Parts = append(page.Entries[1].Parts, transcriptTool("check-tool", "read_file"))
			}
			feed.latest.Store(openingPresentation(id, client.ConversationState{Loading: true}, page, "en"))
			r.takeSessionUpdate(id)
			tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); m.render(c) }, 1024, 1150, "en")
			defer tt.Close()
			defer assertDockedDiagnostics(t, tt)
			frame := func() { tt.Frame(); tt.Frame() }
			frame()
			check := func(stage string, update func()) {
				t.Helper()
				before := len(tt.Remakes())
				update()
				frame()
				if !tt.HasText("Bot report") || !tt.HasText("three") {
					t.Fatalf("%s lost the report: %q", stage, tt.Texts())
				}
				for _, rec := range tt.Remakes()[before:] {
					if rec.Remade() && strings.Contains(rec.At, "/conversation/transcript_list.go:") {
						t.Errorf("%s replaced %d nodes with %d at %s", stage, rec.Retired, rec.Made, rec.At)
					}
				}
			}
			notify := func() { r.App.NotifySessionOn(snapshot.Node.String(), id.String()) }
			for range 4 {
				check("preview", notify)
			}
			if tc.active {
				// A running preview is unsynced. Its actions must follow
				// the live owner once the real snapshot arrives.
				page.Entries[1].Parts[0].Data = "Live report"
				feed.latest.Store(r.prepareConversation(id, client.ConversationState{Connected: true, Snapshot: protocol.ConversationSnapshot{Node: snapshot.Node, Page: page}}, "en"))
				r.takeSessionUpdate(id)
				frame()
				if !tt.HasText("Live report") || tt.HasText("three") {
					t.Fatalf("stale preview: %q", tt.Texts())
				}
				return
			}
			check("handoff", func() {
				feed.latest.Store(r.prepareConversation(id, client.ConversationState{Connected: true, Snapshot: protocol.ConversationSnapshot{Node: snapshot.Node, Page: page}}, "en"))
				r.takeSessionUpdate(id)
			})
			refresh := func() {
				t.Helper()
				src.snapshot.Cursor++
				if err := r.controller.Refresh(t.Context()); err != nil {
					t.Fatal(err)
				}
				notify()
			}
			for range 6 {
				check("session notification", notify)
				check("unrelated inventory", refresh)
			}
			if feed.bound == nil || feed.pageRevision == 0 {
				t.Fatal("the table never received the live feed")
			}
			catalog := r.dockedCatalogRevision()
			src.snapshot.Roles = []protocol.RoleProfile{{ID: protocol.RoleID{1}, Name: "Reviewer"}}
			check("new unrelated speaker", refresh)
			if r.dockedCatalogRevision() == catalog {
				t.Fatal("a new speaker was not published")
			}
			catalog = r.dockedCatalogRevision()
			src.snapshot.Roles = []protocol.RoleProfile{{ID: protocol.RoleID{1}, Name: "Reviewer", Revision: 2}}
			check("unchanged speaker", refresh)
			if r.dockedCatalogRevision() != catalog {
				t.Fatal("an unrelated role edit invalidated the speaker catalog")
			}
			if history {
				return
			}
			// An admitted turn can wait for its user entry through many
			// sidebar notifications. Keep the previous table interactive.
			turnID := protocol.TurnID{2}
			pending := &conversationOutgoing{node: snapshot.Node.String(), input: conversation.Turn{ID: "outgoing/" + id.String(), User: "Send this", InputOnly: true, Arriving: true}, turn: turnID}
			r.composerOutgoing = map[string]*conversationOutgoing{id.String(): pending}
			check("sending", notify)
			page.Queue.Items = []protocol.ConversationPending{{Turn: turnID, Kind: "task", Ready: true, Preview: "Send this"}}
			feed.latest.Store(r.prepareConversation(id, client.ConversationState{Connected: true, Snapshot: protocol.ConversationSnapshot{Node: snapshot.Node, Page: page}}, "en"))
			r.takeSessionUpdate(id)
			frame()
			admitted := false
			for cv, p := range r.conversationPresentations {
				if cv.ID == id.String() && p.overlay == pending {
					admitted = true
				}
			}
			if !admitted || !tt.HasText("Send this") {
				t.Fatalf("missing admitted input: %q", tt.Texts())
			}
			for range 36 {
				check("admitted", notify)
			}

		})
	}
}
