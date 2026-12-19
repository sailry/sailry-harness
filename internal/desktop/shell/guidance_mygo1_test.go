//go:build mygo1

package shell

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

// queueButtons returns the buttons named name, and how many are disabled.
func queueButtons(tt *ui.Tester, name string) (all, disabled int) {
	for _, e := range tt.AccessAll() {
		if e.Role == ui.RoleButton && e.Name == name {
			all++
			if e.Disabled {
				disabled++
			}
		}
	}
	return all, disabled
}

// unfoldQueue clicks the queue tray's header, which shows its rows: the tray
// is folded until the user unfolds it.
func unfoldQueue(t *testing.T, tt *ui.Tester) {
	t.Helper()
	for _, e := range tt.AccessAll() {
		if e.Role != ui.RoleButton || e.Expanded {
			continue
		}
		for _, locale := range []string{"en", "zh-CN"} {
			for n := 1; n < 40; n++ {
				name := i18n.In(locale, "queue_messages_count", "count", n)
				if n == 1 {
					name = i18n.In(locale, "queue_messages_one")
				}
				if e.Name == name {
					tt.ClickAt(ui.Point{X: e.Bounds.X + e.Bounds.W/2, Y: e.Bounds.Y + e.Bounds.H/2})
					tt.Frame()
					tt.Advance(300 * time.Millisecond)
					tt.Frame()
					return
				}
			}
		}
	}
	t.Fatalf("no folded queue tray: %q", tt.Texts())
}

// Enter with text while a reply runs guides it: the message waits in the
// queue with its guidance pending, the button stays Stop, and the row
// offers Withdraw with Edit and Remove disabled and Send now hidden.
// Withdraw puts it back in the queue.
func TestComposerGuidesRunningTurn(t *testing.T) {
	a, tt := newFastTester(t)
	cv := a.Data.Find(preview.Big)
	comp := a.Composer(preview.Big)
	if !cv.Running() {
		t.Fatal("the big conversation does not run")
	}
	unfoldQueue(t, tt)
	n, turns := len(cv.Queue), len(cv.Turns)
	click(t, tt, i18n.In("en", "composer"))
	tt.Type("Use the attached sample")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !cv.Running() || len(cv.Turns) != turns || comp.Draft != "" {
		t.Fatalf("Enter did not guide: running %v, %d turns, draft %q", cv.Running(), len(cv.Turns), comp.Draft)
	}
	if len(cv.Queue) != n+1 || cv.Queue[n].Text != "Use the attached sample" || !cv.Queue[n].Guided {
		t.Fatalf("no pending guidance: %+v", cv.Queue)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "chat_stop")); !ok {
		t.Error("the button is not Stop")
	}
	if all, _ := queueButtons(tt, i18n.In("en", "queue_withdraw")); all != 1 {
		t.Fatalf("%d Withdraw buttons", all)
	}
	if all, off := queueButtons(tt, i18n.In("en", "queue_send_now")); all != n || off != 0 {
		t.Errorf("queue_send_now: %d buttons, %d disabled", all, off)
	}
	if all, off := queueButtons(tt, i18n.In("en", "queue_delete")); all != n+1 || off != 1 {
		t.Errorf("queue_delete: %d buttons, %d disabled", all, off)
	}
	if _, off := queueButtons(tt, i18n.In("en", "queue_edit")); off != 1 {
		t.Errorf("%d Edit buttons disabled", off)
	}
	tt.Advance(time.Second)
	tt.Frame()
	clickButton(t, tt, i18n.In("en", "queue_withdraw"))
	tt.Frame()
	if cv.Queue[n].Guided || !cv.Running() {
		t.Fatalf("Withdraw: %+v, running %v", cv.Queue[n], cv.Running())
	}
	if all, _ := queueButtons(tt, i18n.In("en", "queue_withdraw")); all != 0 {
		t.Error("Withdraw stays after withdrawing")
	}
	t.Run("composer parity", composerParity)
	t.Run("attachment picker", attachmentPicker)
}

// Send now joins a queued message to the running reply without stopping
// it; Enter in an empty draft does so for the first message not guiding
// yet, and sends it once nothing runs.
func TestQueueSendNowGuides(t *testing.T) {
	a, tt := newTester(t)
	cv := a.Data.Find(preview.Big)
	first, text, second := cv.Queue[0].ID, cv.Queue[0].Text, cv.Queue[1].ID
	unfoldQueue(t, tt)
	var send ui.AccessInfo
	for _, e := range tt.AccessAll() {
		if e.Role == ui.RoleButton && e.Name == i18n.In("en", "queue_send_now") && (send.Name == "" || e.Bounds.Y < send.Bounds.Y) {
			send = e
		}
	}
	if send.Name == "" {
		t.Fatal("no Send now")
	}
	tt.ClickAt(ui.Point{X: send.Bounds.X + send.Bounds.W/2, Y: send.Bounds.Y + send.Bounds.H/2})
	tt.Frame()
	if !cv.Running() || cv.Queue[0].ID != first || !cv.Queue[0].Guided {
		t.Fatalf("Send now: running %v, %+v", cv.Running(), cv.Queue)
	}
	click(t, tt, i18n.In("en", "composer"))
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !cv.Running() || !cv.Queue[1].Guided {
		t.Fatalf("an empty Enter did not guide the next message: %+v", cv.Queue)
	}
	preview.Stop(cv)
	a.Notify()
	tt.Frame()
	if cv.Queue[0].Guided || cv.Queue[1].Guided {
		t.Fatalf("the stopped reply kept the guidance: %+v", cv.Queue)
	}
	turns := len(cv.Turns)
	click(t, tt, i18n.In("en", "composer"))
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(cv.Turns) != turns+1 || cv.Turns[turns].User != text || cv.Queue[0].ID != second || !cv.Playing() {
		t.Fatalf("an idle empty Enter did not send the first message: %d turns, %+v", len(cv.Turns), cv.Queue)
	}
}
