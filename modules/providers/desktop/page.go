//go:build !mygo1

package desktop

import (
	"fmt"
	"slices"
	"strings"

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
			if m.available() {
				catalog(c, m)
			}
		},
		Render: func(c *ui.Context, s *settings.State) { For(s).render(c) },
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
	if !m.available() {
		kit.Result(c, kit.ResultProps{Icon: icons.Device, Title: i18n.T(c, "unavailable"), Card: true})
		return
	}
	channels := m.providerSettingsChannels()
	body := ui.Column(c.Key("channels")).FillWidth().Gap(14)
	width := kit.CatalogWidth(c, body)
	body.Children(func() {
		var shown []int
		for i := range channels {
			ch := &channels[i]
			if (m.family == "" || ch.Brand == m.family) && matches(ch, m.query) {
				shown = append(shown, i)
			}
		}
		title := i18n.T(c, "provider_channels")
		ui.Row(c.Key("toolbar")).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).Gap(6).AlignItems(ui.Center).Label(fmt.Sprintf("%s %d", title, len(shown))).Children(func() {
				ui.Text(c, title).FontSize(kit.RowFont)
				kit.Tag(c, fmt.Sprint(len(shown)))
			})
			search := i18n.T(c, "provider_list_search")
			ui.SearchField(c.Key("search"), &m.query).Width(210).Placeholder(search).Label(search)
			families(c, m)
			add := settings.IconButton(c, "add", icons.Plus, i18n.T(c, "settings_add"), true, false)
			kit.Tooltip(c, add, i18n.T(c, "provider_add_title"))
			add.OnClick(func() {
				if requireProviderCatalog(c, m, m.ManagedNodeID()) {
					m.provider.add(m)
				}
			})
		})
		if len(shown) == 0 {
			kit.Result(c, kit.ResultProps{Icon: icons.Cpu, Title: i18n.T(c, "provider_empty_live"), Card: true})
			return
		}
		kit.CatalogGrid(c, width, func() {
			slots := newChannelSlots(c)
			for _, i := range shown {
				slots.channelRow(c, m, &channels[i])
			}
			slots.align()
		})
	})
	providerEditorDialog(c, m)
	m.LoginDialog(c)
	if ch := findChannel(channels, m.removing); ch != nil {
		open := true
		name := settings.ProviderHostLabel(c, m.Model, ch.Node, ch.Name)
		if settings.Confirm(c, "delete", &open, i18n.T(c, "provider_delete_title"), name+"\n"+i18n.T(c, "provider_remove_effect"), i18n.T(c, "settings_delete")) {
			if m.Live && m.ProviderActions.Remove != nil {
				m.ProviderActions.Remove(ch.Node, ch.ID, ch.Revision)
			} else {
				key := channelKey(ch.Node, ch.ID)
				m.Channels = slices.DeleteFunc(m.Channels, func(x preview.Channel) bool { return channelKey(x.Node, x.ID) == key })
			}
		}
		if !open {
			m.removing = ""
		}
	}
}

// catalog shows the models.dev catalog's state and update action.
func catalog(c *ui.Context, m *Controller) {
	p := theme.Of(c)
	t := func(key string) string { return i18n.T(c, key) }
	ui.Row(c.Key("catalog")).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
		key := "provider_catalog_never"
		if m.Catalog.Updated {
			key = "provider_catalog_updated"
		} else if m.Catalog.Bundled {
			key = "provider_catalog_bundled"
		}

		ui.Text(c, t("provider_catalog")).FontSize(kit.RowFont).TextColor(p.MutedForeground)
		if m.Catalog.Updated {
			kit.StatusDot(c, kit.Positive, t(key))
		} else if m.Catalog.Bundled {
			ui.Text(c, t(key)).FontSize(kit.RowFont)
		}
		last := m.Catalog.Last
		if last == "" {
			last = t("provider_catalog_never")
		}
		kit.Tooltip(c, ui.Text(c, last).FontSize(kit.RowFont).TextColor(p.MutedForeground), t("provider_catalog_last_update"))
		if m.Busy[settings.BusyCatalog] {
			kit.BusyAction(c.Key("update"), t("provider_catalog_update"))
			return
		}
		kit.Action(c.Key("update"), icons.Reload, t("provider_catalog_update"), false).OnClick(func() {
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
func families(c *ui.Context, m *Controller) {
	title := i18n.T(c, "provider_type")
	options := []kit.SelectOption{{Label: i18n.T(c, "provider_all"), Image: icons.Settings2}}
	for _, f := range m.families(c) {
		options = append(options, kit.SelectOption{Value: f.id, Label: f.name, Image: icons.BrandColor(f.id)})
	}
	kit.SelectField(c.Key("families"), "setting-"+title, &m.family, kit.SelectProps{Label: title, Options: options})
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

// CatalogGrid stretches only within a row. Collect the middle slots for this
// grid build so even an empty card reserves the tallest visible usage group.
type channelSlots struct {
	items                []ui.Element
	header, line, height float32
}

func newChannelSlots(c *ui.Context) channelSlots {
	_, title := c.MeasureText(0, ui.Span{Text: "M", Size: 16})
	_, line := c.MeasureText(0, ui.Span{Text: "M", Size: kit.RowFont})
	return channelSlots{header: title + 4 + line, line: max(16, line)}
}

func (slots *channelSlots) align() {
	for _, slot := range slots.items {
		slot.MinHeight(max(slots.line, slots.height))
	}
}

func channelRow(c *ui.Context, m *Controller, ch *preview.Channel) {
	slots := newChannelSlots(c)
	slots.channelRow(c, m, ch)
	slots.align()
}

// The channel summary and its menu open the same editor.
func (slots *channelSlots) channelRow(c *ui.Context, m *Controller, ch *preview.Channel) {
	p := theme.Of(c)
	key := channelKey(ch.Node, ch.ID)
	card := kit.SettingsCard(c, ui.Column(c.Key(key)).Padding(16).Gap(14))
	if m.revealed == key {
		card.Border(1, p.Primary.Alpha(.55))
	}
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

	card.Children(func() {
		ui.Row(c.Key("row")).MinHeight(slots.header).Gap(10).AlignItems(ui.Center).Children(func() {
			access := protocolName(c, ch.API)
			if ch.Managed {
				access = i18n.T(c, "provider_managed")
			} else if ch.Auth == preview.AuthOAuth {
				access = "OAuth"
			}
			var b ui.Element
			if ch.Managed || ch.ConfigurationReadOnly {
				b = ui.Row(c.Key("details"))
			} else {
				b = ui.ButtonBase(c.Key("details")).Label(ch.Name).Cursor(ui.CursorPointer).OnClick(func() { m.provider.edit(m, ch) })
			}
			b.Grow(1).Shrink(1).MinWidth(0).Gap(10).Justify(ui.Start).AlignItems(ui.Center).Opacity(enabledOpacity(ch.Enabled))
			b.Children(func() {
				channelTile(c, ch, 32)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, ch.Name).FontSize(16).SingleLine().Ellipsis("…")
					if access != "" {
						ui.Text(c, access).FontSize(kit.RowFont).TextColor(p.MutedForeground).SingleLine().Ellipsis("…")
					}
				})
			})
			if !ch.Managed {
				if ui.Switch(c.Key("enabled"), &ch.Enabled).Label(i18n.T(c, "provider_enabled")+" "+ch.Name).Disabled(ch.ConfigurationReadOnly).Changed() && m.Live && m.ProviderActions.Enable != nil {
					m.ProviderActions.Enable(ch.Node, ch.ID, ch.Revision, ch.Enabled)
				}
				channelMenu(c, m, ch)
			}
		})
		slot := ui.Column(c.Key("quota-slot")).Gap(14).FillWidth()
		var height float32
		slot.Children(func() {
			if usage != nil && len(usage.Lines) > 0 {
				channelUsage(c, ch, usage)
				height = slots.line + float32(len(usage.Lines)-1)*(slots.line+8)
			}
			status := ProviderStatus(ch)
			retry := m.Live && m.ProviderActions.SyncModels != nil && !ch.ConfigurationReadOnly && isAccountAuth(ch.Auth) && ch.SignedIn && (len(ch.Models) == 0 || ch.ModelError != "")
			if !ch.DiscoveringModels && status == "" && !retry {
				return
			}
			if height > 0 {
				height += 14
			}
			ui.Row(c.Key("attention")).Children(func() {
				if ch.DiscoveringModels {
					height += slots.line
					ui.Row(c.Key("discovering")).Shrink(0).PaddingX(8).Gap(6).AlignItems(ui.Center).Children(func() {
						kit.BusySized(c, 12)
						ui.Text(c, i18n.T(c, "provider_discovering_models")).FontSize(kit.RowFont).SingleLine().TextColor(p.MutedForeground)
					})
				} else if status != "" {
					height += slots.line
					ui.Row(c.Key("status")).Shrink(0).PaddingX(8).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(6, 6).Radius(3).Background(p.Warning)
						ui.Text(c, i18n.T(c, status)).FontSize(kit.RowFont).TextColor(p.MutedForeground)
					})
				} else {
					height += 32 // SecondaryLook button height.
					label := i18n.T(c, "provider_discover")
					if ch.ModelError != "" {
						label = i18n.T(c, "provider_retry_models")
					}
					retryBtn := kit.SecondaryLook(c, ui.ButtonBase(c.Key("retry-models")).Label(label)).Gap(5).Shrink(0).
						Children(func() {
							ui.Icon(c.Key("ico"), icons.Reload).FontSize(12).Shrink(0).PassThrough()
							ui.Text(c.Key("lbl"), label).FontSize(kit.RowFont).SingleLine()
						}).OnClick(func() {
						m.ProviderActions.SyncModels(ch.Node, ch.ID)
					})
					if ch.ModelError != "" {
						kit.Tooltip(c, retryBtn, ch.ModelError)
					}
				}
			})
		})
		slots.height = max(slots.height, height)
		slots.items = append(slots.items, slot)
		ui.Box(c).Grow(1).Justify(ui.End).Children(func() { ui.Box(c).FillWidth().Height(1).Background(p.Separator()) })
		count := i18n.T(c, "provider_model_count", "count", len(ch.Models))
		ui.Row(c.Key("models")).Label(ch.Name + " " + count).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Icon(c, icons.Cpu).FontSize(16).TextColor(p.MutedForeground)
			ui.Text(c, count).FontSize(kit.RowFont).SingleLine().Shrink(0)
			ui.Spacer(c)
			if ch.Default >= 0 && ch.Default < len(ch.Models) {
				model := ch.Models[ch.Default]
				name := model.Name
				if name == "" {
					name = model.ID
				}
				kit.Tooltip(c, ui.Text(c, name).FontSize(kit.RowFont).MinWidth(0).Shrink(1).SingleLine().Ellipsis("…").TextColor(p.MutedForeground), i18n.T(c, "provider_default")+" "+name)
			}
		})
	})
}

// Keep custom billing windows and credit-only providers in their own units.
func channelUsage(c *ui.Context, ch *preview.Channel, usage *settings.ChannelUsage) {
	p := theme.Of(c)
	group := ui.Column(c.Key("usage")).Gap(8).FillWidth().Opacity(enabledOpacity(ch.Enabled))
	group.Children(func() {
		for i, l := range usage.Lines {
			cell := ui.Row(c.Key(i)).Gap(7).AlignItems(ui.Center).FillWidth()
			cell.Children(func() {
				if !l.Meter {
					if usage.Icon != nil {
						ui.Icon(c, usage.Icon).FontSize(16).TextColor(p.MutedForeground)
					}
					ui.Text(c, l.Value).FontSize(kit.RowFont).FontFeatures("tnum").SingleLine().Ellipsis("…")
					return
				}
				if l.Label != "" {
					ui.Text(c, l.Label).FontSize(kit.RowFont).TextColor(p.MutedForeground).SingleLine().MinWidth(24).MaxWidthPercent(38).Ellipsis("…")
				}
				color, ink := p.Success, p.Foreground
				if l.Progress <= 10 {
					color, ink = p.Danger, p.Danger
				} else if l.Progress <= 25 {
					color = p.Warning
				}
				ui.Box(c).Grow(1).MinWidth(0).Height(13).Draw(func(pt *ui.Painter, r ui.Rect) {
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
						fill := min(1, max(0, float32(l.Progress)/5-float32(k)))
						if fill > 0 {
							bar.W *= fill
							pt.Fill(bar, color, min(radius, bar.W/2))
						}
					}
				})
				ui.Row(c).MinWidth(53).Justify(ui.End).Shrink(0).Children(func() {
					ui.Text(c, l.Value).FontSize(kit.RowFont).FontFeatures("tnum").TextColor(ink).SingleLine()
				})
			})
		}
	})
	if usage.Card != nil {
		usage.Card(c, group)
	}
}

// channelMenu is edit, the account's sign-in, and delete.
func channelMenu(c *ui.Context, m *Controller, ch *preview.Channel) {
	key := channelKey(ch.Node, ch.ID)
	kit.MenuButton(c.Key("menu"), "provider-menu-"+key, func(b ui.Element) {
		kit.IconLook(c, b, icons.EllipsisVertical, i18n.T(c, "more"), "", 28, false)
	}, func(menu *kit.Menu) {
		if menu.Item(i18n.T(c, "settings_edit")).Icon(icons.Pencil).Disabled(ch.ConfigurationReadOnly).Chosen() {
			m.provider.edit(m, ch)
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
		}
	}, kit.MenuOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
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
