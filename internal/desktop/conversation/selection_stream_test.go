package conversation

import (
	"bytes"
	"image"
	"strings"
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type selectionFeed struct {
	publishedFeed
	started string
}

func (a *selectionFeed) Start(text string) { a.started = text }

func TestSelectionPillDuringOutput(t *testing.T) {
	for _, test := range []struct {
		name, action string
		follow       bool
	}{
		{"reading", "message_quote", false},
		{"copy", "message_copy", true},
		{"following", "chat_new", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			const id = "table-output"
			s := New()
			a := &selectionFeed{}
			a.generation, a.revision = 1, 1
			sess := &Session{}
			const table = "| Item | Description |\n| --- | --- |\n| Setting | Islands |\n| Controls | Move and attack |\n| World | Multiple regions"
			start := strings.Repeat("Earlier paragraph\n\n", 18)
			end := "\nMore detail"
			if !test.follow {
				start, end = "", "\n"+start+end
			}
			source := start + table + " |\n| Character | Equipment |\n" + end
			openTable := test.action == "message_copy"
			if openTable {
				// The last selected cell itself is still being written.
				source = start + table
			}
			turns := []Turn{{ID: "reply", User: "Show the plan", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: source}}}}}
			// Isolate the pill's paint when the table underneath is growing.
			// Keep the other two cases translucent.
			tt := ui.NewTesterWith(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.Dark)
				View(c, s, id, turns, sess, a)
			}, 800, 540, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: openTable}})
			t.Cleanup(tt.Close)
			defer uitest.CheckSignals(t, tt)
			tt.SetLocale("zh-CN")
			tt.Frame()
			tt.Advance(time.Second)
			l := s.lists[id]
			if !test.follow {
				l.layout.ScrollTo(0, st.Start)
				tt.Frame()
			}
			tt.Frame()
			from, ok := tt.Find("Move and attack")
			to, found := tt.Find("Multiple regions")
			if !ok || !found || from.H < 10 || to.H < 10 {
				t.Fatalf("missing table cells: %+v %+v %v", from, to, tt.Texts())
			}
			last := ui.Point{X: to.X + to.W - 1, Y: to.Center().Y}
			tt.Press(ui.Point{X: from.X + 1, Y: from.Center().Y}, 0)
			tt.MoveTo(from.Center())
			tt.MoveTo(last)
			tt.Frame()
			tt.Release(last)
			tt.Frame()
			tt.Advance(400 * time.Millisecond)
			find := func(key string) ui.Rect {
				t.Helper()
				info, ok := tt.AccessByRole(ui.RoleButton, i18n.In("zh-CN", key))
				if !ok || info.Offscreen {
					t.Fatalf("missing %s after stream: %v", key, tt.Texts())
				}
				return info.Bounds
			}
			q, n := find("message_quote"), find("chat_new")
			region := image.Rect(int(q.X), int(q.Y), int(n.X+n.W), int(n.Y+n.H)).Inset(4) // Exclude rounded corners.
			initial := tt.Image()
			update := func() {
				a.generation++
				appendix := "\n\nNew paragraph"
				if openTable {
					appendix = " more |\n| Added | Next"
				}
				turns[0].Reply.Blocks[0].Text += appendix
				s.UpdateSession(id, turns, sess, a)
			}
			y, maxY := ui.Untrack(l.scroll.Y), ui.Untrack(l.scroll.MaxY)
			before := len(tt.Remakes())
			var flashes int
			for range 5 {
				update()
				for range 4 {
					tt.Frame()
					if got := find("message_quote"); got != q {
						t.Errorf("button moved from %v to %v", q, got)
					}
					next := tt.Image()
					for y := region.Min.Y; y < region.Max.Y; y++ {
						i, j := initial.PixOffset(region.Min.X, y), initial.PixOffset(region.Max.X, y)
						if !bytes.Equal(initial.Pix[i:j], next.Pix[i:j]) {
							flashes++
							break
						}
					}
				}
			}
			tt.Advance(400 * time.Millisecond)
			if got := find("message_quote"); got != q {
				t.Fatalf("button moved after reveal from %v to %v", q, got)
			}
			if got := ui.Untrack(l.scroll.Y); got != y {
				t.Fatalf("selected lines scrolled from %v to %v", y, got)
			}
			if ui.Untrack(l.scroll.MaxY) <= maxY {
				t.Fatal("selected conversation stopped growing")
			}
			var remade int
			for _, entry := range tt.Remakes()[before:] {
				if entry.Remade() && strings.Contains(entry.At, "/conversation/session.go:") && entry.Made > 0 {
					remade++
				}
			}
			if remade != 0 || flashes != 0 {
				t.Errorf("selection during append: %d remakes, %d changed frames", remade, flashes)
			}
			at := q.Center()
			if test.action == "chat_new" {
				at = n.Center()
			} else if test.action == "message_copy" {
				// The user message also has a Copy button.
				at = ui.Point{X: (q.X + q.W + n.X) / 2, Y: q.Center().Y}
			}
			tt.Press(at, 0)
			tt.Frame()
			update()
			tt.Frame()
			tt.Frame()
			tt.Release(at)
			tt.Frame()
			const selected = "Move and attack\nWorld\nMultiple regions"
			got, want := a.quote, Quote(selected)
			switch test.action {
			case "chat_new":
				got = a.started
			case "message_copy":
				got, want = tt.Clipboard(), selected
			}
			if got != want {
				t.Fatalf("selection action received %q, want %q", got, want)
			}
			if _, open := tt.AccessByRole(ui.RoleButton, i18n.In("zh-CN", "message_quote")); open {
				t.Fatal("action did not dismiss selection")
			}
			l.layout.ScrollToEnd()
			tt.Frame()
			update()
			tt.Frame()
			tt.Frame()
			if !ui.Untrack(l.layout.AtEnd) {
				t.Fatal("returning to the end did not resume follow")
			}
		})
	}
}
