//go:build !mygo1

package citations

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// render pages through a live source or an in-memory preview.
func render(c *ui.Context, r *shell.CitationView) {
	p := theme.Of(c)
	w, h := c.Size()
	ct := r.Citation
	path, text := ct.Path, ""
	first, last := r.Page == 0, r.Page >= len(ct.Pages)-1
	previous, next := func() { r.Page-- }, func() { r.Page++ }
	if live := r.Live; live != nil {
		ct.Title, path, text = live.Title, live.Path, live.Text
		first, last = live.Unavailable || live.Pending || live.First, live.Unavailable || live.Pending || live.Last
		previous, next = func() { live.Turn(false) }, func() { live.Turn(true) }
	} else {
		text = ct.Pages[r.Page]
	}
	title := i18n.T(c, "knowledge_source")
	kit.Dialog(c.Key("knowledge"), &r.Open, func() {
		kit.DialogHeader(c, title)
		ui.Text(c, ct.Title).FontSize(kit.RowFont)
		if path != "" {
			ui.Text(c, path).FontSize(kit.RowFont).TextColor(p.MutedForeground)
		}
		if r.Live != nil && r.Live.Unavailable {
			ui.Text(c, i18n.T(c, "knowledge_citation_unavailable")).FontSize(kit.CaptionFont).TextColor(p.MutedForeground)
		}
		ui.Scroll(c.Key("text")).MaxHeight(max(160, h-260)).Padding(12).Radius(p.Radius).Background(p.Muted).Children(func() {
			ui.Text(c, text).FontSize(kit.CaptionFont).Font("monospace").PreserveSpaces().Selectable()
		})
		kit.DialogFooter(c, func() {
			kit.Secondary(c.Key("previous"), i18n.T(c, "knowledge_previous")).Disabled(first).OnClick(previous)
			kit.Secondary(c.Key("next"), i18n.T(c, "knowledge_next")).Disabled(last).OnClick(next)
			kit.Secondary(c.Key("close"), i18n.T(c, "knowledge_close")).OnClick(func() { r.Open = false })
		})
	}).Width(min(800, w-48)).Label(title)
}
