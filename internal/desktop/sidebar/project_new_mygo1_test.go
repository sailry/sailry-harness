//go:build mygo1

package sidebar

import (
	"strings"
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Hovering a project row shows a "+" that opens a new conversation in that
// project; clicking it leaves the project open rather than toggling it.
func TestProjectRowNewSession(t *testing.T) {
	d := preview.Demo("en", "local")
	s := New(d, preview.DemoStart)
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(st.Width(st.Fill), st.Height(st.Fill)).Children(func() { View(c, s) })
	}, 280, 900)
	tt.SetLocale("en")
	settle := func() {
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
	}
	settle()
	var pr *preview.Project
	for _, candidate := range s.projects() {
		if s.expanded("project/" + candidate.ID) {
			pr = candidate
			break
		}
	}
	if pr == nil {
		t.Fatal("the demo has no open project")
	}
	row, ok := tt.AccessNamed(pr.Name)
	if !ok {
		t.Fatalf("project %q is not shown", pr.Name)
	}
	tt.MoveTo(ui.Point{X: row.Bounds.X + row.Bounds.W/2, Y: row.Bounds.Y + row.Bounds.H/2})
	settle()
	// The toolbar shares the label, and a status dot can shift the row button.
	label := i18n.In("en", "workspace_new_session")
	button, ok := tt.Find(label)
	if !ok || button.Y < row.Bounds.Y || button.Y+button.H > row.Bounds.Y+row.Bounds.H {
		t.Fatalf("missing %q on hovered project %q: button %v, row %v", label, pr.Name, button, row.Bounds)
	}
	tt.ClickAt(ui.Point{X: button.X + button.W/2, Y: button.Y + button.H/2})
	settle()
	if !strings.HasPrefix(s.Selected, pr.ID+"/new-") || !s.expanded("project/"+pr.ID) {
		t.Fatalf("selected %q, project open %v", s.Selected, s.expanded("project/"+pr.ID))
	}
}
