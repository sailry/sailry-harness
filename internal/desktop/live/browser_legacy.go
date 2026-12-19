//go:build !mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// browserSurface places a page's native view over the whole body of its tab,
// the rest of the column under the toolbar. MyGo moves the view to the
// element's box on every frame, so the page follows the panel's handle, the
// window, a split and the display's scale with the layout.
func browserSurface(c *ui.Context, view ui.NativeWebView) ui.Element {
	return ui.WebView(c.Key("page"), view).Grow(1).MinWidth(0).MinHeight(0).FillWidth()
}

func (r *Runtime) mountBrowserSurface(c *ui.Context, tab *browserTab) {
	if tab.view == nil || tab.view.IsDestroyed() {
		// No page yet: the address field above takes the first one.
		kit.Result(c, kit.ResultProps{Icon: icons.Web, Title: i18n.T(c, "browser_empty")}).Grow(1).Justify(ui.Center)
		return
	}
	// The user brought the tab forward.
	tab.background = false
	browserSurface(c, tab.view)
}
