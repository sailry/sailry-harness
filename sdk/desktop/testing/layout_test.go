package testing

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestWorkspaceLayoutPreferences(t *testing.T) {
	project := PreviewProject(false)
	state := panel.New(preview.Load().Workspace)
	state.SetResources([]panel.Resource{{Kind: panel.Files, Render: func(c *ui.Context, s *panel.State, tab panel.Tab) {
		panel.RenderFilePanelResource(c, s, tab, func(*panel.Project, *ui.Context, bool, func(string)) { ui.Text("Files") })
	}}})
	state.BindProject(project)
	state.Show(panel.Tab{Kind: panel.Files, ID: "sailry-go/go.mod"})
	split, share := true, float32(0)
	var choice *ui.Signal[bool]
	mounts := 0
	tt := ui.NewTester(func() {
		mounts++
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		BindWorkspaceLayout(c, &split, &share)
		choice = kit.DiffSplit(c)
		ui.Column().Style(style.Size(style.Fill)).Children(func() { RenderWorkspacePanel(c, state, project) })
	}, 560, 772)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	if !choice.Peek() || share != panel.ListShare {
		t.Fatalf("initial split=%v share=%v", choice.Peek(), share)
	}
	choice.Set(false)
	grip, ok := tt.AccessByRole(ui.RoleSplitter, "")
	if !ok {
		t.Fatal("missing stacked file divider")
	}
	from := ui.Point{X: grip.Bounds.X + grip.Bounds.W/2, Y: grip.Bounds.Y + grip.Bounds.H/2}
	tt.Drag(from, ui.Point{X: from.X, Y: from.Y + 80})
	tt.Frame()
	if split || share <= panel.ListShare || mounts != 1 {
		t.Fatalf("after layout changes: split=%v share=%v mounts=%d", split, share, mounts)
	}
	uitest.CheckSignals(t, tt)
	tt.Close()
	choice.Set(true)
	if split {
		t.Fatal("closed layout kept writing to preferences")
	}
}
