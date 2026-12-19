//go:build !mygo1

package desktop

import (
	"path"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func renderOutputReceipt(c *ui.Context, source shell.ArtifactContext) {
	scope := source.OutputContext
	if scope.App == nil || scope.OwnerNode == "" || scope.OwnerNode != source.Node || scope.Execute == nil {
		return
	}
	box := ui.Column(c.Key("canvas-receipt")).FillWidth().Shrink(0)
	p := ui.Local(box, "receipt", func() destinationPicker { return destinationPicker{} })
	if p.Project != scope.Project || p.Session != scope.Session || p.OwnerNode != scope.OwnerNode || p.App != scope.App || !slices.Equal(source.Paths, p.paths) {
		*p = destinationPicker{OutputContext: scope, paths: slices.Clone(source.Paths), generation: p.generation + 1}
		p.request(model.Request{Action: "get_destination"})
	}
	box.OnUnmount(func() { *p = destinationPicker{generation: p.generation + 1} }).Children(func() {
		r := p.receipt
		if r == nil {
			return
		}
		if r.Status == "failed" {
			ui.Text(c, i18n.T(c, "creative_output_failed")).FontSize(kit.RowFont).TextColor(theme.Of(c).Danger)
			kit.SecondaryIcon(c.Key("retry"), icons.RotateCw, i18n.T(c, "creative_output_retry")).Disabled(p.busy).OnClick(func() { p.retry(r.ID) })
			return
		}
		if r.Status != "placed" {
			return
		}
		ui.Text(c, i18n.T(c, "creative_output_added")).FontSize(kit.RowFont).TextColor(theme.Of(c).SecondaryInk())
		ui.Scroll(c.Key("placed")).MaxHeight(96).Children(func() {
			for _, file := range r.Paths {
				if !model.ValidPath(file) || !slices.Contains(p.paths, file) {
					continue
				}
				b := composer.MenuRow(c, kit.Ghost(c.Key(file), file, false), icons.Dashboard, path.Base(file), theme.Of(c).Foreground, icons.ChevronRight)
				kit.Tooltip(c, b, file)
				b.OnClick(func() { p.reveal(c, r, file) })
			}
		})
	})
}
