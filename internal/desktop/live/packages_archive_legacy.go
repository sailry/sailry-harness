//go:build !mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (r *Runtime) pluginArchiveDialog(c *ui.Context) {
	if r.packages == nil || r.packages.archiveReview == nil {
		return
	}
	a := r.packages.archiveReview
	w, h := c.Size()
	p := theme.Of(c)
	title := i18n.T(c, "plugins_link_title")
	kit.Dialog(c.Key("install-archive"), &a.open, func() {
		kit.DialogHeader(c, title)
		kit.DialogBody(c.Key("preview")).MaxHeight(min(480, h*.58)).Gap(12).Children(func() {
			field := func(key, value string) {
				if value == "" {
					return
				}
				ui.Column(c.Key(key)).FillWidth().Gap(4).Children(func() {
					ui.Text(c, i18n.T(c, key)).FontSize(kit.RowFont).TextColor(p.MutedForeground)
					ui.Text(c, archiveLabel(value)).FillWidth().FontSize(kit.RowFont).TextColor(p.PopoverForeground)
				})
			}
			a.fields(c, field)
			switch {
			case a.failure != "":
				ui.Text(c, i18n.T(c, a.failure)).FontSize(kit.RowFont).TextColor(p.Danger)
			case a.row.ID == "":
				ui.Text(c, i18n.T(c, "plugins_preparing_package")).FontSize(kit.RowFont)
			default:
				ui.Text(c, i18n.T(c, "plugins_link_trust")).FillWidth().FontSize(kit.RowFont).TextColor(p.MutedForeground)
			}
		})
		kit.DialogFooter(c, func() {
			if a.failure != "" {
				kit.Secondary(c.Key("close"), i18n.T(c, "close")).OnClick(func() { a.open = false })
				return
			}
			kit.Secondary(c.Key("cancel"), i18n.T(c, "settings_cancel")).Disabled(a.pending).OnClick(func() { a.open = false })
			if a.row.ID == "" {
				return
			}
			label := "plugins_install"
			if a.current.Revision != 0 {
				label = "plugins_settings_replace"
			}
			kit.PrimaryBusy(c.Key("confirm"), i18n.T(c, label), false, a.pending).OnClick(func() {
				if a.open && !a.pending && a.failure == "" {
					a.pending = true
					a.confirm <- a.current.Revision
				}
			})
		})
	}).Width(min(500, w-48)).Label(title)
	if !a.open {
		if a.pending {
			a.open = true
			return
		}
		a.cancel()
		r.packages.archiveReview = nil
	}
}
