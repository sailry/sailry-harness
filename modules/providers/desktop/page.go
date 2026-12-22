package desktop

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func Page() settings.NativePage {
	return settings.NativePage{
		Section: settings.Providers, MaxWidth: 1072,
		Group: "settings_group_ai",
		Icon:  icons.Cpu,
		Order: 100,
		HeadingActions: func(c *ui.Context, s *settings.State) {
			m := For(s)
			type heading struct {
				available, busy bool
				catalog         preview.Catalog
			}
			state := ui.NewMemo(func() heading {
				m.ObserveProviders()
				return heading{m.available(), m.Busy[settings.BusyCatalog], m.Catalog}
			})
			ui.Dynamic(func() {
				if state.Get().available {
					catalog(c, m)
				}
			})
		},
		Render: func(c *ui.Context, s *settings.State) {
			m := For(s)
			m.render(c)
			providerEditorDialog(c, m)
			m.LoginDialog(c)
		},
	}
}

// Controller owns channel-management drafts and dialogs for a settings window.
type Controller struct {
	*settings.Model
	query, family string
	revealed      string
	removing      string
	provider      providerEditor
	login         *settings.Authorization
	loginFor      string
	loginWarning  loginWarning
	editorUpdates *ui.Signal[struct{}]
	loginUpdates  *ui.Signal[struct{}]
}

func (m *Controller) updateEditor() {
	if m.editorUpdates != nil {
		m.editorUpdates.Notify()
	}
}
func (m *Controller) updateLogin() {
	if m.loginUpdates != nil {
		m.loginUpdates.Notify()
	}
}

// For returns the same controller to the settings page, onboarding and sign-in.
func For(s *settings.State) *Controller {
	return s.NativePageState(settings.Providers, func() any { return &Controller{Model: s.Model} }).(*Controller)
}

func isAccountAuth(auth preview.Auth) bool {
	return auth == preview.AuthOAuth || auth == preview.AuthPlugin
}

// ProviderStatus is what a channel lacks: its key or its login; "" when it
// lacks nothing.
func ProviderStatus(ch *preview.Channel) string {
	if ch.Managed {
		return ""
	}
	switch {
	case ch.Auth == preview.AuthKey && !ch.KeySet:
		return "provider_status_missing_key"
	case isAccountAuth(ch.Auth) && !ch.SignedIn && !ch.AccountPending:
		return "provider_status_signed_out"
	}
	return ""
}

// matches is the query in the name, the API or a model's ID or name.
func matches(ch *preview.Channel, q string) bool {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" || strings.Contains(strings.ToLower(ch.Name+" "+ch.API), q) {
		return true
	}
	return slices.ContainsFunc(ch.Models, func(m preview.ChannelModel) bool {
		return strings.Contains(strings.ToLower(m.ID+" "+m.Name), q)
	})
}

// tokens writes a token count as provider_tokens_k/_m.
func tokens(c *ui.Context, n int) string {
	if n >= 1_000_000 {
		return i18n.T(c, "provider_tokens_m", "count", n/1_000_000)
	}
	return i18n.T(c, "provider_tokens_k", "count", n/1000)
}

func (m *Controller) available() bool {
	return !m.Live || m.ProviderActions.Available == nil || m.ProviderActions.Available()
}

func (m *Controller) render(c *ui.Context) {
	available := ui.NewMemo(func() bool { m.ObserveProviders(); return m.available() })
	ui.Dynamic(func() {
		if !available.Get() {
			kit.Result(c, kit.ResultProps{Icon: icons.Device, Title: i18n.T(c, "unavailable"), Card: true})
			return
		}
		m.channelList(c)
	})
}

func (m *Controller) channelList(c *ui.Context) {
	body := ui.Column().Key("channels").Style(style.Width(style.Fill), style.Gap(14))
	body.Children(func() {
		query, selected := draft(&m.query), draft(&m.family)
		// A preset or editor can change the filters while the toolbar stays mounted.
		ui.Watch(func() string { m.ObserveProviders(); return m.query }, func(v, _ string) { query.Set(v) })
		ui.Watch(func() string { m.ObserveProviders(); return m.family }, func(v, _ string) { selected.Set(v) })
		items := ui.NewMemoFunc(func() channelList {
			m.ObserveProviders()
			return m.visibleChannels(c, selected.Get(), query.Get())
		}, nil)
		shown := ui.NewMemoFunc(func() []string { return items.Get().keys }, slices.Equal[[]string])
		count := ui.NewMemo(func() int { return len(shown.Get()) })
		title := i18n.T(c, "provider_channels")
		ui.Row().Key("toolbar").Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Dynamic(func() {
				n := count.Get()
				ui.Row().Style(style.Grow(1), style.Gap(6), style.Align(style.Center)).Label(fmt.Sprintf("%s %d", title, n)).Children(func() {
					ui.Text(title).Style(style.FontSize(kit.RowFont))
					kit.Tag(c, fmt.Sprint(n))
				})
			})
			search := i18n.T(c, "provider_list_search")
			ui.SearchField(query).Key("search").Style(style.Width(210)).Placeholder(search).Label(search)
			options := ui.NewMemoFunc(func() []family { m.ObserveProviders(); return m.families(c) }, slices.Equal[[]family])
			families(c, options.Get, selected)
			add := settings.IconButton(c, "add", icons.Plus, i18n.T(c, "settings_add"), true, false)
			kit.Tooltip(c, add, i18n.T(c, "provider_add_title"))
			add.OnClick(func() {
				if requireProviderCatalog(c, m, m.ManagedNodeID()) {
					m.provider.add(m)
					m.updateEditor()
				}
			})
		})
		empty := ui.NewMemo(func() bool { return count.Get() == 0 })
		ui.Dynamic(func() {
			if empty.Get() {
				kit.Result(c, kit.ResultProps{Icon: icons.Cpu, Title: i18n.T(c, "provider_empty_live"), Card: true})
				return
			}
			kit.ResponsiveCatalogGrid(c, body, func() { channelCards(c, m, items, shown) })
		})
	})
	type removal struct {
		key, name string
		revision  uint64
	}
	target := ui.NewMemo(func() removal {
		m.ObserveProviders()
		if ch := findChannel(m.providerSettingsChannels(), m.removing); ch != nil {
			return removal{m.removing, settings.ProviderHostLabel(c, m.Model, ch.Node, ch.Name), ch.Revision}
		}
		return removal{}
	})
	ui.Dynamic(func() {
		r := target.Get()
		if r.key == "" {
			return
		}
		ch := findChannel(m.providerSettingsChannels(), r.key)
		if ch == nil {
			return
		}
		node, id := ch.Node, ch.ID
		open := true
		name := r.name
		settings.Confirm(c, "delete", &open, i18n.T(c, "provider_delete_title"), name+"\n"+i18n.T(c, "provider_remove_effect"), i18n.T(c, "settings_delete"), func(ok bool) {
			m.removing = ""
			defer m.Refresh()
			if !ok {
				return
			}
			if m.Live && m.ProviderActions.Remove != nil {
				m.ProviderActions.Remove(node, id, r.revision)
			} else {
				key := r.key
				m.Channels = slices.DeleteFunc(m.Channels, func(x preview.Channel) bool { return channelKey(x.Node, x.ID) == key })
			}
		})
	})
}

// catalog shows the models.dev catalog's state and update action.
func catalog(c *ui.Context, m *Controller) {
	p := theme.Of(c)
	t := func(key string) string { return i18n.T(c, key) }
	ui.Row().Key("catalog").Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
		key := "provider_catalog_never"
		if m.Catalog.Updated {
			key = "provider_catalog_updated"
		} else if m.Catalog.Bundled {
			key = "provider_catalog_bundled"
		}

		ui.Text(t("provider_catalog")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
		if m.Catalog.Updated {
			kit.StatusDot(c, kit.Positive, t(key))
		} else if m.Catalog.Bundled {
			ui.Text(t(key)).Style(style.FontSize(kit.RowFont))
		}
		last := m.Catalog.Last
		if last == "" {
			last = t("provider_catalog_never")
		}
		kit.Tooltip(c, ui.Text(last).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground)), t("provider_catalog_last_update"))
		if m.Busy[settings.BusyCatalog] {
			kit.BusyAction(c, t("provider_catalog_update")).Key("update")
			return
		}
		kit.Action(c, icons.Reload, t("provider_catalog_update"), false).Key("update").OnClick(func() {
			if m.Live && m.ProviderActions.RefreshCatalog != nil {
				m.ProviderActions.RefreshCatalog()
			} else {
				settings.PreviewNotice(c)
			}
		})
	})
}

func requireProviderCatalog(c *ui.Context, m *Controller, node string) bool {
	catalog := m.Catalog
	if m.Live && node != "" && m.ProviderActions.CatalogAt != nil {
		catalog = m.ProviderActions.CatalogAt(node)
	}
	if !m.Live || catalog.Updated || catalog.Bundled {
		return true
	}
	kit.Toast(c, kit.Failed, i18n.T(c, "provider_catalog_required"))
	return false
}

// family is a choice of the list's filter: a brand, by its ID.
type family struct{ id, name string }

// families are the offered brands, then the brands only a channel has (one
// no longer offered), named by the channel.
func (m *Controller) families(c *ui.Context) []family {
	var out []family
	node := m.ManagedNodeID()
	for _, b := range m.Brands {
		if node != "" && b.Node != node {
			continue
		}
		if !slices.ContainsFunc(out, func(f family) bool { return f.id == b.ID }) {
			out = append(out, family{b.ID, providerLabel(c, b.Name, b.Locales)})
		}
	}
	for _, ch := range m.providerSettingsChannels() {
		if ch.Brand == "" || slices.ContainsFunc(out, func(f family) bool { return f.id == ch.Brand }) {
			continue
		}
		name := ch.BrandName
		if name == "" {
			name = ch.Brand[strings.LastIndex(ch.Brand, ":")+1:]
		}
		out = append(out, family{ch.Brand, name})
	}
	return out
}

// families is All, then each brand with its mark, the list's filter.
func families(c *ui.Context, options func() []family, selected *ui.Signal[string]) {
	title := i18n.T(c, "provider_type")
	id, all := "setting-"+title, i18n.T(c, "provider_all")
	shown := ui.NewMemo(func() string {
		current := selected.Get()
		if current == "" {
			return all
		}
		for _, f := range options() {
			if f.id == current {
				return f.name
			}
		}
		return current
	})
	choose := func(item *kit.Item, value string) {
		if item.Checked(value == selected.Peek()).Chosen() && value != selected.Peek() {
			selected.Set(value)
		}
	}
	// The catalog may arrive after the channels, even during a press.
	kit.MenuButton(c, id, func(b ui.Element) {
		kit.SelectTrigger(c, b.Label(title), shown.Get, func() bool { return false }, func() bool { return kit.MenuOpen(c, id) })
	}, func(menu *kit.Menu) {
		choose(menu.Item(all).Image(icons.Settings2), "")
		menu.DynamicTail(func(items *kit.Menu) {
			for _, f := range options() {
				choose(items.Item(f.name).Image(icons.BrandColor(f.id)), f.id)
			}
		})
	}, kit.MenuOptions{MaxHeight: 320, Match: true})
}

// Keep one identity across the picker, channel and editor even after a rename.
func channelIcon(ch *preview.Channel) string {
	if icons.Brand(ch.Icon) != nil {
		return ch.Icon
	}
	return ch.Brand
}

func channelTile(c *ui.Context, ch *preview.Channel, size float32) {
	kit.Logo(c, channelIcon(ch), ch.Name, size)
}

func (m *Controller) channelUsage(c *ui.Context, ch *preview.Channel) *settings.ChannelUsage {
	var usage *settings.ChannelUsage
	if m.Live && m.ProviderActions.Usage != nil {
		usage = m.ProviderActions.Usage(c, ch.Node, ch.ID)
	}
	if usage == nil && ch.Quota != nil && ch.Auth == preview.AuthOAuth {
		var lines []settings.UsageLine
		for _, w := range []struct {
			key string
			v   float64
		}{{"provider_window_5h", ch.Quota.FiveHour}, {"provider_window_7d", ch.Quota.SevenDay}} {
			if w.v < 0 {
				continue
			}
			lines = append(lines, settings.UsageLine{
				Label:    i18n.T(c, w.key),
				Value:    fmt.Sprintf("%.0f%%", w.v),
				Meter:    true,
				Progress: w.v,
			})
		}
		if len(lines) > 0 {
			usage = &settings.ChannelUsage{Lines: lines}
		}
	}

	return usage
}

func channelRow(c *ui.Context, m *Controller, ch *preview.Channel) {
	line := max(float32(16), c.ShapeText("M", style.FontSize(kit.RowFont), 0).Height)
	drawChannel(c, m, ch, func() *preview.Channel { return ch }, func() *settings.ChannelUsage { return m.channelUsage(c, ch) }, func() float32 { return line })
}

func drawChannel(c *ui.Context, m *Controller, ch *preview.Channel, current func() *preview.Channel, usage func() *settings.ChannelUsage, height func() float32) {
	header := c.ShapeText("M", style.FontSize(16), 0).Height + 4 + c.ShapeText("M", style.FontSize(kit.RowFont), 0).Height
	p := theme.Of(c)
	key := channelKey(ch.Node, ch.ID)
	card := kit.SettingsCard(c, ui.Column().Key(key).Style(style.Padding(16), style.Gap(14)))
	if m.revealed == key {
		card.Style(style.BorderWidth(1), style.BorderColor(p.Primary.Alpha(.55)))
	}
	card.Children(func() {
		ui.Row().Key("row").Style(style.MinHeight(header), style.Gap(10), style.Align(style.Center)).Children(func() {
			access := protocolName(c, ch.API)
			if ch.Managed {
				access = i18n.T(c, "provider_managed")
			} else if ch.Auth == preview.AuthOAuth {
				access = "OAuth"
			}
			var b ui.Element
			if ch.Managed || ch.ConfigurationReadOnly {
				b = ui.Row().Key("details")
			} else {
				b = ui.ButtonBase().Key("details").Label(ch.Name).Style(style.Cursor(style.CursorPointer)).OnClick(func() {
					if live := current(); live != nil {
						m.provider.edit(m, live)
						m.updateEditor()
					}
				})
			}
			b.Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.MinHeight(header), style.Gap(10), style.Justify(style.Start), style.Align(style.Center), style.Opacity(enabledOpacity(ch.Enabled)))
			b.Children(func() {
				channelTile(c, ch, 32)
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(4)).Children(func() {
					ui.Text(ch.Name).Style(style.FontSize(16), style.SingleLine(true), style.Ellipsis("…"))
					if access != "" {
						ui.Text(access).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground), style.SingleLine(true), style.Ellipsis("…"))
					}
				})
			})
			if !ch.Managed {
				enabled := ui.NewSignal(ch.Enabled)
				ui.Watch(enabled.Get, func(value, _ bool) {
					ch := current()
					if ch == nil || ch.Enabled == value {
						return
					}
					ch.Enabled = value
					if m.Live && m.ProviderActions.Enable != nil {
						m.ProviderActions.Enable(ch.Node, ch.ID, ch.Revision, ch.Enabled)
					}
					m.Refresh()
				})
				ui.Switch(enabled, "").Key("enabled").Label(i18n.T(c, "provider_enabled") + " " + ch.Name).Disabled(ch.ConfigurationReadOnly)
				channelMenu(c, m, key, current)
			}
		})
		slot := ui.Column().Key("quota-slot").Style(style.Gap(14), style.Width(style.Fill))
		slot.Style(style.MinHeight(height))
		slot.Children(func() {
			channelUsage(c, ch.Enabled, usage)
			attention := ui.NewMemo(func() channelAttention { return m.attention(current()) })
			ui.Dynamic(func() {
				v := attention.Get()
				if !v.discovering && v.status == "" && !v.retry {
					return
				}
				ui.Row().Key("attention").Children(func() {
					if v.discovering {
						ui.Row().Key("discovering").Style(style.Shrink(0), style.PaddingX(8), style.Gap(6), style.Align(style.Center)).Children(func() {
							kit.BusySized(c, 12)
							ui.Text(i18n.T(c, "provider_discovering_models")).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
						})
					} else if v.status != "" {
						ui.Row().Key("status").Style(style.Shrink(0), style.PaddingX(8), style.Gap(6), style.Align(style.Center)).Children(func() {
							ui.Box().Style(style.Size(6, 6), style.Radius(3), style.Background(p.Warning))
							ui.Text(i18n.T(c, v.status)).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
						})
					} else {
						label := i18n.T(c, "provider_discover")
						if v.modelError != "" {
							label = i18n.T(c, "provider_retry_models")
						}
						retryBtn := kit.SecondaryLook(c, ui.ButtonBase().Key("retry-models").Label(label)).Style(style.Gap(5), style.Shrink(0)).Children(func() {
							ui.Icon(icons.Reload).Key("ico").Style(style.FontSize(12), style.Shrink(0)).PassThrough(true)
							ui.Text(label).Key("lbl").Style(style.FontSize(kit.RowFont), style.SingleLine(true))
						}).OnClick(func() {
							m.ProviderActions.SyncModels(ch.Node, ch.ID)
						})
						if v.modelError != "" {
							kit.Tooltip(c, retryBtn, v.modelError)
						}
					}
				})
			})
		})
		ui.Box().Style(style.Grow(1), style.Justify(style.End)).Children(func() { ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(p.Separator())) })
		type footer struct {
			count      int
			name       string
			hasDefault bool
		}
		models := ui.NewMemo(func() footer {
			ch := current()
			if ch == nil {
				return footer{}
			}
			return footer{len(ch.Models), defaultModelName(ch), ch.Default >= 0 && ch.Default < len(ch.Models)}
		})
		ui.Dynamic(func() {
			v := models.Get()
			count := i18n.T(c, "provider_model_count", "count", v.count)
			ui.Row().Key("models").Label(ch.Name+" "+count).Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Icon(icons.Cpu).Style(style.FontSize(16), style.TextColor(p.MutedForeground))
				ui.Text(count).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(0))
				ui.Spacer()
				if v.hasDefault {
					name := v.name
					kit.Tooltip(c, ui.Text(name).Style(style.FontSize(kit.RowFont), style.MinWidth(0), style.Shrink(1), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(p.MutedForeground)), i18n.T(c, "provider_default")+" "+name)
				}
			})
		})
	})
}

// Keep custom billing windows and credit-only providers in their own units.
func channelUsage(c *ui.Context, enabled bool, usage func() *settings.ChannelUsage) {
	type groupShape struct {
		lines int
		card  bool
	}
	shape := ui.NewMemo(func() groupShape {
		if u := usage(); u != nil && len(u.Lines) > 0 {
			return groupShape{len(u.Lines), u.Card != nil}
		}
		return groupShape{}
	})
	ui.Dynamic(func() {
		v := shape.Get()
		if v.lines == 0 {
			return
		}
		group := ui.Column().Key("usage").Style(style.Gap(8), style.Width(style.Fill), style.Opacity(enabledOpacity(enabled)))
		group.Children(func() {
			for i := range v.lines {
				channelUsageLine(c, usage, i)
			}
		})
		if v.card {
			// Refresh the package tooltip binding without replacing its anchor.
			ui.WatchFunc(usage, func(next, _ *settings.ChannelUsage) {
				if next != nil && next.Card != nil {
					next.Card(c, group)
				}
			}, nil)
		}
	})
}

func channelUsageLine(c *ui.Context, usage func() *settings.ChannelUsage, i int) {
	p := theme.Of(c)
	line := ui.NewMemo(func() settings.UsageLine {
		if u := usage(); u != nil && i < len(u.Lines) {
			return u.Lines[i]
		}
		return settings.UsageLine{}
	})
	type lineShape struct {
		icon         *ui.SVG
		meter, label bool
	}
	ui.DynamicOn(func() lineShape {
		l := line.Get()
		if l.Meter {
			return lineShape{meter: true, label: l.Label != ""}
		}
		if u := usage(); u != nil {
			return lineShape{icon: u.Icon}
		}
		return lineShape{}
	}, func(v lineShape) {
		value := func() string { return line.Get().Value }
		cell := ui.Row().Key(i).Style(style.Gap(7), style.Align(style.Center), style.Width(style.Fill))
		cell.Children(func() {
			if !v.meter {
				if v.icon != nil {
					ui.Icon(v.icon).Style(style.FontSize(16), style.TextColor(p.MutedForeground))
				}
				ui.Text(value).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.SingleLine(true), style.Ellipsis("…"))
				return
			}
			if v.label {
				ui.Text(func() string { return line.Get().Label }).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground), style.SingleLine(true), style.MinWidth(24), style.MaxWidth(style.Percent(38)), style.Ellipsis("…"))
			}
			var progress float64
			bar := ui.Box().Style(style.Grow(1), style.MinWidth(0), style.Height(13))
			ui.Watch(func() float64 { return line.Get().Progress }, func(next, _ float64) {
				progress = next
				bar.Repaint()
			})
			bar.Draw(func(pt *ui.Painter, r ui.Rect) {
				color := p.Success
				if progress <= 10 {
					color = p.Danger
				} else if progress <= 25 {
					color = p.Warning
				}
				// Bound the tick width independently of the card. Each tick represents
				// five percentage points, with only the last active tick clipped.
				const ticks = 20
				step := min(float32(9), (r.W+2)/ticks)
				if step <= 2 {
					return
				}
				width := min(step-2, 6)
				start := r.X + (r.W-((ticks-1)*step+width))/2
				for k := range ticks {
					bar := ui.Rect{X: start + float32(k)*step, Y: r.Y, W: width, H: r.H}
					radius := min(float32(2), width/2)
					pt.Fill(bar, p.MutedForeground.Alpha(.23), radius)
					fill := min(1, max(0, float32(progress)/5-float32(k)))
					if fill > 0 {
						bar.W *= fill
						pt.Fill(bar, color, min(radius, bar.W/2))
					}
				}
			})
			ui.Row().Style(style.MinWidth(53), style.Justify(style.End), style.Shrink(0)).Children(func() {
				ui.Text(value).Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.TextColor(func() style.Color {
					if line.Get().Progress <= 10 {
						return p.Danger
					}
					return p.Foreground
				}), style.SingleLine(true))
			})
		})
	})
}

// channelMenu is edit, the account's sign-in, and delete.
func channelMenu(c *ui.Context, m *Controller, key string, current func() *preview.Channel) {
	kit.MenuButton(c, "provider-menu-"+key, func(b ui.Element) {
		kit.IconLook(c, b, icons.EllipsisVertical, i18n.T(c, "more"), "", 28, false)
	}, func(menu *kit.Menu) {
		ch := current()
		if ch == nil {
			return
		}
		if menu.Item(i18n.T(c, "settings_edit")).Icon(icons.Pencil).Disabled(ch.ConfigurationReadOnly).Chosen() {
			m.provider.edit(m, ch)
			m.updateEditor()
		}
		if m.Live && m.ProviderActions.SyncModels != nil && !ch.ConfigurationReadOnly && (!isAccountAuth(ch.Auth) || ch.SignedIn) {
			if menu.Item(i18n.T(c, "provider_discover")).Icon(icons.Reload).Disabled(ch.DiscoveringModels).Chosen() {
				m.ProviderActions.SyncModels(ch.Node, ch.ID)
			}
		}
		if isAccountAuth(ch.Auth) && (!ch.ConfigurationReadOnly || ch.Source != "") {
			key := "provider_connect"
			if ch.Account != "" || ch.SignedIn || ch.AccountPending {
				key = "provider_reconnect"
			}
			if menu.Item(i18n.T(c, key)).Icon(icons.CircleUser).Chosen() {
				m.signIn(ch.Node, ch.ID)
			}
		}
		menu.Separator()
		if menu.Item(i18n.T(c, "settings_delete")).Icon(icons.Trash).Danger().Chosen() {
			m.removing = key
			m.Refresh()
		}
	}, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd})
}

func channelKey(node, id string) string {
	if node == "" {
		return id
	}
	return node + "/" + id
}

func (m *Controller) channel(key string) *preview.Channel {
	if node, _, qualified := strings.Cut(key, "/"); qualified && m.Live && m.ChannelsByNode != nil {
		return findChannel(m.ChannelsByNode[node], key)
	}
	return findChannel(m.Channels, key)
}

func (m *Controller) providerSettingsChannels() []preview.Channel {
	if m.Live && (m.ChannelsByNode != nil || m.ManagedNode != "") {
		return m.ChannelsByNode[m.ManagedNodeID()]
	}
	return m.Channels
}

func findChannel(channels []preview.Channel, key string) *preview.Channel {
	if key == "" {
		return nil
	}
	for i := range channels {
		if channelKey(channels[i].Node, channels[i].ID) == key {
			return &channels[i]
		}
	}
	return nil
}

// signIn opens the authorization of a channel's account login. The
// preview has no provider: ChatGPT shows a device code, Claude its
// browser page with the pasted callback.
func (m *Controller) signIn(node, id string) {
	if m.Live {
		if m.ProviderActions.SignIn != nil {
			m.ProviderActions.SignIn(node, id)
		}
		return
	}
	key := channelKey(node, id)
	ch := m.channel(key)
	if ch == nil {
		return
	}
	view := &settings.Authorization{Title: ch.Name, Flow: settings.FlowBrowser, URL: "https://claude.ai/oauth/authorize", Callback: true}
	if ch.Method == "chatgpt-login" {
		view = &settings.Authorization{Title: ch.Name, Flow: settings.FlowDevice, Code: "PREV-IEW0", URL: "https://auth.openai.com/codex/device", Expires: "14:52"}
	}
	view.Retry = func() { m.signIn(node, id) }
	m.ShowProviderAuthorization(node, id, view)
}

func (m *Controller) providerHostAvailable(node string) bool {
	if node != "" && m.ProviderActions.Hosts != nil {
		return slices.ContainsFunc(m.ProviderActions.Hosts(), func(host settings.ProviderHost) bool {
			return host.Node == node && host.Connected
		})
	}
	return m.ProviderActions.Available == nil || m.ProviderActions.Available()
}

// enabledOpacity fades disabled rows as the providers list does.
func enabledOpacity(on bool) float32 {
	if on {
		return 1
	}
	return 0.45
}

// draft mirrors control edits into the owning settings draft for this mount.
func draft[T comparable](field *T, changed ...func()) *ui.Signal[T] {
	value := ui.NewSignal(*field)
	ui.Watch(value.Get, func(next, _ T) {
		if next == *field {
			return
		}
		*field = next
		for _, notify := range changed {
			notify()
		}
	})
	return value
}
