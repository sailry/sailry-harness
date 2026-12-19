//go:build mygo1

package composer_test

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// owner is a composer's owner that counts what the queue's rows ask of it.
type owner struct {
	composer.Actions
	asked int
}

func (o *owner) SendQueued(string)            { o.asked++ }
func (o *owner) RemoveQueued(string)          { o.asked++ }
func (o *owner) WithdrawGuidance(string)      { o.asked++ }
func (o *owner) Discard(*composer.Attachment) {}

// removedCopy is the copy the queue strip dropped (AGENTS.md, Removed UI): the
// reasons a row or a held background result waited on.
var removedCopy = []string{"Held", "Paused", "Paused after stop", "Paused after interruption", "Not sent",
	"Held at automatic limit", "Held after failure", "暂缓", "已暂停", "停止后暂停", "中断后暂停", "未发送", "已达自动续接上限", "失败后暂缓"}

const testScale = uitest.Scale

// tray draws the composer over ctx in an 760 by 640 window.
func tray(locale string, ctx func() *composer.Context) *ui.Tester {
	return trayOf(composer.New(preview.DemoModel), &owner{}, locale, ctx)
}

// trayOf is tray for a composer's state and its owner.
func trayOf(state *composer.State, actions composer.Actions, locale string, ctx func() *composer.Context) *ui.Tester {
	tt, _ := mountedTray(state, actions, locale, ctx)
	return tt
}

func mountedTray(state *composer.State, actions composer.Actions, locale string, ctx func() *composer.Context) (*ui.Tester, func()) {
	model := ctx()
	tt := uitest.Fast(func(c *ui.Context) {
		kit.SetPreferences(c, kit.Preferences{})
		ui.Column().Style(style.Size(style.Fill), style.Justify(style.End)).Children(func() { composer.View(c, state, model, actions) })
	}, 760, 640, locale)
	return tt, func() { *model = *ctx(); state.Refresh(composer.QueuePart, composer.NoticePart) }
}

// queueHeader is the tray's header, the button named by the n messages
// waiting.
func queueHeader(tt *ui.Tester, locale string, n int) (ui.AccessInfo, bool) {
	name := i18n.In(locale, "queue_messages_count", "count", n)
	if n == 1 {
		name = i18n.In(locale, "queue_messages_one")
	}
	return tt.AccessByRole(ui.RoleButton, name)
}

// fold clicks the tray's header, which folds or unfolds the rows, and lets
// them come or go.
func fold(t *testing.T, tt *ui.Tester, locale string, n int) {
	t.Helper()
	header, ok := queueHeader(tt, locale, n)
	if !ok {
		t.Fatalf("no header for %d queued: %q", n, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: header.Bounds.X + header.Bounds.W/2, Y: header.Bounds.Y + header.Bounds.H/2})
	settle(tt)
}

func settle(tt *ui.Tester) {
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
}

// buttons counts the buttons named name.
func buttons(tt *ui.Tester, name string) (n int) {
	for _, e := range tt.AccessAll() {
		if e.Role == ui.RoleButton && e.Name == name {
			n++
		}
	}
	return n
}

// The queue tray lists queued input only, for the demo's conversations as
// for a live session's: each row is its text, with no word on why it waits,
// and a conversation without queued input draws no tray, whatever
// background work it holds. One message is its row alone; from two, the
// tray's header counts the messages and folds the rows away: folded until
// the user unfolds it (fold).
func TestQueueTray(t *testing.T) {
	uitest.Parallel(t)
	for _, locale := range []string{"en", "zh-CN"} {
		d := preview.Demo(locale, "local")
		for _, id := range []string{preview.DemoStart, "harbor-api/deploy", "harbor-api/flaky-test", "harbor-api/invoices",
			"lumen-web/review", "lumen-web/audit", "chat/translate"} {
			t.Run(locale+"/"+id, func(t *testing.T) {
				uitest.Parallel(t)
				cv := d.Find(id)
				if cv == nil {
					t.Fatal("not a demo conversation")
				}
				tt := tray(locale, func() *composer.Context {
					ctx := preview.DemoComposer(d, cv, cv.Worktree)
					ctx.Activity.Connected = true
					return ctx
				})
				// Folded, as a conversation starts: the header alone, or one
				// message's row without a header.
				folds := len(cv.Queue) > 1
				for _, q := range cv.Queue {
					if q.Text != "" && !q.Notice && tt.HasText(q.Text) == folds {
						t.Errorf("%d queued: %q shown %v", len(cv.Queue), q.Text, !folds)
					}
				}
				if header, ok := queueHeader(tt, locale, len(cv.Queue)); ok != folds || header.Expanded {
					t.Errorf("header %+v, shown %v, for %d queued", header, ok, len(cv.Queue))
				}
				if folds {
					fold(t, tt, locale, len(cv.Queue))
				}
				for _, q := range cv.Queue {
					if q.Text != "" && !q.Notice && !tt.HasText(q.Text) {
						t.Errorf("the tray does not show %q: %q", q.Text, tt.Texts())
					}
				}
				for _, text := range tt.Texts() {
					if slices.Contains(removedCopy, text) {
						t.Errorf("the tray says why a row waits: %q", text)
					}
				}
				_, drawn := tt.Find(i18n.In(locale, "queue_count", "count", len(cv.Queue)))
				if drawn != (len(cv.Queue) > 0) {
					t.Errorf("tray drawn %v for %d queued", drawn, len(cv.Queue))
				}
			})
		}
	}
	// Background commands, running or finished, are the activity strip's:
	// they never open the tray.
	t.Run("background work alone draws no tray", func(t *testing.T) {
		uitest.Parallel(t)
		tt := tray("en", func() *composer.Context {
			return &composer.Context{Activity: composer.Activity{Connected: true, Commands: []composer.Command{
				{ID: "soak", Command: "go test ./internal/booking -race -count=500"},
			}}}
		})
		if _, drawn := tt.Find(i18n.In("en", "queue_count", "count", 0)); drawn {
			t.Fatalf("a tray without queued input: %q", tt.Texts())
		}
		if _, drawn := tt.Find(i18n.In("en", "queue_messages_count", "count", 0)); drawn {
			t.Fatalf("a header without queued input: %q", tt.Texts())
		}
	})
	t.Run("fold", foldTests)
}

// four is a queue of four messages, the last with a file.
func four() []composer.Queued {
	return []composer.Queued{
		{ID: "a", Text: "Add a Retry-After header"},
		{ID: "b", Text: "Keep the counters in Redis"},
		{ID: "c", Text: "Guide the running reply", Guided: true, Joining: true},
		{ID: "d", Text: "Match the budgets in this sheet", Attachments: []*composer.Attachment{{ID: "f", Name: "plan.csv", Status: composer.Ready, Progress: 1}}},
	}
}

// foldTests are the header's: the tray is folded until the user unfolds it,
// per composer, by a click, Enter or Space; a message being edited is never
// folded away.
func foldTests(t *testing.T) {
	uitest.Parallel(t)
	texts := func(tt *ui.Tester, queue []composer.Queued) (n int) {
		for _, q := range queue {
			if tt.HasText(q.Text) {
				n++
			}
		}
		return n
	}
	// line reports whether the hairline is drawn: a row of the border's
	// color across the tray, under the header.
	line := func(tt *ui.Tester, header ui.Rect) bool {
		img := tt.Image()
		scale := float32(img.Bounds().Dx()) / 760
		ground := img.At(int((header.X+header.W/2)*scale), int((header.Y+header.H-2)*scale))
		y := int((header.Y + header.H + 4.5) * scale)
		// The frosted fills carry a level or two of dither. The hairline is
		// the border, tens of levels darker than the tray above it and than
		// what lies 2 DIPs below it; the composer's edge, where a folded
		// tray tucks behind it, differs from the tray but continues below.
		gr, gg, gb, _ := ground.RGBA()
		below := int((header.Y + header.H + 6.5) * scale)
		for x := int((header.X + 16) * scale); x < int((header.X+header.W-16)*scale); x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			br, bg, bb, _ := img.At(x, below).RGBA()
			if max(diff(r, gr), diff(g, gg), diff(b, gb)) <= 4<<8 || max(diff(r, br), diff(g, bg), diff(b, bb)) <= 4<<8 {
				return false
			}
		}
		return true
	}
	en := func(key string) string { return i18n.In("en", key) }
	view := func(queue *[]composer.Queued) func() *composer.Context {
		return func() *composer.Context {
			return &composer.Context{Queue: slices.Clone(*queue), Activity: composer.Activity{Connected: true}}
		}
	}

	t.Run("folded until clicked, then unfolded, then folded", func(t *testing.T) {
		uitest.Parallel(t)
		queue := four()
		tt := tray("en", view(&queue))
		tt.SetScale(1)
		header, ok := queueHeader(tt, "en", 4)
		if !ok || header.Expanded || !header.Focusable || header.Disabled {
			t.Fatalf("header %+v, found %v: %q", header, ok, tt.Texts())
		}
		if !tt.HasText("4 queued messages") {
			t.Errorf("the header does not count the queue: %q", tt.Texts())
		}
		if n := texts(tt, queue); n != 0 {
			t.Errorf("the folded tray shows %d rows", n)
		}
		for _, key := range []string{"queue_edit", "queue_delete", "queue_withdraw", "queue_drag"} {
			if n := buttons(tt, en(key)); n != 0 {
				t.Errorf("the folded tray has %d %q", n, en(key))
			}
		}
		// Send now is named as the composer's own Send, which stays.
		sends := buttons(tt, en("queue_send_now"))
		if sends != 1 {
			t.Errorf("the folded tray has %d %q beside the composer's", sends-1, en("queue_send_now"))
		}
		if line(tt, header.Bounds) {
			t.Error("the folded tray draws the hairline")
		}

		fold(t, tt, "en", 4)
		header, _ = queueHeader(tt, "en", 4)
		if !header.Expanded {
			t.Errorf("the unfolded header is not expanded: %+v", header)
		}
		if n := texts(tt, queue); n != 4 {
			t.Errorf("the unfolded tray shows %d rows of 4: %q", n, tt.Texts())
		}
		for key, want := range map[string]int{"queue_edit": 4, "queue_send_now": sends + 3, "queue_delete": 4, "queue_withdraw": 1, "queue_drag": 3} {
			if n := buttons(tt, en(key)); n != want {
				t.Errorf("%d %q, want %d", n, en(key), want)
			}
		}
		// The guiding row's Edit and Remove are off, and Send now is hidden
		// while guidance is already joining the active reply.
		off := 0
		var guidingText string
		for _, q := range queue {
			if q.Guided {
				guidingText = q.Text
				break
			}
		}
		var guidingRow ui.Rect
		for _, e := range tt.AccessAll() {
			if e.Name == guidingText && e.Bounds.W > guidingRow.W {
				guidingRow = e.Bounds
			}
			if e.Role == ui.RoleButton && e.Disabled && (e.Name == en("queue_edit") || e.Name == en("queue_delete")) {
				off++
			}
		}
		if off != 2 {
			t.Errorf("%d disabled Edit and Remove, want the guiding row's 2", off)
		}
		if guidingRow.W == 0 {
			t.Fatalf("guiding row %q not found in accessibility tree", guidingText)
		}
		for _, e := range tt.AccessAll() {
			cx, cy := e.Bounds.X+e.Bounds.W/2, e.Bounds.Y+e.Bounds.H/2
			if e.Role == ui.RoleButton && e.Name == en("queue_send_now") &&
				cx >= guidingRow.X && cx <= guidingRow.X+guidingRow.W && cy >= guidingRow.Y && cy <= guidingRow.Y+guidingRow.H {
				t.Errorf("guiding row unexpectedly rendered a %q button", en("queue_send_now"))
			}
		}
		if !line(tt, header.Bounds) {
			t.Error("the unfolded tray draws no hairline under its header")
		}
		// The header is the tray's first row, over the rows.
		if first, ok := tt.Find(queue[0].Text); !ok || first.Y < header.Bounds.Y+header.Bounds.H {
			t.Errorf("row %+v is not under the header %+v", first, header.Bounds)
		}

		fold(t, tt, "en", 4)
		if header, _ = queueHeader(tt, "en", 4); header.Expanded || texts(tt, queue) != 0 || line(tt, header.Bounds) {
			t.Errorf("a second click did not fold: %+v, %q", header, tt.Texts())
		}
	})

	t.Run("the count follows the queue, in both languages", func(t *testing.T) {
		uitest.Parallel(t)
		for _, row := range []struct {
			locale    string
			n         int
			want, not string
		}{
			{"en", 4, "4 queued messages", "1 queued message"},
			{"en", 2, "2 queued messages", "1 queued message"},
			{"zh-CN", 4, "4 条消息排队", ""},
			{"zh-CN", 2, "2 条消息排队", ""},
		} {
			queue := four()[:row.n]
			tt := tray(row.locale, view(&queue))
			if header, ok := tt.AccessByRole(ui.RoleButton, row.want); !ok || !tt.HasText(row.want) {
				t.Errorf("%s, %d queued: no header %q: %+v, %q", row.locale, row.n, row.want, header, tt.Texts())
			}
			if row.not != "" && tt.HasText(row.not) {
				t.Errorf("%s, %d queued: the header says %q", row.locale, row.n, row.not)
			}
		}
		// One message has no header to count it, in either language.
		for _, locale := range []string{"en", "zh-CN"} {
			queue := four()[:1]
			tt := tray(locale, view(&queue))
			if header, ok := queueHeader(tt, locale, 1); ok || tt.HasText(i18n.In(locale, "queue_messages_one")) {
				t.Errorf("%s, 1 queued: a header %+v: %q", locale, header, tt.Texts())
			}
			if !tt.HasText(queue[0].Text) {
				t.Errorf("%s, 1 queued: no row: %q", locale, tt.Texts())
			}
		}
		// The same composer, as its queue grows and shrinks.
		queue := four()[:2]
		tt, refresh := mountedTray(composer.New(preview.DemoModel), &owner{}, "en", view(&queue))
		if !tt.HasText("2 queued messages") {
			t.Fatalf("2 queued: %q", tt.Texts())
		}
		queue = four()
		refresh()
		settle(tt)
		if !tt.HasText("4 queued messages") || tt.HasText("2 queued messages") {
			t.Errorf("4 queued: %q", tt.Texts())
		}
		queue = four()[:1]
		refresh()
		settle(tt)
		if tt.HasText("1 queued message") || tt.HasText("4 queued messages") || !tt.HasText(queue[0].Text) {
			t.Errorf("1 queued: %q", tt.Texts())
		}
		// A message on its way is a row already, and counted.
		tt = tray("en", func() *composer.Context {
			return &composer.Context{Queue: four()[:1], Outgoing: &composer.Queued{Text: "On its way"}, Activity: composer.Activity{Connected: true}}
		})
		if !tt.HasText("2 queued messages") {
			t.Errorf("one queued and one on its way: %q", tt.Texts())
		}
	})

	t.Run("each composer keeps its own fold", func(t *testing.T) {
		uitest.Parallel(t)
		queue := four()
		one, other := composer.New(preview.DemoModel), composer.New(preview.DemoModel)
		tt := trayOf(one, &owner{}, "en", view(&queue))
		fold(t, tt, "en", 4)
		if texts(tt, queue) != 4 {
			t.Fatalf("the clicked composer did not unfold: %q", tt.Texts())
		}
		if tt := trayOf(other, &owner{}, "en", view(&queue)); texts(tt, queue) != 0 {
			t.Errorf("another composer unfolded with it: %q", tt.Texts())
		}
		// The same state drawn again, as its conversation shown again.
		if tt := trayOf(one, &owner{}, "en", view(&queue)); texts(tt, queue) != 4 {
			t.Errorf("the composer lost its fold: %q", tt.Texts())
		}
	})

	t.Run("the fold is kept while the queue empties and fills", func(t *testing.T) {
		uitest.Parallel(t)
		queue := four()
		tt, refresh := mountedTray(composer.New(preview.DemoModel), &owner{}, "en", view(&queue))
		fold(t, tt, "en", 4)
		queue = nil
		refresh()
		settle(tt)
		if _, ok := tt.Find(i18n.In("en", "queue_count", "count", 0)); ok {
			t.Fatalf("a tray without queued input: %q", tt.Texts())
		}
		queue = four()[:2]
		refresh()
		settle(tt)
		if texts(tt, queue) != 2 {
			t.Errorf("the tray folded when the queue emptied: %q", tt.Texts())
		}
	})

	t.Run("Enter and Space on the focused header", func(t *testing.T) {
		uitest.Parallel(t)
		queue := four()
		tt := tray("en", view(&queue))
		// Tab and Shift+Tab are the draft's own keys (queue, cycle the
		// mode), so the header takes the focus here by a click, which
		// unfolds; the keys then fold and unfold it.
		fold(t, tt, "en", 4)
		if h, _ := queueHeader(tt, "en", 4); !h.Focused || !h.Expanded {
			t.Fatalf("the clicked header: %+v", h)
		}
		tt.Key(0, ui.KeySpace)
		settle(tt)
		if h, _ := queueHeader(tt, "en", 4); h.Expanded || !h.Focused || texts(tt, queue) != 0 {
			t.Fatalf("Space did not fold: %+v, %q", h, tt.Texts())
		}
		tt.Key(0, ui.KeyEnter)
		settle(tt)
		if h, _ := queueHeader(tt, "en", 4); !h.Expanded || texts(tt, queue) != 4 {
			t.Fatalf("Enter did not unfold: %+v, %q", h, tt.Texts())
		}
		// Unfolded, the next stop after the header is in the first row.
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		first, _ := tt.Find(queue[0].Text)
		focused := false
		for _, e := range tt.AccessAll() {
			if e.Focused && e.Bounds.Y >= first.Y-16 && e.Bounds.Y <= first.Y+first.H {
				focused = true
			}
		}
		if !focused {
			t.Errorf("Tab from the header does not go to the first row")
		}
		// And back from the row to the header, before it.
		tt.Key(ui.Shift, ui.KeyTab)
		tt.Frame()
		if h, _ := queueHeader(tt, "en", 4); !h.Focused {
			t.Errorf("Shift+Tab from the first row does not go to the header: %+v", h)
		}
	})

	t.Run("a message being edited is never folded away", func(t *testing.T) {
		uitest.Parallel(t)
		queue := four()
		state := composer.New(preview.DemoModel)
		tt := trayOf(state, &owner{}, "en", view(&queue))
		fold(t, tt, "en", 4)
		edit, _ := tt.AccessByRole(ui.RoleButton, en("queue_edit"))
		tt.ClickAt(ui.Point{X: edit.Bounds.X + edit.Bounds.W/2, Y: edit.Bounds.Y + edit.Bounds.H/2})
		settle(tt)
		tt.Type(" soon")
		tt.Frame()
		// The editor's text, the caret wherever the editor put it.
		drafted := func() bool {
			area, ok := tt.AccessByRole(ui.RoleTextField, en("queue_edit"))
			return ok && len(area.Value) == len(queue[0].Text)+len(" soon") && strings.Contains(area.Value, " soon")
		}
		if !tt.HasText(en("queue_save")) || !drafted() {
			t.Fatalf("no editor: %q", tt.Texts())
		}
		// The header stays, counting, and takes no fold: by a click or a key.
		header, ok := queueHeader(tt, "en", 4)
		if !ok || !header.Expanded || !header.Disabled {
			t.Fatalf("header while editing: %+v, found %v", header, ok)
		}
		tt.SetScale(1)
		if !line(tt, header.Bounds) {
			t.Error("no hairline between the header and the editor")
		}
		tt.SetScale(testScale)
		tt.ClickAt(ui.Point{X: header.Bounds.X + header.Bounds.W/2, Y: header.Bounds.Y + header.Bounds.H/2})
		settle(tt)
		if !tt.HasText(en("queue_save")) || !drafted() {
			t.Fatalf("a click on the header hid the editor or lost its draft: %q", tt.Texts())
		}
		// Escape leaves the editor, as before, to the rows still unfolded.
		if !state.Escape(&owner{}) {
			t.Fatal("Escape did not close the editor")
		}
		settle(tt)
		if tt.HasText(en("queue_save")) || texts(tt, queue) != 4 {
			t.Errorf("after Escape: %q", tt.Texts())
		}
		if header, _ := queueHeader(tt, "en", 4); header.Disabled || !header.Expanded {
			t.Errorf("header after Escape: %+v", header)
		}
	})

	t.Run("a child session's tray", func(t *testing.T) {
		uitest.Parallel(t)
		queue := four()
		tt := tray("en", func() *composer.Context {
			return &composer.Context{Child: true, Readonly: true, Queue: slices.Clone(queue), Activity: composer.Activity{Connected: true}}
		})
		header, ok := queueHeader(tt, "en", 4)
		if !ok || header.Expanded || texts(tt, queue) != 0 {
			t.Fatalf("the child's tray is not folded under its header: %+v, %v, %q", header, ok, tt.Texts())
		}
		fold(t, tt, "en", 4)
		if texts(tt, queue) != 4 || buttons(tt, en("queue_read")) != 4 || buttons(tt, en("queue_send_now")) != 0 || buttons(tt, en("queue_drag")) != 0 {
			t.Errorf("the child's unfolded tray: %q", tt.Texts())
		}
		fold(t, tt, "en", 4)
		if texts(tt, queue) != 0 {
			t.Errorf("the child's tray did not fold: %q", tt.Texts())
		}
	})

	// The header starts as a row does: the chevron in the leading slot, the
	// label on the rows' edge, in the rows' height.
	t.Run("the header shares the rows' edges", func(t *testing.T) {
		uitest.Parallel(t)
		queue := four()
		tt := tray("en", view(&queue))
		fold(t, tt, "en", 4)
		header, _ := queueHeader(tt, "en", 4)
		label, _ := tt.Find("4 queued messages")
		row, _ := tt.Find(queue[0].Text)
		if d := label.X - row.X; d > 0.5 || d < -0.5 {
			t.Errorf("the header's label starts at %.1f, a row's at %.1f", label.X, row.X)
		}
		if header.Bounds.H != 32 {
			t.Errorf("the header is %.1f high, a row 32", header.Bounds.H)
		}
	})

	// SAILRY_UI_SHOTS=dir writes the tray folded and unfolded, dark and
	// light, to look at.
	if dir := os.Getenv("SAILRY_UI_SHOTS"); dir != "" {
		for _, dark := range []bool{true, false} {
			queue := four()
			d := preview.Demo("en", "local")
			cv := d.Find(preview.DemoStart)
			tt := tray("en", func() *composer.Context {
				ctx := preview.DemoComposer(d, cv, cv.Worktree)
				ctx.Queue, ctx.Activity = slices.Clone(queue), composer.Activity{Connected: true}
				return ctx
			})
			tt.SetScale(1)
			tt.SetDark(dark)
			settle(tt)
			name := map[bool]string{true: "dark", false: "light"}[dark]
			shoot := func(file string) {
				f, err := os.Create(filepath.Join(dir, file+"-"+name+".png"))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
			}
			shoot("queue-folded")
			header, _ := queueHeader(tt, "en", 4)
			tt.MoveTo(ui.Point{X: header.Bounds.X + 60, Y: header.Bounds.Y + 16})
			settle(tt)
			shoot("queue-folded-hover")
			fold(t, tt, "en", 4)
			tt.MoveTo(ui.Point{X: 4, Y: 4})
			settle(tt)
			shoot("queue-unfolded")
		}
	}
}

// Every row of the tray starts with the same leading slot, so the labels
// share one left edge whatever the row is: the drag handle on a row that can
// be moved, the loader on one being taken, the icon of its kind otherwise.
func TestQueueLead(t *testing.T) {
	uitest.Parallel(t)
	file := []*composer.Attachment{{ID: "f", Name: "plan.csv", Status: composer.Ready, Progress: 1}}
	rows := []composer.Queued{
		{ID: "message", Text: "Queued message"},
		{ID: "guiding", Text: "Guiding message", Guided: true, Joining: true},
		{ID: "files", Text: "Message with a file", Attachments: file},
		{ID: "compaction", Compaction: true},
		{ID: "notice", Text: "go vet ./...", Notice: true},
	}
	labels := []string{"Queued message", "Guiding message", "Message with a file", i18n.In("en", "chat_compact"), i18n.In("en", "background_notice_title")}
	drag, running := i18n.In("en", "queue_drag"), i18n.In("en", "activity_running")
	for _, row := range []struct {
		name   string
		change func(*composer.Context)
		// handles and loaders are the marks the rows draw, in order: "h" a
		// drag handle, "l" the loader, "i" the row's icon.
		marks string
	}{
		{"a conversation", func(*composer.Context) {}, "hlhhi"},
		{"read-only", func(ctx *composer.Context) { ctx.Readonly = true }, "hlhhi"},
		{"a child session", func(ctx *composer.Context) { ctx.Child, ctx.Readonly = true, true }, "iliii"},
		{"the notice is next", func(ctx *composer.Context) { slices.Reverse(ctx.Queue) }, "lhhlh"},
		{"a message on its way", func(ctx *composer.Context) { ctx.Outgoing = &composer.Queued{Text: "Outgoing message"} }, "hlhhil"},
	} {
		t.Run(row.name, func(t *testing.T) {
			uitest.Parallel(t)
			build := func() *composer.Context {
				ctx := &composer.Context{Queue: slices.Clone(rows), Activity: composer.Activity{Connected: true}}
				row.change(ctx)
				return ctx
			}
			tt := tray("en", build)
			ctx := build()
			waiting := len(ctx.Queue)
			if ctx.Outgoing != nil {
				waiting++
			}
			fold(t, tt, "en", waiting) // the rows show once unfolded
			names := make([]string, 0, len(ctx.Queue)+1)
			for _, q := range ctx.Queue {
				names = append(names, labels[slices.IndexFunc(rows, func(r composer.Queued) bool { return r.ID == q.ID })])
			}
			if ctx.Outgoing != nil {
				names = append(names, ctx.Outgoing.Text)
			}
			tt.SetScale(1)
			img := tt.Image()
			scale := float32(img.Bounds().Dx()) / 760
			findRow := func(name string) (box, text ui.Rect) {
				for _, node := range tt.AccessAll() {
					if node.Name != name || node.Offscreen || node.Bounds.W <= 0 || node.Bounds.H <= 0 {
						continue
					}
					if box.W == 0 || node.Bounds.W > box.W {
						box = node.Bounds
					}
					if text.W == 0 || node.Bounds.X > text.X {
						text = node.Bounds
					}
				}
				return box, text
			}
			inside := func(name string, box ui.Rect) bool {
				for _, node := range tt.AccessAll() {
					b := node.Bounds
					if node.Name == name && !node.Offscreen && b.W > 0 && b.H > 0 && b.X >= box.X+8 && b.X+b.W <= box.X+32.5 && b.Y >= box.Y && b.Y+b.H <= box.Y+box.H+0.5 {
						return true
					}
				}
				return false
			}
			inked := func(box ui.Rect) bool {
				ground := img.At(int((box.X+4)*scale), int((box.Y+box.H/2)*scale))
				for y := int((box.Y + 4) * scale); y < int((box.Y+box.H-4)*scale); y++ {
					for x := int((box.X + 8) * scale); x < int((box.X+32)*scale); x++ {
						if img.At(x, y) != ground {
							return true
						}
					}
				}
				return false
			}
			var boxes, texts []ui.Rect
			marks := ""
			for _, name := range names {
				box, text := findRow(name)
				if (box.W == 0 || text.X <= box.X || (len(boxes) > 0 && box.H < boxes[0].H-0.5)) && len(boxes) > 0 {
					anchor := boxes[0]
					tt.Wheel(ui.Point{X: anchor.X + anchor.W/2, Y: anchor.Y + anchor.H/2}, 0, 400, false, 0)
					tt.Frame()
					img = tt.Image()
					box, text = findRow(name)
				}
				if box.W == 0 || text.X <= box.X {
					t.Fatalf("row %q: box %+v, label %+v", name, box, text)
				}
				boxes, texts = append(boxes, box), append(texts, text)
				switch {
				case inside(drag, box):
					marks += "h"
				case inside(running, box):
					marks += "l"
				case inked(box):
					marks += "i"
				default:
					marks += "-"
					t.Errorf("row %q has an empty leading slot", name)
				}
			}
			for i, text := range texts {
				if d := text.X - texts[0].X; d > 0.5 || d < -0.5 {
					t.Errorf("row %q starts its label at %.1f, row %q at %.1f", names[i], text.X, names[0], texts[0].X)
				}
				if d := boxes[i].H - boxes[0].H; d > 0.5 || d < -0.5 || boxes[i].X != boxes[0].X {
					t.Errorf("row %q is %+v, row %q %+v", names[i], boxes[i], names[0], boxes[0])
				}
				// The slot is 24 wide after the row's padding of 8, with
				// the gap of 8 before the label.
				if d := text.X - boxes[i].X - 40; d > 0.5 || d < -0.5 {
					t.Errorf("row %q: the label starts %.1f into the row, want 40", names[i], text.X-boxes[i].X)
				}
			}
			if marks != row.marks {
				t.Errorf("leading marks %q, want %q", marks, row.marks)
			}
		})
	}
	// The demo keeps a notice row behind its messages.
	if cv := preview.Demo("en", "local").Find(preview.DemoStart); !slices.ContainsFunc(cv.Queue, func(q composer.Queued) bool { return q.Notice }) {
		t.Error("the demo's queue has no background notice")
	}
}

// One message waiting is its row alone, with its actions and no header to
// fold it; from two the header comes back, folded, and the fold the user
// chose is kept across one and back. The row's editor and a child session's
// Read work there as in an unfolded tray.
func TestQueueOneMessage(t *testing.T) {
	uitest.Parallel(t)
	en := func(key string) string { return i18n.In("en", key) }
	var queue []composer.Queued
	state := composer.New(preview.DemoModel)
	tt, refresh := mountedTray(state, &owner{}, "en", func() *composer.Context {
		return &composer.Context{Queue: slices.Clone(queue), Activity: composer.Activity{Connected: true}}
	})
	sends := buttons(tt, en("queue_send_now")) // the composer's own Send
	single := func(step string) {
		t.Helper()
		if _, ok := queueHeader(tt, "en", 1); ok {
			t.Errorf("%s: one message has a header: %q", step, tt.Texts())
		}
		if !tt.HasText(queue[0].Text) {
			t.Errorf("%s: the message is not shown: %q", step, tt.Texts())
		}
		for key, want := range map[string]int{"queue_edit": 1, "queue_send_now": sends + 1, "queue_delete": 1, "queue_drag": 1} {
			if n := buttons(tt, en(key)); n != want {
				t.Errorf("%s: %d %q, want %d", step, n, en(key), want)
			}
		}
	}
	folded := func(step string, n int) {
		t.Helper()
		if header, ok := queueHeader(tt, "en", n); !ok || header.Expanded || tt.HasText(queue[0].Text) {
			t.Errorf("%s: header %+v, found %v: %q", step, header, ok, tt.Texts())
		}
	}
	if _, drawn := tt.Find(i18n.In("en", "queue_count", "count", 0)); drawn {
		t.Fatalf("a tray without queued input: %q", tt.Texts())
	}
	queue = four()[:1]
	refresh()
	settle(tt)
	single("0 to 1")
	queue = four()[:2]
	refresh()
	settle(tt)
	folded("1 to 2", 2)
	queue = four()[:1]
	refresh()
	settle(tt)
	single("2 to 1")
	queue = nil
	refresh()
	settle(tt)
	if _, drawn := tt.Find(i18n.In("en", "queue_count", "count", 0)); drawn || tt.HasText(four()[0].Text) {
		t.Errorf("1 to 0: %q", tt.Texts())
	}
	// Unfolded at two, the tray is unfolded again when a second message
	// comes back after one.
	queue = four()[:2]
	refresh()
	settle(tt)
	fold(t, tt, "en", 2)
	queue = four()[:1]
	refresh()
	settle(tt)
	single("unfolded 2 to 1")
	queue = four()[:2]
	refresh()
	settle(tt)
	if header, ok := queueHeader(tt, "en", 2); !ok || !header.Expanded || !tt.HasText(queue[1].Text) {
		t.Errorf("unfolded 1 to 2: header %+v, found %v: %q", header, ok, tt.Texts())
	}

	// The single row's editor, by its Edit: the draft kept while the
	// queue changes under it, Escape back to the row.
	queue = four()[:1]
	refresh()
	settle(tt)
	edit, _ := tt.AccessByRole(ui.RoleButton, en("queue_edit"))
	tt.ClickAt(ui.Point{X: edit.Bounds.X + edit.Bounds.W/2, Y: edit.Bounds.Y + edit.Bounds.H/2})
	settle(tt)
	tt.Type(" soon")
	tt.Frame()
	drafted := func() bool {
		area, ok := tt.AccessByRole(ui.RoleTextField, en("queue_edit"))
		return ok && strings.Contains(area.Value, " soon")
	}
	if !tt.HasText(en("queue_save")) || !drafted() {
		t.Fatalf("no editor for the one message: %q", tt.Texts())
	}
	if _, ok := queueHeader(tt, "en", 1); ok {
		t.Errorf("the one message's editor has a header: %q", tt.Texts())
	}
	queue = append(queue, four()[1])
	refresh()
	settle(tt)
	if !tt.HasText(en("queue_save")) || !drafted() {
		t.Fatalf("a second message hid the editor or lost its draft: %q", tt.Texts())
	}
	if header, ok := queueHeader(tt, "en", 2); !ok || !header.Disabled || !header.Expanded {
		t.Errorf("header over the editor: %+v, found %v", header, ok)
	}
	queue = queue[:1]
	refresh()
	settle(tt)
	if !state.Escape(&owner{}) {
		t.Fatal("Escape did not close the editor")
	}
	settle(tt)
	single("after Escape")

	t.Run("a child session", func(t *testing.T) {
		uitest.Parallel(t)
		queue := four()[:1]
		tt := tray("en", func() *composer.Context {
			return &composer.Context{Child: true, Readonly: true, Queue: slices.Clone(queue), Activity: composer.Activity{Connected: true}}
		})
		if _, ok := queueHeader(tt, "en", 1); ok || !tt.HasText(queue[0].Text) || buttons(tt, en("queue_read")) != 1 || buttons(tt, en("queue_drag")) != 0 {
			t.Errorf("the child's one message: %q", tt.Texts())
		}
	})
}

// motionTray draws the composer over ctx as tray does, with the desktop's
// Reduce Motion set or not from the first frame, under a stand-in for the
// transcript ("transcript"), which has the room the composer leaves.
func motionTray(reduce bool, scale float32, ctx func() *composer.Context) (*ui.Tester, func()) {
	model := ctx()
	state := composer.New(preview.DemoModel)
	tt := uitest.New(func(c *ui.Context) {
		kit.SetPreferences(c, kit.Preferences{})
		ui.Column().Style(style.Size(style.Fill)).Children(func() {
			ui.Box().Key("transcript").Style(style.Width(style.Fill), style.Grow(1)).Label("transcript")
			composer.View(c, state, model, &owner{})
		})
	}, 760, 640, scale, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: reduce}})
	tt.Frame()
	return tt, func() { *model = *ctx(); state.Refresh(composer.QueuePart) }
}

// The tray's motion, frame by frame. Its lower edge stays on the surface as it
// comes out from behind it, changes height and goes back behind it, and the
// surface stays put. A copy going shows where the tray was until it is behind
// the surface. The room the tray takes from the transcript follows its height
// while it shows, and closes over the tray's own duration once it is gone, in
// both cases on the way rather than at once. A message the Node takes over
// from the one on its way, and a second message after one, move nothing, and
// one more row while unfolded only lifts the rows. With Reduce Motion
// everything is at once.
func TestQueueMotion(t *testing.T) {
	uitest.Parallel(t)
	en := func(key string) string { return i18n.In("en", key) }
	room := func(tt *ui.Tester) float32 {
		r, _ := tt.Find("transcript")
		return 640 - r.H
	}
	surface := func(t *testing.T, tt *ui.Tester) ui.Rect {
		t.Helper()
		input, ok := tt.AccessNamed(en("composer"))
		if !ok {
			t.Fatalf("no draft: %q", tt.Texts())
		}
		return input.Bounds
	}
	// step draws the change of state at its first frame and the frame after
	// at, both on the way.
	step := func(tt *ui.Tester, at time.Duration) {
		tt.Frame()
		// Advance includes a final 16 ms Frame in MyGo 1. Sample at the
		// requested offset rather than two frames beyond it.
		tt.Advance(at - 16*time.Millisecond)
	}
	near := func(a, b float32) bool { return a-b <= 0.5 && b-a <= 0.5 }
	bottom := func(r ui.Rect) float32 { return r.Y + r.H }
	snapshot := func(tt *ui.Tester) *image.RGBA {
		img := tt.Image()
		out := image.NewRGBA(img.Bounds())
		copy(out.Pix, img.Pix)
		return out
	}

	t.Run("in, and out from where it showed", func(t *testing.T) {
		uitest.Parallel(t)
		var queue []composer.Queued
		var outgoing *composer.Queued
		view := func() *composer.Context {
			return &composer.Context{Queue: slices.Clone(queue), Outgoing: outgoing, Activity: composer.Activity{Connected: true}}
		}
		box := func(tt *ui.Tester) (ui.Rect, bool) { return tt.Find(i18n.In("en", "queue_count", "count", len(queue))) }
		tt, refresh := motionTray(false, 1, view)
		draft, empty := surface(t, tt), room(tt)
		outgoing = &composer.Queued{Text: "On its way"}
		refresh()
		step(tt, 45*time.Millisecond)
		mid, ok := box(tt)
		midRoom := room(tt)
		if !ok {
			t.Fatalf("no tray coming in: %q", tt.Texts())
		}
		if s := surface(t, tt); s != draft {
			t.Errorf("the surface moved from %+v to %+v as the tray came in", draft, s)
		}
		settle(tt)
		end, _ := box(tt)
		full := room(tt)
		if !near(bottom(mid), bottom(end)) || mid.H <= 0 || mid.H >= end.H-1 {
			t.Errorf("coming in at %+v, at rest %+v: not rising from its lower edge", mid, end)
		}
		if full <= empty || midRoom <= empty || midRoom >= full {
			t.Errorf("room for the tray: %.1f, %.1f on the way, %.1f at rest", empty, midRoom, full)
		}
		if r, _ := tt.Find("transcript"); end.Y < r.Y+r.H-0.5 {
			t.Errorf("the tray at %+v rises over the room it took, to %.1f", end, r.Y+r.H)
		}
		if s := surface(t, tt); s != draft {
			t.Errorf("the surface moved from %+v to %+v", draft, s)
		}

		outgoing = nil

		refresh()
		step(tt, 16*time.Millisecond)
		going := snapshot(tt)
		goingRoom := room(tt)
		settle(tt)
		if _, ok := box(tt); ok {
			t.Fatalf("the tray stays: %q", tt.Texts())
		}
		if r := room(tt); !near(r, empty) || goingRoom <= empty || goingRoom >= full {
			t.Errorf("the room as the tray went: %.1f, %.1f on the way, %.1f gone", full, goingRoom, r)
		}
		// The tray's upper third, over the surface, still shows the copy.
		gone := tt.Image()
		scale := float32(gone.Bounds().Dx()) / 760
		shows := false
		for y := int(end.Y * scale); y < int((end.Y+end.H/3)*scale) && !shows; y++ {
			for x := int((end.X + 16) * scale); x < int((end.X+end.W-16)*scale); x++ {
				if going.At(x, y) != gone.At(x, y) {
					shows = true
					break
				}
			}
		}
		if !shows {
			t.Error("the tray going is gone at once, behind the surface")
		}
	})

	t.Run("the Node's row takes over in place", func(t *testing.T) {
		uitest.Parallel(t)
		var queue []composer.Queued
		outgoing := &composer.Queued{Text: "On its way"}
		view := func() *composer.Context {
			return &composer.Context{Queue: slices.Clone(queue), Outgoing: outgoing, Activity: composer.Activity{Connected: true}}
		}
		box := func(tt *ui.Tester) (ui.Rect, bool) { return tt.Find(i18n.In("en", "queue_count", "count", len(queue))) }
		tt, refresh := motionTray(false, testScale, view)
		settle(tt)
		was, _ := box(tt)
		row, _ := tt.Find("On its way")
		queue, outgoing = []composer.Queued{{ID: "x", Text: "On its way"}}, nil
		refresh()
		step(tt, 45*time.Millisecond)
		now, ok := box(tt)
		label, shown := tt.Find("On its way")
		if !ok || now != was || !shown || !near(label.Y, row.Y) {
			t.Errorf("tray %+v then %+v, row %+v then %+v (%v)", was, now, row, label, shown)
		}
		settle(tt)
		if n := buttons(tt, en("queue_drag")); n != 1 {
			t.Errorf("the Node's row has %d handles", n)
		}
	})

	t.Run("a second message after one, and back", func(t *testing.T) {
		uitest.Parallel(t)
		queue := four()[:1]
		view := func() *composer.Context {
			return &composer.Context{Queue: slices.Clone(queue), Activity: composer.Activity{Connected: true}}
		}
		box := func(tt *ui.Tester) (ui.Rect, bool) { return tt.Find(i18n.In("en", "queue_count", "count", len(queue))) }
		tt, refresh := motionTray(false, testScale, view)
		settle(tt)
		was, _ := box(tt)
		for _, n := range []int{2, 1} {
			queue = four()[:n]
			refresh()
			step(tt, 45*time.Millisecond)
			now, ok := box(tt)
			if !ok || !near(now.Y, was.Y) || !near(now.H, was.H) {
				t.Errorf("to %d: the tray went from %+v to %+v", n, was, now)
			}
			settle(tt)
		}
	})

	t.Run("unfolded, a second message lifts the first", func(t *testing.T) {
		uitest.Parallel(t)
		queue := four()[:2]
		view := func() *composer.Context {
			return &composer.Context{Queue: slices.Clone(queue), Activity: composer.Activity{Connected: true}}
		}
		box := func(tt *ui.Tester) (ui.Rect, bool) { return tt.Find(i18n.In("en", "queue_count", "count", len(queue))) }
		tt, refresh := motionTray(false, testScale, view)
		fold(t, tt, "en", 2)
		queue = four()[:1]
		refresh()
		settle(tt)
		was, _ := box(tt)
		first, _ := tt.Find(queue[0].Text)
		queue = four()[:2]
		refresh()
		step(tt, 45*time.Millisecond)
		mid, _ := box(tt)
		moving, _ := tt.Find(queue[0].Text)
		settle(tt)
		end, _ := box(tt)
		lifted, _ := tt.Find(queue[0].Text)
		if !near(bottom(mid), bottom(end)) || !near(bottom(was), bottom(end)) || mid.H <= was.H || mid.H >= end.H {
			t.Errorf("the tray from %+v by %+v to %+v", was, mid, end)
		}
		if lifted.Y >= first.Y || moving.Y > first.Y+0.5 || moving.Y < lifted.Y-0.5 {
			t.Errorf("the first row from %.1f by %.1f to %.1f", first.Y, moving.Y, lifted.Y)
		}
	})

	t.Run("Reduce Motion", func(t *testing.T) {
		uitest.Parallel(t)
		var queue []composer.Queued
		view := func() *composer.Context {
			return &composer.Context{Queue: slices.Clone(queue), Activity: composer.Activity{Connected: true}}
		}
		box := func(tt *ui.Tester) (ui.Rect, bool) { return tt.Find(i18n.In("en", "queue_count", "count", len(queue))) }
		tt, refresh := motionTray(true, testScale, view)
		empty := room(tt)
		queue = four()[:1]
		refresh()
		tt.Frame()
		now, ok := box(tt)
		nowRoom := room(tt)
		settle(tt)
		end, _ := box(tt)
		if !ok || now != end || !near(nowRoom, room(tt)) || nowRoom <= empty {
			t.Errorf("the tray at once %+v, at rest %+v; room %.1f then %.1f", now, end, nowRoom, room(tt))
		}
		queue = nil
		refresh()
		tt.Frame()
		if _, ok := tt.Find(i18n.In("en", "queue_count", "count", 1)); ok || !near(room(tt), empty) {
			t.Errorf("the tray did not go at once: room %.1f, was %.1f: %q", room(tt), empty, tt.Texts())
		}
	})
}

func diff(a, b uint32) uint32 {
	if a > b {
		return a - b
	}
	return b - a
}
