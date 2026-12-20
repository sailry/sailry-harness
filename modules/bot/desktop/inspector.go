package botdesktop

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

const (
	contactMemoryLimit    = 5
	inspectorChannelOrder = 40
)

func (p *controller) clearContactMemories() {
	if r := p.contactMemories; r != nil {
		r.cancel()
		p.contactMemories = nil
	}
}

func (p *controller) syncContactMemories() {
	contact, ok := p.selectedContact()
	if a := p.windowApp; a != nil && a.Page == shell.ConversationPage {
		if owner := a.PanelTarget(); owner.Kind == PaneKind {
			node, key, _, valid := parseBotPaneID(owner.ID)
			contact, ok = p.contactByKey[key]
			ok = ok && valid && contact.Node == node
		}
	}
	if !ok || contact.Kind != "bot" || p.closed || !p.connected() ||
		p.services.ReadMemories == nil || p.services.Async == nil || p.services.Post == nil {
		p.clearContactMemories()
		return
	}
	if r := p.contactMemories; r != nil && r.node == contact.Node && r.target == contact.Key && r.revision == p.memoryRev {
		return
	}
	p.clearContactMemories()
	ctx, cancel := context.WithCancel(p.ctx)
	r := &contactMemoryRead{
		node:     contact.Node,
		target:   contact.Key,
		revision: p.memoryRev,
		cancel:   cancel,
	}
	p.contactMemories = r
	botID := contact.ID
	services := p.services
	if !services.Async(func() {
		if ctx.Err() != nil {
			return
		}
		rows, err := services.ReadMemories(ctx, r.node, viewapi.MemoryFilter{Bot: &botID, Limit: contactMemoryLimit})
		if ctx.Err() != nil {
			return
		}
		entries := slices.Clone(rows[:min(len(rows), contactMemoryLimit)])
		services.Post(func(*ui.Context) {
			if p.closed || p.contactMemories != r || ctx.Err() != nil {
				return
			}
			r.entries, r.done, r.failed = entries, true, err != nil
			r.cancel()
			p.invalidate()
		})
	}) {
		r.done, r.failed = true, true
		cancel()
	}
}

func (p *controller) showContactProfile(key string) {
	if _, ok := p.contactByKey[key]; !ok {
		return
	}
	p.profileKey = key
	p.publish()
	p.invalidate()
}

func (p *controller) closeContactProfile() {
	if p.profileKey != "" {
		p.profileKey = ""
		p.publish()
		p.invalidate()
	}
}

func (p *controller) renderContactProfile(c *ui.Context) {
	ui.DynamicOn(func() string { p.observe(); return p.profileKey }, func(key string) {
		if key == "" {
			return
		}
		kit.Dialog(c, ui.NewSignal(true), func(panel ui.Element) {
			panel.Key("bot-contact-profile")
			ui.Dynamic(func() {
				p.observe()
				ct, ok := p.contactByKey[key]
				if !ok {
					return
				}
				panel.Label(ct.Name)
				pal := theme.Of(c)
				isGroup := ct.Kind == "group"
				w, h := c.Size().Get().Width, c.Size().Get().Height
				width := min(w-40, float32(400))

				ui.Column().Key("frame").Style(style.Width(width), style.MaxHeight(min(h-64, 560)), style.Shrink(1), style.MinHeight(0), style.Gap(12)).Children(func() {
					ui.Row().Key("head").Style(style.Width(style.Fill), style.Shrink(0), style.Gap(12), style.Align(style.Center), style.Padding(0, 32, 0, 0)).Children(func() {
						renderContactAvatar(c, ct, 44, kit.BotIdle)
						ui.Column().Key("who").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(kit.TitleGap)).Children(func() {
							ui.Text(ct.Name).Key("name").Style(style.FontSize(kit.DialogTitleFont), style.TextColor(pal.PopoverForeground), style.SingleLine(true), style.Ellipsis("…"))
							renderContactKind(c, ct)
						})
					})
					if ct.Description != "" {
						ui.Text(ct.Description).Key("desc").Style(style.FontSize(kit.RowFont), style.LineHeight(1.5), style.TextColor(pal.Foreground.Alpha(0.86)), style.Width(style.Fill), style.MaxLines(4), style.Ellipsis("…"))
					}
					sctx := p.slotContext(ct)
					var stats []ProfileStat
					for _, fn := range p.cfg.profileStats {
						stats = append(stats, fn(c, sctx)...)
					}
					if len(stats) > 0 {
						ui.Row().Key("stats").Style(style.Width(style.Fill), style.Shrink(0), style.Gap(8)).Children(func() {
							for _, st := range stats {
								tone := pal.Foreground
								if st.Attention {
									tone = pal.Warning
								}
								ui.Column().Key(st.Key).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Padding(10, 12), style.Radius(pal.RadiusLg), style.Gap(2), style.Background(pal.Foreground.Alpha(0.04))).Children(func() {
									ui.Text(st.Value).Key("n").Style(style.FontSize(kit.DialogTitleFont), style.TextColor(tone), style.SingleLine(true))
									ui.Text(st.Label).Key("l").Style(style.FontSize(kit.RowFont), style.TextColor(pal.MutedForeground), style.SingleLine(true))
								})
							}
						})
					}
					if isGroup && len(ct.Members) > 0 {
						ui.Column().Key("members").Style(style.Width(style.Fill), style.Shrink(1), style.MinHeight(0), style.Gap(4)).Children(func() {
							ui.Text(i18n.T(c, "bot_contact_members")).Key("h").Style(style.FontSize(kit.RowFont), style.TextColor(pal.HeadingInk()))
							ui.ScrollView().Key("list").Style(style.Width(style.Fill), style.Shrink(1), style.MinHeight(0)).Children(func() {
								ui.Column().Key("rows").Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
									for _, member := range ct.Members {
										mem := member
										row := ui.ButtonBase().Key(mem.Key).Label(mem.Name).Style(style.Width(style.Fill), style.Padding(6, 8), style.Radius(pal.Radius), style.Gap(10), style.Align(style.Center), style.Cursor(style.CursorPointer)).OnClick(func() { p.showContactProfile(mem.Key) })
										row.Style(style.Hover(style.Background(pal.Hover)))
										row.Children(func() {
											kit.BotAvatarMoving(c, cmp.Or(mem.Icon, kit.BotAvatarFor(mem.ID)), 24, kit.BotIdle)
											ui.Column().Key("t").Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(kit.TitleGap)).Children(func() {
												ui.Text(mem.Name).Key("n").Style(style.FontSize(kit.RowFont), style.TextColor(pal.Foreground), style.SingleLine(true), style.Ellipsis("…"))
												if mem.Description != "" {
													ui.Text(mem.Description).Key("d").Style(style.FontSize(kit.RowFont), style.TextColor(pal.SecondaryInk()), style.SingleLine(true), style.Ellipsis("…"))
												}
											})
										})
									}
								})
							})
						})
					}
				})
			})
		}, kit.DialogOptions{Close: p.closeContactProfile})
	})
}

func renderContactKind(c *ui.Context, ct ContactView) {
	muted := theme.Of(c).MutedForeground
	if ct.Kind != "group" {
		ui.Text(i18n.T(c, "bot_profile_kind_bot")).Key("kind").Style(style.FontSize(kit.RowFont), style.TextColor(muted), style.SingleLine(true))
		return
	}
	count := len(ct.Members)
	ui.Row().Key("kind").Style(style.Align(style.Center), style.Gap(6), style.MinWidth(0)).
		Label(i18n.T(c, "bot_profile_kind_group", "count", count)).Children(func() {
		ui.Text(i18n.T(c, "bot_profile_group_members")).Style(style.FontSize(kit.RowFont), style.TextColor(muted), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		kit.Tag(c, strconv.Itoa(count)).Key("count").Style(style.Shrink(0))
	})
}

func (p *controller) contactOverview(c *ui.Context, ct ContactView) *viewapi.ConversationOverview {
	return p.contactOverviewFor(c, p.slotContext(ct), p.conversations[convKey{node: ct.Node, key: ct.Key}])
}

func (p *controller) contactOverviewFor(c *ui.Context, sctx SlotContext, mounted viewapi.Conversation) *viewapi.ConversationOverview {
	// Refresh values from the window projection, keeping pane-specific actions.
	read := func() SlotContext {
		current := p.slotContext(sctx.Contact)
		current.Mention, current.OpenProfile = sctx.Mention, sctx.OpenProfile
		return current
	}
	current := read()
	_, meta := p.overviewContributions(c, current)
	return &viewapi.ConversationOverview{Title: contactDisplayName(c, current.Contact), Icon: meta.Icon, Active: meta.Active, Badge: meta.Badge, Attention: meta.Attention,
		Render: func(c *ui.Context, closePopover func()) {
			groups := map[string]*disclosure{}
			ui.Dynamic(func() {
				latest := read()
				sections, info := p.overviewContributions(c, latest)
				p.renderInspectorPanel(c, latest, mounted, sections, info.EmptyLabel, closePopover, groups)
			})
		}}
}

type disclosure struct {
	open        *ui.Signal[bool]
	initialized bool
}

func (p *controller) overviewContributions(c *ui.Context, sctx SlotContext) ([]InspectorSection, OverviewMeta) {
	var extraSections []InspectorSection
	sectionBadge := 0
	for _, fn := range p.cfg.inspectorSections {
		for _, sec := range fn(c, sctx) {
			extraSections = append(extraSections, sec)
			sectionBadge += sec.Badge
		}
	}
	meta := OverviewMeta{
		Icon:  icons.Users,
		Badge: sectionBadge,
	}
	for _, fn := range p.cfg.overviewMeta {
		if m := fn(c, sctx); m != nil {
			if m.Icon != nil {
				meta.Icon = m.Icon
			}
			meta.Active = meta.Active || m.Active
			if m.Badge > 0 || m.Attention {
				meta.Badge = m.Badge
				meta.Attention = meta.Attention || m.Attention
			}
			if m.EmptyLabel != "" {
				meta.EmptyLabel = m.EmptyLabel
			}
		}
	}
	return extraSections, meta
}

func (p *controller) boundChannelsFor(contactKey string) []bot.ChannelConfig {
	var bound []bot.ChannelConfig
	for _, ch := range p.channels {
		if ch.TargetRecipient == contactKey {
			bound = append(bound, ch)
		}
	}
	return bound
}

// The contact's latest session is not necessarily the one mounted in this
// pane. A draft has no selected session and shows only contact defaults.
func inspectorSession(ct ContactView, mounted viewapi.Conversation) *viewapi.Session {
	if mounted.SelectedSession != nil {
		id := mounted.SelectedSession()
		if id == (protocol.SessionID{}) {
			return nil
		}
		for i := range ct.Sessions {
			if ct.Sessions[i].ID == id {
				return &ct.Sessions[i]
			}
		}
	}
	return nil
}

func (p *controller) renderInspectorPanel(c *ui.Context, sctx SlotContext, mounted viewapi.Conversation, extra []InspectorSection, emptyLabel string, closePopover func(), groups map[string]*disclosure) {
	ct := sctx.Contact
	session := inspectorSession(ct, mounted)
	scope := "bot-inspector:" + ct.Node.String() + ":" + ct.Key
	if session != nil {
		scope += ":" + session.ID.String()
	}
	pal := theme.Of(c)
	group := ct.Kind == "group"
	settingsKey, kind, header := "bot_card_bot_settings", "bot", composer.OverviewBot
	if group {
		settingsKey, kind, header = "bot_card_group_settings", "group", composer.OverviewGroup
	}
	edit := func() {
		if closePopover != nil {
			closePopover()
		}
		p.services.OpenRosterEditor(ct.Node, kind, ct.ID)
	}
	editable := p.services.OpenRosterEditor != nil && ct.ID != "" && !ct.Builtin
	settings := i18n.T(c, settingsKey)
	sections := slices.Clone(extra)
	if group {
		people := InspectorSection{ID: "members", Title: i18n.T(c, "bot_card_tab_members"), Order: 20, Count: len(ct.Members), Render: func(c *ui.Context, close func()) {
			p.renderMembers(c, sctx, pal, close)
		}}
		if editable {
			people.Actions = func(c *ui.Context, _ func()) {
				kit.IconButton(c, icons.Plus, i18n.T(c, "bot_card_manage_members"), 30, false).Key("edit").Style(style.TextColor(pal.MutedForeground)).OnClick(edit)
			}
		}
		sections = append(sections, people)
	}
	if p.cfg.inspectorChannels {
		bound := p.boundChannelsFor(ct.Key)
		dlg := &p.channel
		connect := func() {
			if closePopover != nil {
				closePopover()
			}
			dlg.openNew(ct.Key)
		}
		sections = append(sections, InspectorSection{ID: "channels", Title: i18n.T(c, "bot_channel_add"), Order: inspectorChannelOrder, Count: len(bound), Empty: len(bound) == 0,
			Actions: func(c *ui.Context, _ func()) {
				kit.IconButton(c, icons.Plus, i18n.T(c, "bot_channel_add"), 30, false).Key("add").Style(style.TextColor(pal.MutedForeground)).Disabled(!p.connected()).OnClick(connect)
			},
			Render: func(c *ui.Context, close func()) {
				if len(bound) == 0 {
					label := i18n.T(c, "bot_channel_connect")
					button := ui.ButtonBase().Key("connect").Label(label).OnClick(connect).Style(style.Height(34), style.MarginStart(23), style.Gap(7), style.Align(style.Center), style.Justify(style.Start), style.Cursor(style.CursorPointer), style.TextColor(pal.Primary))
					if !p.connected() {
						button.Disabled(true).Style(style.TextColor(pal.SecondaryInk()))
					}
					button.Children(func() {
						ui.Icon(icons.Plus).Style(style.FontSize(14), style.Shrink(0))
						ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
					})
					return
				}
				kit.InspectorList(c, len(bound), 2, func(c *ui.Context, i int) { p.renderChannelRow(c, bound[i], pal, close) })
			}})
	}
	sections = slices.DeleteFunc(sections, func(sec InspectorSection) bool { return sec.Render == nil || sec.GroupOnly && !group })
	slices.SortStableFunc(sections, func(a, b InspectorSection) int { return cmp.Compare(a.Order, b.Order) })
	firstExtra, _ := slices.BinarySearchFunc(sections, inspectorChannelOrder, func(sec InspectorSection, order int) int {
		return cmp.Compare(sec.Order, order)
	})
	main, extras := sections[:firstExtra], sections[firstExtra:]
	root := ui.Column().Key(scope).Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0))

	section := func(sec InspectorSection, render func(*ui.Context, kit.SidebarGroup, func())) {
		id := scope + ":" + sec.ID
		state := groups[id]
		if state == nil {
			state = &disclosure{open: ui.NewSignal(false)}
			groups[id] = state
		}
		// Apply the initial fold only when the first snapshot arrives.
		if !state.initialized && (!sec.Empty || state.open.Peek()) {
			state.open = ui.NewSignal(state.open.Peek() || sec.Order < inspectorChannelOrder)
			state.initialized = true
		}
		g := kit.SidebarGroup{Key: sec.ID, Title: sec.Title, Count: sec.Count, Open: state.open}
		if sec.Actions != nil {
			g.Actions = func(style.Color) { sec.Actions(c, closePopover) }
		} else if sec.Empty && emptyLabel != "" {
			g.Actions = func(style.Color) {
				ui.Text(emptyLabel).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(pal.SecondaryInk()), style.MinWidth(0), style.Shrink(1))
			}
		}
		render(c, g, func() { sec.Render(c, closePopover) })
	}
	root.Children(func() {
		scroll := ui.ScrollView().Key("scroll").Style(style.Width(style.Fill), style.Grow(1), style.Basis(0), style.MinHeight(0), style.PaddingX(composer.OverviewInset))
		kit.FadeScrollEdges(scroll)
		scroll.Children(func() {
			name := contactDisplayName(c, ct)
			composer.OverviewHeader(c, name, cmp.Or(ct.Description, name), header, func() {
				renderContactAvatar(c, ct, 50, kit.BotStill)
			}, func() {
				p.renderInspectorMeta(c, ct, session)
			}, func() {
				if editable {
					kit.IconButton(c, icons.Settings2, settings, 30, false).Key("settings").Style(style.TextColor(pal.MutedForeground)).OnClick(edit)
				}
			})
			for _, sec := range main {
				section(sec, composer.OverviewSection)
			}
			mem := p.contactMemories
			hasMemory := !group && mem != nil && mem.target == ct.Key && mem.node == ct.Node && mem.done && !mem.failed && len(mem.entries) > 0
			if len(extras) > 0 || hasMemory {
				ui.Column().Key("extras").Style(style.Width(style.Fill), style.MinWidth(0), style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Separator()), style.PaddingY(11)).Children(func() {
					for _, sec := range extras {
						section(sec, composer.OverviewExtraSection)
					}
					if hasMemory {
						p.renderContactMemorySection(c, ct, closePopover)
					}
				})
			}
		})
		if editable {
			size := c.Size()
			height := func() float32 {
				if size.Get().Height < 930 {
					return 54
				}
				return 65
			}
			ui.Box().Key("footer").Style(style.Width(style.Fill), style.Shrink(0), style.PaddingX(composer.OverviewInset)).Children(func() {
				button := ui.ButtonBase().Key("settings").Style(style.Width(style.Fill), style.Height(height), style.Gap(10), style.Align(style.Center), style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Separator())).Label(settings).Style(style.TextColor(pal.MutedForeground), style.Cursor(style.CursorPointer)).OnClick(edit)
				button.Style(style.Hover(style.TextColor(pal.Foreground)), style.FocusVisible(style.TextColor(pal.Foreground)))
				button.Children(func() {
					ui.Icon(icons.Settings2).Style(style.FontSize(16), style.Shrink(0))
					ui.Text(settings).Style(style.Grow(1), style.MinWidth(0), style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"))
					ui.Icon(icons.ChevronRight).Style(style.FontSize(15), style.Shrink(0))
				})
			})
		}
	})
}

func (p *controller) renderInspectorMeta(c *ui.Context, ct ContactView, session *viewapi.Session) {
	pal := theme.Of(c)
	model := ct.ModelName
	if session != nil && session.Config.Model != "" && (model == "" || session.Config.Model != p.roleDetails[ct.Key].Model) {
		model = resolveModelDisplayName(&protocol.Snapshot{Providers: session.Roles.Providers}, &protocol.RoleModel{Provider: session.Config.Provider, Model: session.Config.Model})
	}
	ui.Row().Key("meta").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center), style.TextColor(pal.MutedForeground)).Children(func() {
		if ct.Kind == "group" {
			ui.Icon(icons.Users).Style(style.FontSize(15), style.Shrink(0))
			label := i18n.T(c, "bot_profile_group_members")
			members := ui.Text(label).Key("members").Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			kit.Tooltip(c, members, label)
			kit.Tag(c, strconv.Itoa(len(ct.Members))).Key("count").Style(style.Shrink(0))
		} else {
			ui.Icon(icons.Cpu).Style(style.FontSize(15), style.Shrink(0))
			label := cmp.Or(model, i18n.T(c, "bot_profile_kind_bot"))
			name := ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			kit.Tooltip(c, name, label)
		}
		for _, opt := range permissionOptions {
			if opt.value != p.contactPermission(ct.Key) {
				continue
			}
			ui.Box().Style(style.Width(1), style.Height(13), style.MarginX(5), style.Background(pal.Border), style.Shrink(0))
			ui.Icon(opt.icon).Style(style.FontSize(15), style.Shrink(0))
			label := i18n.T(c, opt.labelKey)
			permission := ui.Text(label).Key("permission").Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			kit.Tooltip(c, permission, label)
			break
		}
	})
}

// Disclosure bodies mount outside the binding that tracks the panel palette.
func (p *controller) renderMembers(c *ui.Context, sctx SlotContext, pal *theme.Palette, close func()) {
	ct := sctx.Contact
	team := p.teamDetails[ct.Key]
	if len(ct.Members) == 0 {
		kit.SidebarEmptyRow(c, i18n.T(c, "bot_group_members_needed"))
		return
	}
	kit.InspectorList(c, len(ct.Members), 3, func(c *ui.Context, i int) {
		m := ct.Members[i]
		row := kit.InspectorButton(c, m.Name).Key(m.Key)
		row.OnClick(func() {
			if close != nil {
				close()
			}
			if sctx.Mention != nil {
				sctx.Mention("role", m.ID)
			}
		})
		row.ContextMenu(func(menu *ui.Menu) {
			if sctx.OpenProfile != nil {
				menu.Item(i18n.T(c, "bot_card_member_profile")).OnClick(func() {
					if close != nil {
						close()
					}
					sctx.OpenProfile(m.Key)
				})
			}
			if !ct.Builtin && ct.ID != "" && p.services.OpenRosterEditor != nil {
				menu.Item(i18n.T(c, "bot_card_group_settings")).OnClick(func() {
					if close != nil {
						close()
					}
					p.services.OpenRosterEditor(ct.Node, "group", ct.ID)
				})
			}
		})
		id, _ := protocol.ParseRoleID(m.ID)
		model := team.MemberModels[id]
		if model == p.roleDetails[m.Key].Model {
			model = p.contactByKey[m.Key].ModelName
		}
		if detail := cmp.Or(m.Description, model); detail != "" {
			kit.Tooltip(c, row, detail)
		}
		row.Children(func() {
			kit.BotAvatarMoving(c, cmp.Or(m.Icon, kit.BotAvatarFor(m.ID)), 24, kit.BotIdle)
			ui.Text(m.Name).Style(style.FontSize(kit.RowFont), style.TextColor(pal.Foreground), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
			ui.Row().Key("role").Style(style.Gap(7), style.Align(style.Center), style.Shrink(0)).Children(func() {
				if team.Lead != nil && id == *team.Lead {
					ui.Icon(icons.Crown).Style(style.FontSize(15), style.TextColor(pal.Primary))
					ui.Text(i18n.T(c, "bot_card_lead")).Style(style.FontSize(kit.RowFont), style.TextColor(pal.Primary), style.SingleLine(true))
				} else {
					ui.Text(i18n.T(c, "bot_member_role")).Style(style.FontSize(kit.RowFont), style.TextColor(pal.SecondaryInk()), style.SingleLine(true))
				}
			})
		})
	})
}

func (p *controller) renderChannelRow(c *ui.Context, channel bot.ChannelConfig, pal *theme.Palette, closePopover func()) {
	dlg := &p.channel
	platform, _ := i18n.Lookup(c, "bot_channel_driver_"+channel.Driver)
	platform = cmp.Or(platform, channel.PackageID, channel.Driver)
	title := cmp.Or(strings.TrimSpace(channel.Name), platform)
	edit := func() {
		if closePopover != nil {
			closePopover()
		}
		dlg.openEdit(channel)
	}
	configLabel := i18n.T(c, "bot_contact_configure")
	deleteLabel := i18n.T(c, "bot_contact_delete")
	kit.InspectorStatusRow(c, "bot-ch-more-"+channel.ID, title, configLabel, !p.connected(), edit, func() {
		p.renderChannelMark(c, channel)
		name := ui.Text(title).Style(style.FontSize(kit.RowFont), style.TextColor(pal.Foreground), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"))
		kit.Tooltip(c, name, title)
	}, func() {
		if !channel.Enabled {
			platform = i18n.T(c, "bot_channel_disabled")
		}
		if platform != title {
			ui.Text(platform).Style(style.FontSize(kit.RowFont), style.TextColor(pal.MutedForeground), style.SingleLine(true), style.MaxWidth(100), style.Ellipsis("…"))
		}
		if channel.Enabled {
			tone := pal.SecondaryInk()
			for _, st := range p.channelStatuses {
				if st.ChannelKey == channel.ChannelKey() && st.ConnectionKey == channel.ID && st.Connected {
					tone = pal.Success
					break
				}
			}
			ui.Box().Key("status").Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(tone), style.Shrink(0))
		}
	}, func(m *kit.Menu) {
		if m.Item(configLabel).Chosen() {
			edit()
		}
		m.Separator()
		if m.Item(deleteLabel).Danger().Chosen() {
			if closePopover != nil {
				closePopover()
			}
			target := channel
			dlg.deleting = &target
			dlg.changed()
		}
	})
}

func (p *controller) renderChannelMark(c *ui.Context, ch bot.ChannelConfig) {
	pal := theme.Of(c)
	brand := map[string]string{"weixin": "wechat"}[ch.Driver]
	glyph := icons.Brand(cmp.Or(brand, ch.Driver))
	if glyph == nil {
		glyph = icons.Network
	}
	ui.Icon(glyph).Key("glyph").Style(style.FontSize(18), style.TextColor(pal.MutedForeground), style.Shrink(0))
}

func (p *controller) deleteChannel(ch bot.ChannelConfig, done func(error)) {
	p.callBotAction("delete_channel", map[string]any{
		"id":                ch.ID,
		"expected_revision": ch.Revision,
	}, func(_ json.RawMessage, err error) {
		if err == nil {
			p.refreshBotState()
		}
		if done != nil {
			done(err)
		}
	})
}

func (p *controller) renderContactMemorySection(c *ui.Context, ct ContactView, closePopover func()) {
	data := p.contactMemories
	if data == nil || !data.done || data.failed || len(data.entries) == 0 {
		return
	}
	pal := theme.Of(c)
	botID := ct.ID
	openMem := func(entry string) func() {
		if p.services.OpenMemory == nil {
			return nil
		}
		return func() {
			if closePopover != nil {
				closePopover()
			}
			p.services.OpenMemory(ct.Node, viewapi.MemoryFilter{Bot: &botID, Entry: entry})
		}
	}
	group := kit.SidebarGroup{Key: "memory", Title: i18n.T(c, "bot_contact_memory")}
	if run := openMem(""); run != nil {
		group.Actions = func(color style.Color) {
			label := i18n.T(c, "bot_contact_memory_all")
			ui.ButtonBase().Key("all").Label(label).Style(style.Cursor(style.CursorPointer), style.Height(30)).OnClick(run).Children(func() {
				ui.Text(label).Style(style.FontSize(kit.RowFont), style.TextColor(color))
			})
		}
	}
	composer.OverviewExtraSection(c, group, func() {
		for _, entry := range data.entries {
			ent := entry
			detail := i18n.T(c, "bot_contact_memory_updated", "when", time.UnixMilli(ent.UpdatedAtMs).Local().Format("2006-01-02 15:04"))
			row := ui.ButtonBase().Key("mem-entry-"+ent.ID).Label(ent.Title).Style(style.Width(style.Fill), style.Padding(6), style.Radius(pal.Radius), style.Cursor(style.CursorPointer))
			if run := openMem(ent.ID); run != nil {
				row.OnClick(run)
			}
			row.Style(style.Hover(style.Background(pal.Hover)))
			row.Children(func() {
				ui.Column().Key("info").Style(style.Width(style.Fill), style.Gap(kit.TitleGap)).Children(func() {
					ui.Text(ent.Title).Key("title").Style(style.FontSize(kit.RowFont), style.TextColor(pal.Foreground), style.MaxLines(2), style.Ellipsis("…"))
					ui.Text(detail).Key("detail").Style(style.FontSize(kit.RowFont), style.TextColor(pal.SecondaryInk()), style.SingleLine(true), style.Ellipsis("…"))
				})
			})
		}
	})
}
