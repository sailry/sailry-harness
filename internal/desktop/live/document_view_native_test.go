package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestDocumentMountedPlacementLifetime(t *testing.T) {
	state := &browserState{documents: map[string]*documentView{}, docViews: map[string]*richDocView{}}
	app := shell.NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}})
	r := &Runtime{App: app, ctx: t.Context(), browser: state}
	show := ui.NewSignal(true)
	id := "page"
	var draws, closed, released int
	var active func() bool
	app.Hooks.FilePreview = func(c *ui.Context) {
		ui.Show(show.Get, func() {
			r.mountPreviewPage(c, state, previewPlacement{id: id}, func(_ previewSurface, current func() bool, _ func()) { draws++; active = current })
			r.mountPreviewPage(c, state, previewPlacement{id: id, rich: true}, func(previewSurface, func() bool, func()) {})
		})
	}
	tt := uitest.Fast(app.View, 1000, 700, "en")
	defer tt.Close()
	state.documents[id] = &documentView{stop: func() { closed++ }}
	state.docViews[id] = &richDocView{release: func() { released++ }}
	app.Notify()
	tt.Frame()
	before := draws
	for range 3 {
		app.Notify()
		tt.Frame()
		r.documentFrame()
	}
	if active == nil || !active() || draws != before || closed != 0 || released != 0 {
		t.Fatalf("ordinary update replaced a mounted preview: draws=%d/%d closed=%d released=%d", draws, before, closed, released)
	}
	show.Set(false)
	tt.Frame()
	if active() || closed != 1 || released != 1 || len(state.placements)+len(state.documents)+len(state.docViews) != 0 {
		t.Fatalf("unmount retained resources: closed=%d released=%d placements=%v", closed, released, state.placements)
	}
}
