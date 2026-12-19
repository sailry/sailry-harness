//go:build mygo1

package live

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (r *Runtime) mountWorkspacePreview(p *worktreeDocumentPreview, draw func()) {
	root := r.localRuntime()
	root.retainPreviewFallback(p.file.ID)
	ui.DynamicOn(func() previewKey {
		root.App.Observe()
		return root.previewKey(p.file.ID, p.file.State)
	}, func(previewKey) { draw() })
}

func drawWorkspacePreview(c *ui.Context, view *fileview.View, stacked bool, file conversation.File, callbacks fileview.Callbacks) {
	ui.Column().Key(file.ID).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		bar := ui.Row().Key("toolbar").Style(s.Height(36), s.Shrink(0), s.PaddingX(8), s.Gap(4), s.Align(s.Center)).Label(i18n.T(c, "content_preview"))
		if stacked {
			bar.Style(s.Height(44), s.PaddingStart(14), s.PaddingEnd(40))
		}
		bar.Children(func() {
			if stacked {
				ui.Row().Key("filename").Style(s.Grow(1), s.MinWidth(0), s.Gap(7), s.Align(s.Center)).Children(func() {
					ui.Icon(conversation.FileIcon(file)).Style(s.FontSize(kit.IconFont), s.TextColor(func() s.Color { return theme.Of(c).Primary }), s.Shrink(0))
					name := ui.Text(file.Name()).Style(s.FontSize(kit.RowFont), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
					kit.Tooltip(c, name, file.Path)
				})
			} else {
				fileview.Title(c, file)
			}
			fileview.Tools(c, file, callbacks)
		})
		content := func() { fileview.Content(c, view, file.ID, file, callbacks) }
		if stacked {
			ui.Column().Key("preview").Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Overflow(s.Clip)).Children(content)
		} else {
			content()
		}
	})
}
