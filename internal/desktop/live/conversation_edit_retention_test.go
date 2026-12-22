package live

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestInlineEditRetainsReplyAcrossQueuePublications(t *testing.T) {
	id := protocol.SessionID{1}
	snapshot := protocol.DefaultConversationSnapshot()
	snapshot.Node, snapshot.Sequence = protocol.NodeID{1}, 10
	const input = "Check these files"
	snapshot.Page = cacheTestPage(id, 1, input)
	snapshot.Page.Entries[1].Parts[0].Data = "| File | Owner | Cost |\n| --- | --- | --- |\n" + strings.Repeat("| Report | Team | 3 |\n", 16)
	r, cv, _, publish := watchCallbackTranscript(t, snapshot)
	r.conversationEdits = make(map[string]conversationEdit)
	var actions *conversationActions
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		actions = &conversationActions{r: r, c: c, cv: cv, comp: r.App.Composer(cv.ID)}
		r.App.BindSession(cv.ID, func() {
			r.beginConversationFrame()
			defer r.finishConversationFrame()
			r.conversationSeen[id] = true
			state, _ := r.conversationState(id)
			r.projectWatchedConversation(c, cv, id, state)
			r.projectControls(c, cv, actions.comp)
			r.App.Messages.UpdateSession(cv.ID, cv.Turns, &cv.Session, actions)
		})
		conversation.View(c, r.App.Messages, cv.ID, cv.Turns, &cv.Session, actions)
	}, 1080, 1450, 1, "en", uitest.Quiet)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	refresh := func() { r.App.NotifySession(cv.ID); tt.Frame() }
	tt.SetFocused(true)
	tt.Frame()
	actions.Edit(cv.Turns[0].ID)
	refresh()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Updated request")
	queue := snapshot.Page.Queue
	for range 3 {
		before := len(tt.Remakes())
		queue.Revision++
		queue.Paused = !queue.Paused
		publish("queue", queue)
		refresh()
		if field, ok := tt.AccessByRole(ui.RoleTextField, i18n.In("en", "message_edit")); !ok || !field.Focused || field.Value != "Updated request" || !tt.HasText("Report") {
			t.Fatalf("lost the active editor or its reply: %v", tt.Texts())
		}
		for _, rec := range tt.Remakes()[before:] {
			if rec.Remade() && strings.Contains(rec.At, "transcript_list.go:") {
				t.Fatalf("queue update replaced the edited row: %+v", rec)
			}
		}
	}
	for _, pending := range []bool{true, false} {
		before := len(tt.Remakes())
		edit := r.conversationEdits[cv.ID]
		edit.pending = pending
		r.conversationEdits[cv.ID] = edit
		refresh()
		for _, rec := range tt.Remakes()[before:] {
			if rec.Remade() && strings.Contains(rec.At, "transcript_list.go:") {
				t.Fatalf("submission state replaced the edited row: %+v", rec)
			}
		}
		if pending {
			tt.Type("unexpected")
			tt.Frame()
		}
		if field, ok := tt.AccessByRole(ui.RoleTextField, i18n.In("en", "message_edit")); !ok || !field.Focused || field.Value != "Updated request" {
			t.Fatalf("submission changed the draft or focus: %+v", field)
		}
		if save, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "queue_save")); !ok || save.Disabled != pending {
			t.Fatalf("save control did not follow pending=%t", pending)
		}
	}
	tt.Key(0, ui.KeyEscape)
	refresh()
	if !tt.HasText(input) || tt.HasText(i18n.In("en", "queue_save")) {
		t.Fatalf("cancel did not restore the original message: %v", tt.Texts())
	}
}
