//go:build mygo1

package desktop

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func renderTab(c *ui.Context, state *panel.State, tab panel.Tab) { renderBrowser(c, state, tab, nil) }

func renderBrowser(c *ui.Context, state *panel.State, tab panel.Tab, observe func()) {
	if !state.Live {
		panel.RenderBrowserSample(c, state, tab)
		return
	}
	a := state.BrowserActions
	if a == nil {
		kit.Result(c, kit.ResultProps{Icon: icons.Web, Title: i18n.T(c, "unavailable")}).Style(style.Grow(1), style.Justify(style.Center))
		return
	}
	b := state.BrowserAddress(c, tab)
	page := ui.NewMemo(func() panel.BrowserPage {
		if observe != nil {
			observe()
		}
		return a.Page(tab.ID)
	})
	pickable := func() bool {
		p := page.Get()
		return a.Pick != nil && (p.Picking || p.Address != "" && !p.Loading && p.Error == "")
	}
	reload := func() {
		p := page.Get()
		if p.Loading {
			a.Stop(tab.ID)
		} else if p.Address != "" {
			a.Reload(tab.ID)
		}
	}
	col := ui.Column().Key("browser").Style(style.Grow(1), style.MinHeight(0))
	col.OnShortcut(ui.Cmd, ui.KeyR, func() {
		if !c.ShortcutRepeated() && page.Get().Address != "" {
			a.Reload(tab.ID)
		}
	})
	col.OnShortcut(ui.Cmd|ui.Shift, ui.KeyC, func() {
		if !c.ShortcutRepeated() && pickable() {
			a.Pick(tab.ID)
		}
	})
	col.OnShortcut(ui.Cmd|ui.Shift, ui.KeyI, func() {
		if !c.ShortcutRepeated() && page.Get().Address != "" && a.Inspect != nil {
			a.Inspect(tab.ID)
		}
	})
	col.Children(func() {
		ui.Row().Key("toolbar").Style(style.Height(40), style.Shrink(0), style.PaddingX(8), style.Gap(4), style.BorderWidth(0, 0, 1, 0), style.BorderColor(theme.Of(c).Border)).Children(func() {
			ui.Dynamic(func() {
				p := page.Get()
				kit.Action(c, icons.ArrowLeft, i18n.T(c, "browser_back"), !p.Back).Key("back").OnClick(func() { a.Back(tab.ID) })
				kit.Action(c, icons.ArrowRight, i18n.T(c, "browser_forward"), !p.Forward).Key("forward").OnClick(func() { a.Forward(tab.ID) })
				if p.Loading {
					kit.Action(c, icons.Close, i18n.T(c, "browser_stop"), false).Key("reload").OnClick(reload)
				} else {
					kit.Action(c, icons.Reload, i18n.T(c, "browser_reload"), p.Address == "").Key("reload").OnClick(reload)
				}
			})
			label := i18n.T(c, "browser_address")
			if b.Text == b.Shown {
				b.Shown = ui.Untrack(page.Get).Address
				b.Text = b.Shown
			}
			text := ui.NewSignal(b.Text)
			field := ui.TextInput(text).Placeholder(label).OnChange(func() { b.Text = text.Peek() })
			initial := b.Field == (ui.Element{})
			field.Key("address").Label(label).Style(style.Grow(1), style.Height(28)).Ref(&b.Field)
			if initial {
				field.AutoFocus()
			}
			show := func(address string) { b.Shown, b.Text = address, address; text.Set(address) }
			ui.Watch(func() string { return page.Get().Address }, func(address, _ string) {
				if b.Text == b.Shown && !field.Composing() {
					show(address)
				}
			})
			field.OnKey(func(ev ui.KeyEvent) bool {
				if ev.Key != ui.KeyEscape || ev.Mods != 0 || b.Text == b.Shown || field.Composing() {
					return false
				}
				show(page.Get().Address)
				return true
			})
			field.OnSubmit(func() {
				address, ok := panel.BrowserDestination(b.Text)
				if !ok {
					if strings.TrimSpace(b.Text) != "" {
						kit.Toast(c, kit.Failed, i18n.T(c, "browser_invalid_address"))
					}
					return
				}
				if a.Navigate(tab.ID, address) {
					show(address)
				}
			})
			if a.Pick != nil {
				ui.Dynamic(func() {
					p := page.Get()
					available := pickable()
					pick := "browser_annotate"
					if p.Picking {
						pick = "browser_cancel_selection"
					}
					hint := kit.KeyText(ui.Cmd|ui.Shift, ui.KeyC)
					x := kit.IconButtonHint(c, icons.Target, i18n.T(c, pick), hint, 28, p.Picking).Key("pick").Disabled(!available)
					if !available {
						x.Style(style.Opacity(0.5))
					}
					x.OnClick(func() { a.Pick(tab.ID) })
				})
			}
			kit.MenuButton(c, "browser-more", func(x ui.Element) {
				kit.IconLook(c, x, icons.EllipsisVertical, i18n.T(c, "more"), "", 28, false)
			}, func(m *kit.Menu) {
				if a.Inspect != nil && m.Item(i18n.T(c, "browser_inspect")).Icon(icons.Code).
					Shortcut(kit.KeyText(ui.Cmd|ui.Shift, ui.KeyI)).Disabled(page.Get().Address == "").Chosen() {
					a.Inspect(tab.ID)
				}
				if a.Settings != nil && m.Item(i18n.T(c, "settings")).Icon(icons.Settings).Chosen() {
					a.Settings()
				}
			})
		})
		ui.Show(func() bool { return page.Get().Loading }, func() {
			ui.ProgressBar(-1).Key("loading").Style(style.Width(style.Fill), style.Height(2), style.Shrink(0))
		})
		ui.DynamicOn(func() string { return page.Get().Error }, func(problem string) {
			if problem != "" {

				kit.Result(c, kit.ResultProps{Status: kit.ResultError, Title: i18n.T(c, problem), SubTitle: page.Get().Address, Extra: func() {
					kit.Secondary(c, i18n.T(c, "browser_reload")).Key("retry").OnClick(func() { a.Reload(tab.ID) })
				}}).Style(style.Grow(1), style.Justify(style.Center))
				return
			}
			if !a.View(c, tab.ID) {
				kit.Result(c, kit.ResultProps{Icon: icons.Web, Title: i18n.T(c, "browser_unavailable")}).Style(style.Grow(1), style.Justify(style.Center))
			}
		})
	})
}
