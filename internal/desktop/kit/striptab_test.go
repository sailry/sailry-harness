//go:build !mygo1

package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestStripTabCloseDoesNotReserveSpace(t *testing.T) {
	uitest.Parallel(t)
	closed := false
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		ui.Row(c).FillWidth().Children(func() {
			tab, hovered := StripTab(c, "one", "First", true, 180)
			StripTabBody(c, tab, nil, "Files", true, hovered, false, "Close", func() { closed = true })
			tab, hovered = StripTab(c, "two", "Second", false, 180)
			StripTabBody(c, tab, nil, "Files", false, hovered, false, "", nil)
		})
	}, 340, 60, "")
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
	tt.Move(first.X+5, first.Y+10)
	tt.Frame()
	if bounds("Second") != second {
		t.Fatal("hover shifted the adjacent tab")
	}
	tt.ClickAt(first.X+first.W-14, first.Y+first.H/2)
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
		ui.Row(c).FillWidth().Children(func() {
			tab, hovered := StripTab(c, "one", "Review tab", true, 180)
			StripTabBodyWith(c, tab, nil, func() {
				ui.Text(c, "*").FontSize(BadgeFont)
			}, "Review", hovered, "Close", func() { closed = true }).OnClick(func() { selected = true })
			ui.Text(c, "Next")
		})
	}, 340, 60, "")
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
	tt.Move(x, y)
	tt.Frame()
	if find("Review") != title || find("Next") != next {
		t.Fatal("hover moved the title or the neighboring tab")
	}
	tt.ClickAt(x, y)
	tt.Frame()
	if !closed || selected {
		t.Fatalf("click at status position: closed=%t selected=%t", closed, selected)
	}
}
