//go:build !mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func previewWebView(c *ui.Context, key string, view ui.NativeWebView, edges previewEdges) {
	page := ui.WebView(c.Key(key), view).Grow(1)
	if edges == 0 {
		return
	}
	radius := kit.WorkspaceInnerRadius(theme.Of(c))
	var top, bottom float32
	if edges&previewTop != 0 {
		top = radius
	}
	if edges&previewBottom != 0 {
		bottom = radius
	}
	page.Radius(top, top, bottom, bottom)
}

func previewLoading(c *ui.Context, key string, spinner bool) {
	row := ui.Row(c.Key(key)).Grow(1)
	if spinner {
		row.Center().Children(func() { kit.Loader(c, 20) })
	}
}

func (r *Runtime) mountPreviewPage(_ *ui.Context, _ *browserState, _ previewPlacement, draw func(func() bool, func())) bool {
	draw(func() bool { return true }, func() {})
	return true
}
func (r *Runtime) bindDocumentState(c *ui.Context, doc *documentView) { r.syncDocument(c, doc) }
