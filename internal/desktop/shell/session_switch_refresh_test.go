package shell

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestSessionSwitchKeepsTranscriptForTabState(t *testing.T) {
	data := &viewmodel.Data{Workspace: &viewmodel.Workspace{}}
	for _, id := range []string{"first", "second"} {
		reply := conversation.Reply{Status: conversation.Completed, Blocks: []conversation.Block{{Text: "Answer " + id}}}
		turn := conversation.Turn{ID: "turn-" + id, User: "Prompt " + id, Reply: reply}
		data.Unassigned = append(data.Unassigned, &viewmodel.Conversation{ID: id, Title: id, Turns: []conversation.Turn{turn}})
	}
	a := NewLiveWithAssembly(data, TestHarnessAssembly())
	a.focusPane(session("first"))
	feeds := map[string]*splitFeedActions{}
	a.Hooks.Conversation = func(c *ui.Context, cv *viewmodel.Conversation, comp *composer.State) (*composer.Context, ConversationActions) {
		feed := feeds[cv.ID]
		if feed == nil {
			feed = &splitFeedActions{actions: &actions{a: a, c: c, cv: cv, comp: comp}, generation: 1}
			feeds[cv.ID] = feed
		}
		a.TrackSession(cv.Node, cv.ID, cv)
		return &composer.Context{}, feed
	}
	tt := uitest.Fast(a.View, 1280, 820, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	if !tt.HasText("Answer first") || a.tabClosable() {
		t.Fatal("missing initial selection without a tab")
	}
	check := func(id string, wantMounts int, change func()) {
		t.Helper()
		before := len(tt.Remakes())
		change()
		for range 4 {
			tt.Frame()
			if !tt.HasText("Answer "+id) || len(a.sessions) != 1 {
				t.Fatalf("no stable session %q: %d, %v", id, len(a.sessions), tt.Texts())
			}
		}
		mounts := 0
		for _, r := range tt.Remakes()[before:] {
			if strings.Contains(r.At, "/conversation/transcript_list.go:") && r.Made > 0 {
				mounts++
			}
		}
		if mounts != wantMounts {
			t.Errorf("session %s mounted %d times, want %d", id, mounts, wantMounts)
		}
	}
	check("first", 0, func() { a.OpenConversation("first") })
	check("second", 1, func() { a.OpenConversation("second") })
	for _, id := range []string{"first", "second", "first", "second"} {
		tab, ok := headerButton(tt, id)
		if !ok {
			t.Fatalf("missing tab %s", id)
		}
		check(id, 1, func() { tt.ClickAt(tab.Bounds.Center()) })
		check(id, 0, func() { a.NotifySession(id); a.Notify() })
	}
	check("first", 1, func() { tt.Key(ui.Cmd, ui.KeyW) })
	check("first", 0, func() { tt.Key(ui.Cmd, ui.KeyW) })
	if a.tabClosable() {
		t.Fatal("last tab did not close")
	}
}
