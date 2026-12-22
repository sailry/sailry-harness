package shell

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
)

// Session deliveries normally stay local. Window notifications can also
// arrive between a button's press and release, e.g. for a changed run state.
func pressDialogAcrossUpdates(t *testing.T, a *App, tt *ui.Tester, title, label string) {
	t.Helper()
	dialog, ok := tt.AccessByRole(ui.RoleDialog, i18n.In("en", title))
	if !ok {
		t.Fatalf("missing dialog %q", title)
	}
	var button ui.AccessInfo
	for _, item := range tt.AccessAll() {
		if item.Role == ui.RoleButton && item.Name == label && !item.Offscreen && dialog.Bounds.Contains(item.Bounds.Center()) {
			button = item
			break
		}
	}
	if button.Name == "" || button.Disabled {
		t.Fatalf("missing enabled %q in dialog %q", label, title)
	}
	id := a.Sidebar.Selected
	var mount *conversationMount
	for m := range a.sessions {
		if m.id == id && m.messages == a.Messages {
			mount = m
			break
		}
	}
	if mount == nil {
		t.Fatalf("session %q not mounted", id)
	}
	cv := a.Data.Find(id)
	if cv == nil || len(cv.Turns) == 0 {
		t.Fatalf("expected a conversation with history: %q", id)
	}
	point := button.Bounds.Center()
	tt.Press(point, 0)
	tt.Frame()
	before := mount.version.Peek()
	// Use a multi-row answer so a replacement would also tear down
	// table cells, text selections and the visible question history.
	cv.Turns[len(cv.Turns)-1].Reply = conversation.Reply{
		Status: conversation.Running, Phase: conversation.Generating,
		Blocks: []conversation.Block{{Text: "|Column|Status|\n|---|---|\n" + strings.Repeat("|Markdown|Ready|\n", 32)}},
	}
	a.NotifySession(id)
	tt.Frame()
	if mount.version.Peek() == before || !a.Composer(id).Running {
		t.Fatal("session notification was not delivered")
	}
	beforeRefresh := len(tt.Remakes())
	for range 3 {
		a.Notify()
		tt.Frame()
	}
	if !tt.HasText("Ready") {
		t.Fatal("missing table behind the dialog")
	}
	for _, rec := range tt.Remakes()[beforeRefresh:] {
		if rec.Remade() && strings.Contains(rec.At, "/conversation/transcript_list.go:") && rec.Retired != 0 {
			t.Errorf("background transcript replaced during a dialog press: %+v", rec)
			break
		}
	}
	tt.Release(point)
	tt.Frame()
}

func TestSelectionDialogPressAcrossUpdates(t *testing.T) {
	a, tt := newFastTester(t)
	a.Preview = false
	const text = "Read this selection"
	id := a.Sidebar.Selected
	calls := 0
	a.Hooks.ReaderActive = func(key string) bool { return key == "selection/"+id && calls == 1 }
	a.Hooks.ReadSelection = func(chat, got string) {
		if chat != id || got != text {
			t.Fatalf("unexpected selection: %q, %q", chat, got)
		}
		calls++
	}
	a.ShowSelection(text)
	still(tt)
	pressDialogAcrossUpdates(t, a, tt, "selection_title", i18n.In("en", "reader_read"))
	if calls != 1 || !a.selected.open {
		t.Fatalf("read click: calls=%d open=%v", calls, a.selected.open)
	}
	pressDialogAcrossUpdates(t, a, tt, "selection_title", i18n.In("en", "reader_stop"))
	if calls != 2 {
		t.Fatalf("stop click: calls=%d", calls)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "reader_read")); !ok {
		t.Fatal("reader state did not return to idle")
	}
}

func TestSearchDialogPressAcrossUpdates(t *testing.T) {
	a, tt := newFastTester(t)
	a.Preview = false
	tt.Key(ui.Cmd, ui.KeyK)
	still(tt)
	pressDialogAcrossUpdates(t, a, tt, "search", i18n.In("en", "shell_sessions"))
	if !a.search.open || a.search.folder != "sessions" {
		t.Fatalf("folder click lost: %+v", a.search)
	}
	input, ok := tt.AccessByRole(ui.RoleTextField, i18n.In("en", "search"))
	if !ok {
		t.Fatal("missing search field")
	}
	tt.ClickAt(input.Bounds.Center())
	tt.Type("neutral theme")
	tt.Frame()
	pressDialogAcrossUpdates(t, a, tt, "search", "Port the neutral theme tokens")
	if a.search.open || a.Sidebar.Selected != "sailry-go/theme" {
		t.Fatalf("result click: open=%v session=%q", a.search.open, a.Sidebar.Selected)
	}
}
