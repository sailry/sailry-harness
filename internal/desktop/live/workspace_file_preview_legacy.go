//go:build !mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (r *Runtime) mountWorkspacePreview(_ *worktreeDocumentPreview, draw func()) { draw() }
func drawWorkspacePreview(c *ui.Context, view *fileview.View, stacked bool, file conversation.File, callbacks fileview.Callbacks) {
	ui.Column(c.Key(file.ID)).Grow(1).MinHeight(0).Children(func() {
		bar := ui.Row(c.Key("toolbar")).Height(36).Shrink(0).PaddingX(8).Gap(4).AlignItems(ui.Center).Label(i18n.T(c, "content_preview"))
		if stacked {
			bar.Height(44).PaddingStart(14).PaddingEnd(40)
		}
		bar.Children(func() {
			if stacked {
				ui.Row(c.Key("filename")).Grow(1).MinWidth(0).Gap(7).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, conversation.FileIcon(file)).FontSize(kit.IconFont).TextColor(theme.Of(c).Primary).Shrink(0)
					ui.Text(c, file.Name()).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).Tooltip(file.Path)
				})
			} else {
				fileview.Title(c, file)
			}
			fileview.Tools(c, file, callbacks)
		})
		content := func() { fileview.Content(c, view, file.ID, file, callbacks) }
		if stacked {
			ui.Column(c.Key("preview")).Grow(1).MinHeight(0).MinWidth(0).Clip().Children(content)
		} else {
			content()
		}
	})
}
