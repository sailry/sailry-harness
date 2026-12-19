//go:build mygo1

package kit

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestSortableListKeyboardMoveIntoInsertedRow(t *testing.T) {
	items := []string{"a", "b"}
	var moves [][2]int
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		SortableList(c, &items, func(v string) string { return v }, SortableListProps{
			Handle: "Move",
			OnMove: func(from, to int) { moves = append(moves, [2]int{from, to}) },
		}, func(item string, handle func()) {
			handle()
			ui.Text(item)
		})
	}, 240, 180, "en")
	t.Cleanup(tt.Close)
	key := func(k ui.Key) { tt.Key(0, k); tt.Frame() }
	key(ui.KeyTab)
	key(ui.KeySpace)
	items = append([]string{"x"}, items...)
	// Move into the new slot before its row has been mounted or measured.
	key(ui.KeyUp)
	key(ui.KeySpace)
	if !slices.Equal(items, []string{"a", "x", "b"}) || !slices.Equal(moves, [][2]int{{1, 0}}) {
		t.Fatalf("reorder after insert: %v, %v", items, moves)
	}
	if !tt.HasText("x") {
		t.Fatal("inserted row was not mounted")
	}
}

func TestSortableListNativeGestures(t *testing.T) {
	items := []string{"A", "B", "C"}
	var moves [][2]int
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		SortableList(c, &items, func(v string) string { return v }, SortableListProps{
			Handle: "Move",
			OnMove: func(from, to int) { moves = append(moves, [2]int{from, to}) },
		}, func(item string, handle func()) {
			handle()
			ui.Text(item)
		})
	}, 240, 180, "en")
	t.Cleanup(tt.Close)
	key := func(k ui.Key) { tt.Key(0, k); tt.Frame() }
	key(ui.KeyTab)
	key(ui.KeySpace)
	key(ui.KeyDown)
	key(ui.KeyEscape)
	if !slices.Equal(items, []string{"A", "B", "C"}) || len(moves) != 0 {
		t.Fatalf("cancel reordered items: %v, %v", items, moves)
	}
	key(ui.KeyEnter)
	key(ui.KeyDown)
	key(ui.KeyEnter)
	if !slices.Equal(items, []string{"B", "A", "C"}) || !slices.Equal(moves, [][2]int{{0, 1}}) {
		t.Fatalf("keyboard reorder: %v, %v", items, moves)
	}
	handle, ok := tt.AccessByRole(ui.RoleButton, "Move")
	h := handle.Bounds
	if !ok {
		t.Fatal("missing drag handle")
	}
	first, _ := tt.Find("B")
	last, _ := tt.Find("C")
	tt.Drag(ui.Point{X: h.X + h.W/2, Y: first.Y + first.H/2}, ui.Point{X: h.X + h.W/2, Y: last.Y + last.H/2})
	tt.Frame()
	if !slices.Equal(items, []string{"A", "C", "B"}) || !slices.Equal(moves, [][2]int{{0, 1}, {0, 2}}) {
		t.Fatalf("pointer reorder: %v, %v", items, moves)
	}
}
