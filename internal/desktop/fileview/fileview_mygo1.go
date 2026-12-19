//go:build mygo1

package fileview

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// View owns the editor and gallery for one preview. Progress is the initial
// fraction read, or zero if unknown. Use SetProgress while mounted.
type View struct {
	Progress float64
	progress *ui.Signal[float64]
	images   kit.Viewer[conversation.Image]
	editor   *editor.State
	dialog   *ui.Signal[*dialogFile]
}

// Find runs the editor command so focus moves into the search field and
// Escape closes the find bar before the enclosing preview.
func (v *View) Find() bool {
	if v.editor == nil {
		return false
	}
	v.editor.Run(editor.Find)
	// A preview starts with an empty query, not the word at its caret.
	v.editor.Find("")
	return true
}

// SetProgress updates just the loading bar, not the preview's contents.
func (v *View) SetProgress(value float64) {
	v.Progress = value
	if v.progress != nil {
		v.progress.Set(value)
	}
}

// Tools are a preview's actions: Copy for text, Download and Open.
func Tools(c *ui.Context, f conversation.File, cb Callbacks) {
	ui.Dynamic(func() {
		if f.State == conversation.PreviewReady && (f.Kind == conversation.CodeFile || f.Kind == conversation.TextFile || f.Kind == conversation.MarkdownFile) {
			kit.IconButton(c, icons.Copy, i18n.T(c, "content_copy"), 28, false).Key("copy").OnClick(func() {
				c.WriteClipboard(f.Text)
				kit.Copied(c)
			})
		}
		if cb.Download != nil {
			kit.IconButton(c, icons.Download, i18n.T(c, "files_download"), 28, false).Key("download").OnClick(cb.Download)
		}
		if cb.OpenExternal != nil {
			kit.IconButton(c, icons.ExternalLink, i18n.T(c, "files_open_system"), 28, false).Key("open").OnClick(cb.OpenExternal)
		}
	})
}

// Title is the dialog bar's file: its icon and path.
func Title(c *ui.Context, f conversation.File) {
	ui.Icon(conversation.FileIcon(f)).Style(s.FontSize(16), s.Shrink(0), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
	path := ui.Text(f.Path).Style(s.FontSize(kit.RowFont), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Shrink(1), s.MinWidth(0))
	kit.Tooltip(c, path, f.Path)
}

func actions(c *ui.Context, cb Callbacks) {
	if cb.Download != nil {
		kit.Secondary(c, i18n.T(c, "files_download")).Key("download").OnClick(cb.Download)
	}
	if cb.OpenExternal != nil {
		kit.Secondary(c, i18n.T(c, "files_open_system")).Key("system").OnClick(cb.OpenExternal)
	}
}

func (v *View) state(c *ui.Context, name string, cb Callbacks) {
	label := func() string { return i18n.T(c, name) }
	ui.Column().Key("state").Style(s.Grow(1), s.Padding(16), s.Gap(12)).Children(func() {
		ui.Text(label).Style(s.FontSize(kit.RowFont), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
		if name == "artifact_preview_loading" {
			progress := ui.NewSignal(v.Progress)
			v.progress = progress
			ui.OnCleanup(func() {
				if v.progress == progress {
					v.progress = nil
				}
			})
			ui.ProgressBar(func() float64 {
				if value := progress.Get(); value > 0 {
					return value
				}
				return -1
			}).Key("progress").Style(s.Width(s.Fill), s.MaxWidth(360), s.Height(4)).Label(label)
		} else if cb.Download != nil || cb.OpenExternal != nil {
			ui.Row().Key("actions").Style(s.Gap(8), s.AlignSelf(s.Start)).Children(func() {
				ui.Dynamic(func() { actions(c, cb) })
			})
		}
	})
}

// Content mounts a panel preview or the body of the file dialog.
func Content(c *ui.Context, v *View, key string, f conversation.File, cb Callbacks) {
	switch f.State {
	case conversation.PreviewLoading:
		v.state(c, "artifact_preview_loading", cb)
		return
	case conversation.PreviewFailed:
		v.state(c, "artifact_preview_failed", cb)
		return
	case conversation.PreviewLarge:
		v.state(c, "artifact_preview_large", cb)
		return
	case conversation.PreviewChanged:
		v.state(c, "artifact_preview_changed", cb)
		return
	}
	if cb.Render != nil && cb.Render(c, f) {
		return
	}
	switch f.Kind {
	case conversation.OtherFile, conversation.DocumentFile:
		ui.Dynamic(func() {
			p := kit.ResultProps{Icon: conversation.FileIcon(f), Title: f.Name(), SubTitle: conversation.Kind(c, f)}
			if cb.Download != nil || cb.OpenExternal != nil {
				p.Extra = func() { actions(c, cb) }
			}
			kit.Result(c, p).Style(s.Grow(1), s.Justify(s.Center))
		})
		return
	case conversation.TextFile, conversation.CodeFile:
		// The editor scrolls itself, keeping its find bar visible.
		o := kit.CodeOptions{Numbers: true, Wrap: true, Fill: true, Bind: func(st *editor.State) {
			v.editor = st
			ui.OnCleanup(func() {
				if v.editor == st {
					v.editor = nil
				}
			})
		}}
		if f.Kind == conversation.CodeFile {
			o.Language = editor.LanguageFor(f.Path)
		}
		kit.Code(c, ui.Column().Key("artifact-"+key).Style(s.Grow(1), s.MinHeight(0), s.PaddingY(12)), f.Text, o)
		return
	}
	ui.ScrollView().Key("artifact-"+key).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		switch f.Kind {
		case conversation.MarkdownFile:
			ui.Column().Style(s.Padding(16, 20)).Children(func() {
				kit.Markdown(c, f.Text, kit.MarkdownProps{Variant: kit.MarkdownFile, Options: cb.Markdown})
			})
		case conversation.ImageFile:
			ui.Box().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				if f.Image == nil || f.Image.Source == nil {
					kit.Image(c, nil, kit.ImageProps{Height: 240}).Label(func() string { return i18n.T(c, "chat_image_loading") })
					return
				}
				im := *f.Image
				kit.ImageViewer(c, &v.images, viewerItem, func(action kit.ImageAction, shown conversation.Image) {
					if cb.Image != nil {
						cb.Image(action, shown)
					}
				})
				img := kit.Image(c, im.Source, kit.ImageProps{Fill: true, Contain: true, Variant: kit.ImageBorderless, Alt: f.Path,
					OnOpen: func() { v.images.Show([]conversation.Image{im}, 0) }}).Style(s.Width(s.Fill), s.Radius(0))
				if im.Width > 0 && im.Height > 0 {
					img.Style(s.AspectRatio(float32(im.Width) / float32(im.Height)))
				}
			})
		}
	})
}

func viewerItem(im conversation.Image) kit.ViewerItem {
	return kit.ViewerItem{Source: im.Source, Animation: im.Animation, Name: im.Name}
}
