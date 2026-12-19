//go:build !mygo1

package live

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type browserAccessRole = ui.Role

func previewTestPage() ui.NativeWebView { return (*mygo.WebView)(nil) }

func (r *Runtime) browserTestView(c *ui.Context, id string, page ui.NativeWebView) bool {
	if tab := r.browser.tabs[id]; tab != nil && tab.url != "" {
		browserSurface(c, page)
		return true
	}
	return r.browserView(c, id)
}

func previewActions(t *testing.T, apply, link func(*ui.Context)) (*ui.Tester, func()) {
	t.Helper()
	tt := ui.NewTesterWith(func(c *ui.Context) {
		apply(c)
		if link != nil && ui.Button(c, "cmd-link").Clicked() {
			link(c)
		}
	}, 480, 320, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	return tt, tt.Frame
}
func clickBrowserLink(tt *ui.Tester) error                          { return tt.ClickWith(ui.Cmd|ui.Ctrl, "cmd-link") }
func previewWebViewAt(tt *ui.Tester, x, y float32) ui.NativeWebView { return tt.WebViewAt(x, y) }
func closePreviewTester(*ui.Tester)                                 {}
func clickPreviewControl(tt *ui.Tester, entry ui.AccessInfo) {
	tt.ClickAt(entry.Bounds.X+entry.Bounds.W/2, entry.Bounds.Y+entry.Bounds.H/2)
}
func resizeBrowserTester(tt *ui.Tester, w, h int)    { tt.SetSize(w, h) }
func moveBrowserPointer(tt *ui.Tester, x, y float32) { tt.Move(x, y) }
