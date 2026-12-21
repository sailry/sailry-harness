package kit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestWorkspaceTabFollowsThemeAndKeepsCloseTarget(t *testing.T) {
	var tab ui.Element
	var closes, selects int
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.System)
		ui.Row().Style(s.Padding(8)).Children(func() {
			var hovered ui.Reader[bool]
			tab, hovered = WorkspaceTab(c, "file", "Workspace", true, 180)
			StripTabBody(c, tab, nil, "Workspace", true, hovered, false, "Close", func() { closes++ }).OnClick(func() { selects++ })
			ui.Box().Style(s.Size(20), s.Dynamic(func() s.Attr { return s.Background(theme.Of(c).TabActive) }))
		})
	}, 240, 60, 1, "en", uitest.Quiet)
	defer tt.Close()
	for _, night := range []bool{false, true, false} {
		tt.MoveTo(ui.Point{X: 220, Y: 48})
		tt.SetDark(night)
		// Sample the endpoint of the color transition started by SetDark.
		tt.Advance(controlHover.Animation.Duration)
		tt.Frame()
		item, ok := tt.AccessByRole(ui.RoleButton, "Workspace")
		if !ok || !item.Selected || !tab.Valid() {
			t.Fatalf("dark=%t: missing selected tab: %+v", night, item)
		}
		b := item.Bounds
		x, y := int(b.X+5), int(b.Center().Y)
		im := tt.Image()
		fill, want := im.RGBAAt(x, y), im.RGBAAt(int(b.X+b.W)+10, y)
		if fill != want {
			t.Fatalf("dark=%t: tab fill %v, want active color %v", night, fill, want)
		}
		tt.MoveTo(b.Center())
		tt.Advance(controlHover.Animation.Duration)
		tt.Frame()
		if tt.Image().RGBAAt(x, y) == fill || tab.LayoutBounds() != b {
			t.Fatalf("dark=%t: hover did not repaint in place", night)
		}
		tt.ClickAt(ui.Point{X: b.X + b.W - 14, Y: b.Center().Y})
	}
	if closes != 3 || selects != 0 {
		t.Fatalf("close clicks: closes=%d selects=%d", closes, selects)
	}
	uitest.CheckSignals(t, tt)
}

func TestStripTabCloseDoesNotReserveSpace(t *testing.T) {
	uitest.Parallel(t)
	closed := false
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			tab, hovered := StripTab(c, "one", "First", true, 180)
			StripTabBody(c, tab, nil, "Files", true, hovered, false, "Close", func() { closed = true })
			tab, hovered = StripTab(c, "two", "Second", false, 180)
			StripTabBody(c, tab, nil, "Files", false, hovered, false, "", nil)
		})
	}, 340, 60, "")
	t.Cleanup(tt.Close)
	bounds := func(name string) ui.Rect {
		t.Helper()
		item, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok {
			t.Fatalf("missing %s", name)
		}
		return item.Bounds
	}
	first, second := bounds("First"), bounds("Second")
	if first.W != second.W {
		t.Fatalf("close reserved space: %v vs %v", first, second)
	}
	tt.MoveTo(ui.Point{X: first.X + 5, Y: first.Y + 10})
	tt.Frame()
	if bounds("Second") != second {
		t.Fatal("hover shifted the adjacent tab")
	}
	tt.ClickAt(ui.Point{X: first.X + first.W - 14, Y: first.Y + first.H/2})
	tt.Frame()
	if !closed {
		t.Fatal("overlay did not close the tab")
	}
}

func TestStripTabStatusAndCloseShareTrailingSlot(t *testing.T) {
	uitest.Parallel(t)
	var selected, closed bool
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			tab, hovered := StripTab(c, "one", "Review tab", true, 180)
			StripTabBodyWith(c, tab, nil, func() {
				ui.Text("*").Style(s.FontSize(BadgeFont))
			}, "Review", hovered, "Close", func() { closed = true }).OnClick(func() { selected = true })
			ui.Text("Next")
		})
	}, 340, 60, "")
	t.Cleanup(tt.Close)
	find := func(s string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("missing %q in %q", s, tt.Texts())
		}
		return r
	}
	title, mark, next := find("Review"), find("*"), find("Next")
	if title.X+title.W > mark.X || mark.X+mark.W > next.X {
		t.Fatalf("title %+v, status %+v, neighbor %+v", title, mark, next)
	}
	x, y := mark.X+mark.W/2, mark.Y+mark.H/2
	tt.MoveTo(ui.Point{X: x, Y: y})
	tt.Frame()
	if find("Review") != title || find("Next") != next {
		t.Fatal("hover moved the title or the neighboring tab")
	}
	tt.ClickAt(ui.Point{X: x, Y: y})
	tt.Frame()
	if !closed || selected {
		t.Fatalf("click at status position: closed=%t selected=%t", closed, selected)
	}
}
