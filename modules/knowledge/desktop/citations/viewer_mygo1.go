//go:build mygo1

package citations

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// render pages through a live source or an in-memory preview.
func render(c *ui.Context, r *shell.CitationView) {
	p := theme.Of(c)
	open := ui.NewSignal(r.Open)
	ui.Watch(open.Get, func(on, _ bool) { r.Open = on })
	page := ui.NewSignal(r.Page)
	title := i18n.T(c, "knowledge_source")
	kit.Dialog(c, open, func(dialog ui.Element) {
		dialog.Key("knowledge").Label(title).Style(style.Width(func() float32 { return min(800, c.Size().Get().Width-48) }))
		kit.DialogHeader(c, title)
		ui.Dynamic(func() {
			index := page.Get()

			ct := r.Citation
			path, text := ct.Path, ""
			first, last := index == 0, index >= len(ct.Pages)-1
			previous, next := func() { r.Page--; page.Set(r.Page) }, func() { r.Page++; page.Set(r.Page) }
			if live := r.Live; live != nil {
				ct.Title, path, text = live.Title, live.Path, live.Text
				first, last = live.Unavailable || live.Pending || live.First, live.Unavailable || live.Pending || live.Last
				previous, next = func() { live.Turn(false) }, func() { live.Turn(true) }
			} else {
				text = ct.Pages[index]
			}
			ui.Text(ct.Title).Style(style.FontSize(kit.RowFont))
			if path != "" {
				ui.Text(path).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
			}
			if r.Live != nil && r.Live.Unavailable {
				ui.Text(i18n.T(c, "knowledge_citation_unavailable")).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
			}
			ui.ScrollView().Key("text").Style(style.MaxHeight(func() float32 { return max(160, c.Size().Get().Height-260) }), style.Padding(12), style.Radius(p.Radius), style.Background(p.Muted)).Children(func() {
				ui.Text(text).Style(style.FontSize(kit.CaptionFont), style.Font("monospace")).PreserveSpaces().Selectable()
			})
			kit.DialogFooter(c, func() {
				kit.Secondary(c, i18n.T(c, "knowledge_previous")).Key("previous").Disabled(first).OnClick(previous)
				kit.Secondary(c, i18n.T(c, "knowledge_next")).Key("next").Disabled(last).OnClick(next)
				kit.Secondary(c, i18n.T(c, "knowledge_close")).Key("close").OnClick(func() { open.Set(false) })
			})
		})
	})
}
