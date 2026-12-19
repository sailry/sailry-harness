//go:build mygo1

package live

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type browserAccessRole = ui.AccessRole

func previewTestPage() ui.NativeWebView { return &ui.TestWebView{} }

// The panel keeps its body mounted across navigation. The test adapter
// creates no native tab.view, so the first address signals page availability.
func (r *Runtime) browserTestView(c *ui.Context, id string, page ui.NativeWebView) bool {
	if r.browser == nil || !r.browser.available {
		return false
	}
	tab := r.browserTabFor(id)
	if tab == nil {
		return false
	}
	ui.DynamicOn(func() bool {
		r.App.Observe()
		return tab.url != ""
	}, func(ready bool) {
		if ready {
			browserSurface(c, page)
		} else {
			r.mountBrowserSurface(c, tab)
		}
	})
	return true
}

// Drive queued operations on the mounted UI thread, not by remounting the
// tester. Repeated idle frames should not apply the last operation again.
func previewActions(t *testing.T, apply, link func(*ui.Context)) (*ui.Tester, func()) {
	t.Helper()
	var context *ui.Context
	tt := uitest.Fast(func(c *ui.Context) {
		context = c
		if link != nil {
			ui.Button("cmd-link").OnClick(func() { link(c) })
		}
	}, 480, 320, "en")
	t.Cleanup(tt.Close)
	return tt, func() { context.Post(func() { apply(context) }); tt.Frame() }
}
func clickBrowserLink(tt *ui.Tester) error {
	btn, ok := tt.AccessByRole(ui.RoleButton, "cmd-link")
	if !ok {
		return fmt.Errorf("missing cmd-link button")
	}
	point := btn.Bounds.Center()
	tt.Press(point, ui.Cmd|ui.Ctrl)
	tt.Release(point)
	return nil
}
func previewWebViewAt(tt *ui.Tester, x, y float32) ui.NativeWebView {
	return tt.WebViewAt(ui.Point{X: x, Y: y})
}
func closePreviewTester(tt *ui.Tester)                       { tt.Close() }
func clickPreviewControl(tt *ui.Tester, entry ui.AccessInfo) { tt.ClickAt(entry.Bounds.Center()) }
func resizeBrowserTester(tt *ui.Tester, w, h int)            { tt.Resize(float32(w), float32(h)) }
func moveBrowserPointer(tt *ui.Tester, x, y float32)         { tt.MoveTo(ui.Point{X: x, Y: y}) }
