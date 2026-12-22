package transfers

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
)

func TestInstallationRingOnlyPaintsChangedProgress(t *testing.T) {
	q := &Queue{Entries: []Entry{{Key: "a", Status: Running, Percent: 25, Connected: true}}}
	queue := ui.NewSignal(q)
	tt := transferTester(t, func(c *ui.Context) {
		Button(c, queue, ui.NewSignal(false), nil)
	})
	before := tt.Stats().Frames
	queue.Notify()
	tt.Frame()
	if tt.Stats().Frames != before {
		t.Fatal("unchanged queue repainted the progress ring")
	}
	q.Entries[0].Percent = 45
	queue.Notify()
	tt.Frame()
	if tt.Stats().Frames == before {
		t.Fatal("changed progress failed to repaint the ring")
	}
}

func TestInstallationsPopover(t *testing.T) {
	e := Entry{Key: "a", Title: "Package A", Status: Failed, Error: "failure", Actionable: true, Retryable: true}
	q := &Queue{Entries: []Entry{e}}
	queue, open := ui.NewSignal(q), ui.NewSignal(false)
	var retried Entry
	tt := transferTester(t, func(c *ui.Context) {
		ui.Column().Style(s.Size(s.Fill), s.Align(s.Start), s.Padding(12)).Children(func() {
			Button(c, queue, open, func(entry Entry) { retried = entry })
		})
	})
	clickButton(t, tt, "installation_title")
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	trigger, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "installation_title"))
	if !ok || !open.Peek() || !trigger.Expanded || trigger.HasPopup != ui.PopupDialog {
		t.Fatalf("trigger = %+v, open=%v", trigger, open.Peek())
	}
	hover := func() {
		t.Helper()
		title, ok := tt.AccessNamed(e.Title)
		if !ok || title.Bounds.X <= trigger.Bounds.X+trigger.Bounds.W {
			t.Fatalf("row missing to right of trigger: %+v, texts %v", title, tt.Texts())
		}
		tt.MoveTo(title.Bounds.Center())
		tt.Frame()
	}
	hover()
	clickButton(t, tt, "installation_retry")
	if retried != e || q.Entries[0].Status != Starting || q.Entries[0].Error != "" || !open.Peek() {
		t.Fatalf("retry = %+v, queue=%+v, open=%v", retried, q.Entries, open.Peek())
	}
	hover()
	clickButton(t, tt, "installation_remove")
	if Visible(q) || !open.Peek() {
		t.Fatalf("remove: queue=%+v, open=%v", q.Entries, open.Peek())
	}
	if _, ok := tt.AccessNamed(i18n.In("en", "installation_empty")); !ok {
		t.Fatalf("empty result missing: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if open.Peek() {
		t.Fatal("Escape did not close installations")
	}
}

func TestInstallationOwnerActions(t *testing.T) {
	e := Entry{Key: "a", Title: "Package A", Status: Failed, Actionable: true, Retryable: true}
	q := &Queue{Entries: []Entry{e}}
	queue, open := ui.NewSignal(q), ui.NewSignal(true)
	tt := transferTester(t, func(c *ui.Context) {
		ui.Column().Style(s.Size(s.Fill), s.Align(s.Start), s.Padding(12)).Children(func() {
			Button(c, queue, open, nil)
		})
	})
	title, ok := tt.AccessNamed(e.Title)
	if !ok {
		t.Fatal("missing installation row")
	}
	tt.MoveTo(title.Bounds.Center())
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "installation_retry")); ok {
		t.Fatal("offered retry without a handler")
	}
	var retried, dismissed Entry
	q.RetryAction = func(entry Entry) { retried = entry }
	q.Dismiss = func(entry Entry) { dismissed = entry }
	queue.Notify()
	tt.Frame()
	clickButton(t, tt, "installation_retry")
	clickButton(t, tt, "installation_remove")
	if retried != e || dismissed != e || len(q.Entries) != 1 || q.Entries[0] != e {
		t.Fatalf("owner callbacks: retry=%+v dismiss=%+v entries=%+v", retried, dismissed, q.Entries)
	}
}
