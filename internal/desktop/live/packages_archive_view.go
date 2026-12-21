package live

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (r *Runtime) pluginArchiveDialog(c *ui.Context) {
	current := func() *pluginArchiveReview {
		r.App.Observe()
		if r.packages == nil {
			return nil
		}
		return r.packages.archiveReview
	}
	ui.DynamicOn(current, func(a *pluginArchiveReview) {
		if a == nil {
			return
		}
		open := ui.NewSignal(a.open)
		ui.Watch(open.Get, func(shown, was bool) {
			if !was || shown || current() != a {
				return
			}
			if a.pending {
				open.Set(true)
				return
			}
			a.open = false
			a.cancel()
			r.packages.archiveReview = nil
			r.App.Notify()
		})
		kit.Dialog(c, open, func(panel ui.Element) {
			title := i18n.T(c, "plugins_link_title")
			panel.Key("install-archive").Label(title).Style(style.Width(500))
			kit.DialogHeader(c, title)
			kit.DialogBody(c).Key("preview").Style(style.MaxHeight(func() float32 { return min(480, c.Size().Get().Height*.58) }), style.Shrink(1), style.Gap(12)).Children(func() {
				// Inspection publishes the complete preview in one queued update.
				preview := ui.NewMemo(func() [2]string { r.App.Observe(); return [2]string{a.row.ID, a.failure} })
				ui.Dynamic(func() {
					preview.Get()
					p := theme.Of(c)
					a.fields(c, func(key, value string) {
						if value == "" {
							return
						}
						ui.Column().Key(key).Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
							ui.Text(i18n.T(c, key)).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
							ui.Text(archiveLabel(value)).Style(style.Width(style.Fill), style.FontSize(kit.RowFont), style.TextColor(p.PopoverForeground))
						})
					})
					switch {
					case a.failure != "":
						ui.Text(i18n.T(c, a.failure)).Style(style.FontSize(kit.RowFont), style.TextColor(p.Danger))
					case a.row.ID == "":
						ui.Text(i18n.T(c, "plugins_preparing_package")).Style(style.FontSize(kit.RowFont))
					default:
						ui.Text(i18n.T(c, "plugins_link_trust")).Style(style.Width(style.Fill), style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
					}
				})
			})
			kit.DialogFooter(c, func() {
				type actions struct{ failed, ready, pending bool }
				ui.DynamicOn(func() actions {
					r.App.Observe()
					return actions{a.failure != "", a.row.ID != "", a.pending}
				}, func(state actions) {
					if state.failed {
						kit.Secondary(c, i18n.T(c, "close")).Key("close").OnClick(func() { open.Set(false) })
						return
					}
					kit.Secondary(c, i18n.T(c, "settings_cancel")).Key("cancel").Disabled(state.pending).OnClick(func() { open.Set(false) })
					if !state.ready {
						return
					}
					label := "plugins_install"
					if a.current.Revision != 0 {
						label = "plugins_settings_replace"
					}
					kit.PrimaryBusy(c, i18n.T(c, label), false, state.pending).Key("confirm").OnClick(func() {
						if current() == a && open.Peek() && a.open && !a.pending && a.failure == "" {
							a.pending = true
							a.confirm <- a.current.Revision
							r.App.Notify()
						}
					})
				})
			})
		})
	})
}
