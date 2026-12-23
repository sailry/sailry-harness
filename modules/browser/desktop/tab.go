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
	canInspect := ui.NewMemo(func() bool { return a.Inspect != nil && page.Get().Address != "" })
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
	kit.OnShortcutOnce(col, ui.Cmd, ui.KeyR, func() {
		if page.Get().Address != "" {
			a.Reload(tab.ID)
		}
	})
	kit.OnShortcutOnce(col, ui.Cmd|ui.Shift, ui.KeyC, func() {
		if pickable() {
			a.Pick(tab.ID)
		}
	})
	kit.OnShortcutOnce(col, ui.Cmd|ui.Shift, ui.KeyI, func() {
		if canInspect.Get() {
			a.Inspect(tab.ID)
		}
	})
	col.Children(func() {
		ui.Row().Key("toolbar").Style(style.Height(40), style.Shrink(0), style.PaddingX(8), style.Gap(4), style.BorderWidth(0, 0, 1, 0), style.BorderColor(func() style.Color { return theme.Of(c).Border })).Children(func() {
			type navigation struct{ back, forward, loading, empty bool }
			controls := ui.NewMemo(func() navigation {
				p := page.Get()
				return navigation{p.Back, p.Forward, p.Loading, p.Address == ""}
			})
			ui.Dynamic(func() {
				p := controls.Get()
				kit.Action(c, icons.ArrowLeft, i18n.T(c, "browser_back"), !p.back).Key("back").OnClick(func() { a.Back(tab.ID) })
				kit.Action(c, icons.ArrowRight, i18n.T(c, "browser_forward"), !p.forward).Key("forward").OnClick(func() { a.Forward(tab.ID) })
				if p.loading {
					kit.Action(c, icons.Close, i18n.T(c, "browser_stop"), false).Key("reload").OnClick(reload)
				} else {
					kit.Action(c, icons.Reload, i18n.T(c, "browser_reload"), p.empty).Key("reload").OnClick(reload)
				}
			})
			label := func() string { return i18n.T(c, "browser_address") }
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
				picking := ui.NewMemo(func() bool { return page.Get().Picking })
				enabled := ui.NewMemo(pickable)
				ui.Dynamic(func() {
					active, available := picking.Get(), enabled.Get()
					pick := "browser_annotate"
					if active {
						pick = "browser_cancel_selection"
					}
					hint := kit.KeyText(ui.Cmd|ui.Shift, ui.KeyC)
					x := kit.IconButtonHint(c, icons.Target, i18n.T(c, pick), hint, 28, active).Key("pick").Disabled(!available)
					if !available {
						x.Style(style.Opacity(0.5))
					}
					x.OnClick(func() { a.Pick(tab.ID) })
				})
			}
			ui.Dynamic(func() {
				kit.MenuButton(c, "browser-more", func(x ui.Element) {
					kit.IconLook(c, x, icons.EllipsisVertical, i18n.T(c, "more"), "", 28, false)
				}, func(m *kit.Menu) {
					m.DynamicTail(func(m *kit.Menu) {
						enabled := canInspect.Get()
						if a.Inspect != nil && m.Item(i18n.T(c, "browser_inspect")).Icon(icons.Code).
							Shortcut(kit.KeyText(ui.Cmd|ui.Shift, ui.KeyI)).Disabled(!enabled).Chosen() && enabled {
							a.Inspect(tab.ID)
						}
						if a.Settings != nil && m.Item(i18n.T(c, "settings")).Icon(icons.Settings).Chosen() {
							a.Settings()
						}
					})
				})
			})
		})
		ui.Show(func() bool { return page.Get().Loading }, func() {
			ui.ProgressBar(-1).Key("loading").Style(style.Width(style.Fill), style.Height(2), style.Shrink(0))
		})
		// Redirects keep a healthy web view mounted. A failure instead owns
		// both the message and the address shown below it.
		type failure struct{ problem, address string }
		ui.DynamicOn(func() failure {
			p := page.Get()
			if p.Error == "" {
				return failure{}
			}
			return failure{p.Error, p.Address}
		}, func(f failure) {
			if f.problem != "" {
				ui.Dynamic(func() {
					kit.Result(c, kit.ResultProps{Status: kit.ResultError, Title: i18n.T(c, f.problem), SubTitle: f.address, Extra: func() {
						kit.Secondary(c, i18n.T(c, "browser_reload")).Key("retry").OnClick(func() { a.Reload(tab.ID) })
					}}).Style(style.Grow(1), style.Justify(style.Center))
				})
				return
			}
			if !a.View(c, tab.ID) {
				ui.Dynamic(func() {
					kit.Result(c, kit.ResultProps{Icon: icons.Web, Title: i18n.T(c, "browser_unavailable")}).Style(style.Grow(1), style.Justify(style.Center))
				})
			}
		})
	})
}
