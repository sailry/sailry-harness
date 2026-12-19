//go:build mygo1

package live

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// A browser tab owns the native page, even while its surface is unmounted.
// Address, title and loading changes must not take focus away from the page.
func (r *Runtime) mountBrowserSurface(c *ui.Context, tab *browserTab) {
	ui.DynamicOn(func() *mygo.WebView {
		r.App.Observe()
		if tab.view == nil || tab.view.IsDestroyed() {
			return nil
		}
		return tab.view
	}, func(view *mygo.WebView) {
		if view == nil {
			kit.Result(c, kit.ResultProps{Icon: icons.Web, Title: i18n.T(c, "browser_empty")}).Style(s.Grow(1), s.Justify(s.Center))
			return
		}
		tab.background = false
		browserSurface(c, view)
	})
}

func browserSurface(c *ui.Context, view ui.NativeWebView) ui.Element {
	return ui.WebView(view).Key("page").Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Width(s.Fill))
}
