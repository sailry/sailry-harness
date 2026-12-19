//go:build mygo1

package kit

import (
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// InputOTP keeps digits only, up to its length, and reports the full code.
func TestInputOTP(t *testing.T) {
	code, done := ui.NewSignal(""), ""
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(s.Size(s.Fill), s.Padding(20)).Children(func() {
			InputOTP(c, "otp", code, InputOTPProps{OnComplete: func(s string) { done = s }}).Label("Code")
		})
	}, 400, 200, "")
	t.Cleanup(tt.Close)
	if err := tt.Click("Code"); err != nil {
		t.Fatal(err)
	}
	for _, r := range "12a3456789" {
		tt.Type(string(r))
		tt.Frame()
	}
	if code.Peek() != "123456" || done != "123456" {
		t.Errorf("code %q, completed %q", code.Peek(), done)
	}
}

// A SortableList moves a row from the keyboard and reports the move.
func TestSortableListKeyboard(t *testing.T) {
	items := []string{"a", "b", "c"}
	var moved [2]int
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(s.Size(s.Fill), s.Padding(20)).Children(func() {
			SortableList(c, &items, func(s string) string { return s }, SortableListProps{Handle: "Drag",
				OnMove: func(from, to int) { moved = [2]int{from, to} }}, func(s string, handle func()) {
				handle()
				ui.Text(s)
			})
		})
	}, 300, 300, "")
	t.Cleanup(tt.Close)
	if err := tt.Click("Drag"); err != nil {
		t.Fatal(err)
	}
	for _, k := range []ui.Key{ui.KeySpace, ui.KeyDown, ui.KeySpace} {
		tt.Key(0, k)
		tt.Frame()
	}
	tt.Advance(time.Second)
	tt.Frame()
	if items[0] != "b" || items[1] != "a" || moved != [2]int{0, 1} {
		t.Errorf("items %v, moved %v", items, moved)
	}
	// The caller changes the list under a lifted row (a queued message is
	// sent while another is being moved): the row is followed by its key,
	// or put back when it left, and no index outlives the list.
	lifted := func(t *testing.T) (*[]string, *ui.Tester) {
		items := []string{"a", "b", "c"}
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			ui.Column().Style(s.Size(s.Fill), s.Padding(20)).Children(func() {
				SortableList(c, &items, func(s string) string { return s }, SortableListProps{Handle: "Drag"}, func(s string, handle func()) {
					handle()
					ui.Text(s)
				})
			})
		}, 300, 300, "")
		t.Cleanup(tt.Close)
		var handles []ui.AccessInfo
		for _, e := range tt.AccessAll() {
			if e.Name == "Drag" {
				handles = append(handles, e)
			}
		}
		if len(handles) != 3 {
			t.Fatalf("%d handles", len(handles))
		}
		b := handles[1].Bounds // b's
		tt.ClickAt(b.Center())
		for _, k := range []ui.Key{ui.KeySpace, ui.KeyDown} {
			tt.Key(0, k)
			tt.Frame()
		}
		return &items, tt
	}
	drop := func(tt *ui.Tester) {
		tt.Frame()
		tt.Key(0, ui.KeySpace)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
	}
	t.Run("list shrinks before the lifted row", func(t *testing.T) {
		items, tt := lifted(t)
		*items = (*items)[1:]
		drop(tt)
		if !slices.Equal(*items, []string{"c", "b"}) {
			t.Errorf("items %v", *items)
		}
	})
	t.Run("list grows before the lifted row", func(t *testing.T) {
		items, tt := lifted(t)
		*items = append([]string{"x"}, *items...)
		drop(tt)
		if !slices.Equal(*items, []string{"x", "a", "c", "b"}) {
			t.Errorf("items %v", *items)
		}
	})
	t.Run("lifted row leaves", func(t *testing.T) {
		items, tt := lifted(t)
		*items = []string{"a", "c"}
		drop(tt)
		if !slices.Equal(*items, []string{"a", "c"}) {
			t.Errorf("items %v", *items)
		}
	})
	t.Run("list shrinks under a dragged row", func(t *testing.T) {
		items := []string{"a", "b", "c"}
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			ui.Column().Style(s.Size(s.Fill), s.Padding(20)).Children(func() {
				SortableList(c, &items, func(s string) string { return s }, SortableListProps{Handle: "Drag"}, func(s string, handle func()) {
					handle()
					ui.Text(s)
				})
			})
		}, 300, 300, "")
		t.Cleanup(tt.Close)
		var last ui.Rect
		for _, e := range tt.AccessAll() {
			if e.Name == "Drag" {
				last = e.Bounds // c's
			}
		}
		x, y := last.X+last.W/2, last.Y+last.H/2
		tt.Press(ui.Point{X: x, Y: y}, 0)
		for i := 1; i <= 4; i++ {
			tt.MoveTo(ui.Point{X: x, Y: y + float32(i)*4})
			tt.Frame()
		}
		items = items[:1] // the dragged row and the one before it leave
		tt.Frame()
		tt.Release(ui.Point{X: x, Y: y + 16})
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		if !slices.Equal(items, []string{"a"}) {
			t.Errorf("items %v", items)
		}
	})
}
