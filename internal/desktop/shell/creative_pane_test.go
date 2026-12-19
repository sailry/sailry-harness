//go:build !mygo1

package shell

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestCreativePaneBesideConversation(t *testing.T) {
	const kind panes.Kind = "creative-space"
	target := panes.Target{Kind: kind, ID: "board"}
	assembly := Assembly{EnableProjects: true}
	assembly.RegisterWorkspacePane(WorkspacePane{
		Kind: kind, Icon: icons.Folder,
		Exists: func(_ *App, id string) bool { return id == target.ID },
		Title:  func(*App, *ui.Context, string) string { return "Board" },
		Render: func(_ *App, c *ui.Context, _ string) { ui.Text(c, "Live board editor") },
		Close:  func(*App, string) {},
	})
	a := NewWithAssembly(preview.Load(), assembly)
	a.OpenConversation(preview.Big)
	open := false
	tt := uitest.Fast(func(c *ui.Context) {
		if open {
			open = false
			if !a.OpenBesideConversation(c, kind, target.ID) {
				t.Fatal("open failed")
			}
		}
		a.View(c)
	}, 1500, 900, "en")
	tt.Frame()
	open = true
	tt.Frame()
	tt.Frame()
	if !slices.Equal(a.panes.Members(target), []panes.Target{session(preview.Big), target}) || !a.WorkspacePaneVisible(kind, target.ID) || !tt.HasText("Live board editor") {
		t.Fatalf("split not mounted: %v %v", a.panes.Active, a.panes.Members(target))
	}
	a.OpenConversation(preview.Big)
	tt.Frame()
	if !a.WorkspacePaneVisible(kind, target.ID) || !tt.HasText("Live board editor") {
		t.Fatal("focusing chat unmounted canvas")
	}
	a.CloseWorkspacePane(kind, target.ID)
	tt.Frame()
	if a.WorkspacePaneVisible(kind, target.ID) || a.panes.Active != session(preview.Big) {
		t.Fatal("closing editor lost conversation")
	}
}
