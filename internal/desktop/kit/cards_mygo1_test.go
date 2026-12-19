//go:build mygo1

package kit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestResourceCardGridAndActions(t *testing.T) {
	uitest.Parallel(t)
	opened, edited := 0, 0
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(s.Size(s.Fill), s.Padding(10)).Children(func() {
			ui.Button("Before")
			Grid(c, func() {
				ResourceCard(c, "one", "First", "Summary", nil, func() { opened++ }, func(active ui.Reader[bool]) {
					ui.Show(active.Get, func() {
						ui.Button("Edit").OnClick(func() { edited++ })
					})
				})
				ResourceCard(c, "two", "Second", "Description", nil, nil, nil)
				ResourceCard(c, "three", "Third", "Description", nil, nil, nil)
			})
		})
	}, 640, 300, "")
	t.Cleanup(tt.Close)
	button := func(name string) ui.Rect {
		t.Helper()
		a, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok || a.Bounds.W <= 0 || a.Bounds.H <= 0 {
			t.Fatalf("missing %q: %v", name, tt.Texts())
		}
		return a.Bounds
	}
	first, second, third := button("First"), button("Second"), button("Third")
	if second.Y != first.Y || second.X-first.X != (640-20+12)/2 || third.X != first.X || third.Y <= first.Y+first.H {
		t.Fatalf("expected two columns: %v %v %v", first, second, third)
	}
	if tt.HasText("Edit") {
		t.Fatal("action visible at rest")
	}
	tt.MoveTo(ui.Point{X: first.X + 4, Y: first.Y + 4})
	tt.Frame()
	button("Edit")
	if err := tt.Click("Edit"); err != nil || edited != 1 || opened != 0 {
		t.Fatalf("action click: opened %d, edited %d, error %v", opened, edited, err)
	}
	if err := tt.Click("Before"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !tt.Focused("First") || !tt.HasText("Edit") {
		t.Fatal("keyboard focus did not reveal the action")
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !tt.Focused("Edit") {
		t.Fatal("Tab did not reach the action")
	}
	if err := tt.Click("First"); err != nil || opened != 1 || edited != 1 {
		t.Fatalf("summary click: opened %d, edited %d, error %v", opened, edited, err)
	}
}
