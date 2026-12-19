//go:build mygo1

package desktop

import (
	"path"
	"slices"

	st "github.com/egoist/mygo/style"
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
	box := ui.Column().Key("canvas-receipt").Style(st.Width(st.Fill), st.Shrink(0))
	updates := ui.NewSignal(0)
	p := &destinationPicker{OutputContext: scope, paths: slices.Clone(source.Paths), notify: func() { updates.Set(updates.Peek() + 1) }}
	ui.OnCleanup(func() { *p = destinationPicker{generation: p.generation + 1} })
	p.request(model.Request{Action: "get_destination"})
	box.Children(func() {
		ui.Dynamic(func() {
			updates.Get()
			r := p.receipt
			if r == nil {
				return
			}
			if r.Status == "failed" {
				ui.Text(i18n.T(c, "creative_output_failed")).Style(st.FontSize(kit.RowFont), st.TextColor(theme.Of(c).Danger))
				kit.SecondaryIcon(c, icons.RotateCw, i18n.T(c, "creative_output_retry")).Key("retry").Disabled(p.busy).OnClick(func() { p.retry(r.ID) })
				return
			}
			if r.Status != "placed" {
				return
			}
			ui.Text(i18n.T(c, "creative_output_added")).Style(st.FontSize(kit.RowFont), st.TextColor(theme.Of(c).SecondaryInk()))
			ui.ScrollView().Key("placed").Style(st.MaxHeight(96)).Children(func() {
				for _, file := range r.Paths {
					if !model.ValidPath(file) || !slices.Contains(p.paths, file) {
						continue
					}
					b := composer.MenuRow(c, kit.Ghost(c, file, false).Key(file), icons.Dashboard, path.Base(file), theme.Of(c).Foreground, icons.ChevronRight)
					kit.Tooltip(c, b, file)
					b.OnClick(func() { p.reveal(c, r, file) })
				}
			})
		})
	})
}
