//go:build !mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (root *Runtime) mountDocumentPreview(_ *documentTabPreview, _ string, _ func() bool, draw func()) {
	draw()
}
func (root *Runtime) notifyPreviewChange() { root.wake() }
func drawDocumentPreview(c *ui.Context, v *fileview.View, tabID string, curFile conversation.File, callbacks fileview.Callbacks, htmlPreview, showSource bool, toggle func()) {
	pal := theme.Of(c)
	ui.Column(c.Key(tabID)).Fill().MinWidth(0).MinHeight(0).Children(func() {
		ui.Row(c.Key("toolbar")).Height(36).PaddingX(8).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(pal.Border).
			Label(i18n.T(c, "content_preview")).Children(func() {
			fileview.Title(c, curFile)
			if htmlPreview {
				icon, label := icons.FileCode, "content_source"
				if showSource {
					icon, label = icons.Eye, "content_preview"
				}
				kit.IconButton(c.Key("html-mode"), icon, i18n.T(c, label), 32, false).OnClick(toggle)
			}
			fileview.Tools(c, curFile, callbacks)
		})
		fileview.Content(c, v, tabID, curFile, callbacks)
	})
}
func (state *documentTabPreview) setProgress(share float64) {
	state.view.Progress = share
}
