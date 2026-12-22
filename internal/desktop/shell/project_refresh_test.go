package shell

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"testing"
)

func TestOverviewIgnoresProjectPointerChurn(t *testing.T) {
	p := viewmodel.Project{ID: "p", Name: "before"}
	app := NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}, Projects: []*viewmodel.Project{&p}})
	app.overview = &ProjectOverview{Project: p.ID}
	mounted := 0
	app.projectRenderer = func(_ *ui.Context, _ *ProjectOverview, data ProjectView) { mounted++; ui.Text(data.Project.Name) }
	tt := uitest.Fast(func(c *ui.Context) { app.changes = ui.NewSignal(uint64(0)); app.projectView(c) }, 600, 400, "en")
	t.Cleanup(tt.Close)
	tt.Frame()
	for i := range 5 {
		clone := p
		app.Data.Projects[0] = &clone
		app.changes.Set(uint64(i + 1))
		tt.Frame()
	}
	if mounted != 1 {
		t.Fatalf("mounted %d times on equivalent deliveries", mounted)
	}
	app.Data.Projects[0].Name = "after"
	app.changes.Set(6)
	tt.Frame()
	if _, ok := tt.Find("after"); !ok || mounted != 2 {
		t.Fatalf("rename did not reach header, mounts %d", mounted)
	}
}
