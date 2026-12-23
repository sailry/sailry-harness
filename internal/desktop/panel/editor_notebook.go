package panel

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func (pr *Project) notebookEditorPreview(c *ui.Context, path string, own bool) {
	item := pr.Files.item(path)
	state := item.documentState()
	page := state.notebook
	if page != nil && !page.Loading && len(page.Cells) == 0 && !page.Failed {
		// A notebook without cells is an empty document: the state fills
		// the area, which a scroll's content does not.
		empty(c, icons.File, "notebook_empty")
		return
	}
	scrollBox := ui.ScrollView().Key("notebook").TrackScroll(scroll(&item.text, own)).Style(style.Grow(1), style.MinHeight(0), style.Padding(12), style.Gap(12)).Children(func() {
		if page == nil || page.Loading && len(page.Cells) == 0 {
			kit.Skeleton(c, kit.SkeletonProps{Height: 48})
			return
		}
		border := style.Dynamic(func() style.Attr {
			p := theme.Of(c)
			return style.Of(style.BorderColor(p.Border), style.Radius(p.Radius))
		})
		muted := func() style.Color { return theme.Of(c).MutedForeground }
		for _, cell := range page.Cells {
			label := func() string { return i18n.T(c, "notebook_cell", "number", cell.Index+1) }
			ui.Column().Key(cell.Index).Style(style.Gap(8), style.Padding(12), style.BorderWidth(1), border).Children(func() {
				ui.Row().Style(style.Gap(8)).Children(func() {
					ui.Text(label)
					ui.Text(cell.Kind).Style(style.FontSize(kit.CaptionFont), style.TextColor(muted))
				})
				if cell.Kind == "markdown" {
					kit.Markdown(c, cell.Source, kit.MarkdownProps{})
				} else {
					notebookEditorCode(c, cell.Source, page.Language, cell.Kind == "code")
				}
				for _, output := range cell.Outputs {
					notebookEditorCode(c, output, "", false)
				}
				for _, image := range cell.Images {
					width, height := float32(image.Width), float32(image.Height)
					if width > 0 && height > 0 {
						kit.Image(c, image.Source, kit.ImageProps{Contain: true, Variant: kit.ImageBorderless}).Label(label).Style(style.MaxWidth(width), style.MaxHeight(512), style.AspectRatio(width/height))
					}
				}
				if cell.Truncated {
					ui.Text(func() string { return i18n.T(c, "files_content_partial") }).Style(style.FontSize(kit.CaptionFont), style.TextColor(muted))
				}
			})
		}
	})
	*state.focusFor(own) = scrollBox
	if page != nil && (page.Failed || page.Next != nil) {
		label := "notebook_more"
		if page.Failed {
			label = "chat_retry"
		}
		text := func() string { return i18n.T(c, label) }
		kit.GhostLook(c, ui.ButtonBase().Label(text), false).Style(style.Height(32), style.Width(style.Fill)).Disabled(page.Loading || pr.Actions.ReadNotebook == nil).Children(func() { ui.Text(text).Style(style.FontSize(kit.CaptionFont)) }).OnClick(func() {
			offset := uint64(0)
			if page.Next != nil {
				offset = *page.Next
			}
			pr.Actions.ReadNotebook(path, offset)
		})
	}
}

func notebookEditorCode(c *ui.Context, source, language string, code bool) {
	height := float32(min(max(strings.Count(source, "\n")+1, 1), 24)*20 + 20)
	var syntax *editor.Language
	if code {
		syntax = editor.LanguageNamed(language)
	}
	kit.Code(c, ui.Column().Style(style.Height(height), style.Overflow(style.Clip)), source, kit.CodeOptions{Language: syntax, Numbers: true, Bind: func(native *editor.State) {
		native.ReadOnly, native.FitContent, native.NoScrollbars = true, false, false
	}})
}

// A failed draft preview keeps its bytes and returns to their source editor.
func (pr *Project) EditorNotebookFailed(path string, page *viewmodel.EditorNotebook, draft bool) {
	defer pr.Refresh()
	if pr.EditorNotebook(path) != page {
		return
	}
	page.Loading, page.Failed = false, true
	if draft {
		pr.Files.items[path].source = 1
	}
}
