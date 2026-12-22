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
	return &viewapi.ConversationOverview{
		BodyKey: inspectorBodyKey(current.Contact, mounted), Title: contactDisplayName(c, current.Contact),
		Icon: meta.Icon, Active: meta.Active, Badge: meta.Badge, Attention: meta.Attention,
		Render: func(c *ui.Context, closePopover func()) {
			ctx := ui.NewMemoFunc(read, nil)
			groups := composer.OverviewGroups(c)
			ui.DynamicOn(func() string { return inspectorBodyKey(ctx.Get().Contact, mounted) }, func(scope string) {
				p.renderInspectorPanel(c, scope, ctx, mounted, closePopover, groups)
			})
		},
	}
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

func inspectorBodyKey(ct ContactView, mounted viewapi.Conversation) string {
	var id protocol.SessionID
	if mounted.SelectedSession != nil {
		id = mounted.SelectedSession()
	}
	return "bot-inspector:" + ct.Node.String() + ":" + ct.Key + ":" + id.String()
}

func (p *controller) renderInspectorPanel(c *ui.Context, scope string, ctx *ui.Memo[SlotContext], mounted viewapi.Conversation, closePopover func(), buildGroups func(func())) {
	type editor struct {
		kind, label string
		editable    bool
	}
	settings := ui.NewMemo(func() editor {
		ct := ctx.Get().Contact
		key, kind := "bot_card_bot_settings", "bot"
		if ct.Kind == "group" {
			key, kind = "bot_card_group_settings", "group"
		}
		return editor{kind, i18n.T(c, key), p.services.OpenRosterEditor != nil && ct.ID != "" && !ct.Builtin}
	})
	edit := func() {
		ct, e := ctx.Peek().Contact, settings.Peek()
		if !e.editable || p.services.OpenRosterEditor == nil {
			return
		}
		if closePopover != nil {
			closePopover()
		}
		p.services.OpenRosterEditor(ct.Node, e.kind, ct.ID)
	}
	type identity struct{ name, description, id, icon string }
	heading := ui.NewMemo(func() identity {
		ct := ctx.Get().Contact
		return identity{contactDisplayName(c, ct), ct.Description, ct.ID, ct.Icon}
	})
	avatars := ui.NewMemoFunc(func() []string {
		return slices.Clone(ctx.Get().Contact.MemberAvatars)
	}, slices.Equal[[]string])
	type metadata struct {
		model      string
		members    int
		permission protocol.Permission
	}
	meta := ui.NewMemo(func() metadata {
		ct := ctx.Get().Contact
		model := ""
		if ct.Kind != "group" {
			model = p.inspectorModel(ct, inspectorSession(ct, mounted))
		}
		return metadata{model, len(ct.Members), p.contactPermission(ct.Key)}
	})
	ui.Column().Key(scope).Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0)).Children(func() {
		scroll := ui.ScrollView().Key("scroll").Style(style.Width(style.Fill), style.Grow(1), style.Basis(0), style.MinHeight(0), style.PaddingX(composer.OverviewInset))
		kit.FadeScrollEdges(scroll)
		scroll.Children(func() {
			ui.Dynamic(func() {
				h, e := heading.Get(), settings.Get()
				header := composer.OverviewBot
				if e.kind == "group" {
					header = composer.OverviewGroup
				}
				composer.OverviewHeader(c, h.name, cmp.Or(h.description, h.name), header, func() {
					ui.Dynamic(func() {
						renderContactAvatar(c, ContactView{Kind: e.kind, ID: h.id, Icon: h.icon, MemberAvatars: avatars.Get()}, 50, kit.BotStill)
					})
				}, func() {
					ui.Dynamic(func() {
						m := meta.Get()
						p.renderInspectorMeta(c, e.kind == "group", m.model, m.members, m.permission)
					})
				}, func() {
					if e.editable {
						kit.IconButton(c, icons.Settings2, e.label, 30, false).Key("settings").Style(style.TextColor(theme.Of(c).MutedForeground)).OnClick(edit)
					}
				})
			})
			p.inspectorGroups(c, ctx, edit, closePopover, buildGroups)
		})
		ui.Dynamic(func() {
			e := settings.Get()
			if !e.editable {
				return
			}
			pal := theme.Of(c)
			settings := e.label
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
		})
	})
}

func (p *controller) inspectorModel(ct ContactView, session *viewapi.Session) string {
	model := ct.ModelName
	if session != nil && session.Config.Model != "" && (model == "" || session.Config.Model != p.roleDetails[ct.Key].Model) {
		model = resolveModelDisplayName(&protocol.Snapshot{Providers: session.Roles.Providers}, &protocol.RoleModel{Provider: session.Config.Provider, Model: session.Config.Model})
	}
	return model
}

func (p *controller) renderInspectorMeta(c *ui.Context, group bool, model string, membersCount int, selected protocol.Permission) {
	pal := theme.Of(c)
	ui.Row().Key("meta").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center), style.TextColor(pal.MutedForeground)).Children(func() {
		if group {
			ui.Icon(icons.Users).Style(style.FontSize(15), style.Shrink(0))
			label := i18n.T(c, "bot_profile_group_members")
			members := ui.Text(label).Key("members").Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			kit.Tooltip(c, members, label)
			kit.Tag(c, strconv.Itoa(membersCount)).Key("count").Style(style.Shrink(0))
		} else {
			ui.Icon(icons.Cpu).Style(style.FontSize(15), style.Shrink(0))
			label := cmp.Or(model, i18n.T(c, "bot_profile_kind_bot"))
			name := ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			kit.Tooltip(c, name, label)
		}
		for _, opt := range permissionOptions {
			if opt.value != selected {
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

func (p *controller) inspectorMembers(c *ui.Context, ctx *ui.Memo[SlotContext], close func()) {
	type member struct {
		MemberView
		lead bool
	}
	members := ui.NewMemoFunc(func() []member {
		ct := ctx.Get().Contact
		team := p.teamDetails[ct.Key]
		rows := make([]member, len(ct.Members))
		for i, m := range ct.Members {
			id, _ := protocol.ParseRoleID(m.ID)
			model := team.MemberModels[id]
			if model == p.roleDetails[m.Key].Model {
				model = p.contactByKey[m.Key].ModelName
			}
			m.Description = cmp.Or(m.Description, model)
			rows[i] = member{m, team.Lead != nil && id == *team.Lead}
		}
		return rows
	}, slices.Equal[[]member])
	inspectorList(c, members, 3, func() {
		kit.SidebarEmptyRow(c, i18n.T(c, "bot_group_members_needed"))
	}, func(m member) {
		pal := theme.Of(c)
		row := kit.InspectorButton(c, m.Name).Key(m.Key)
		row.OnClick(func() {
			sctx := ctx.Peek()
			if close != nil {
				close()
			}
			if sctx.Mention != nil {
				sctx.Mention("role", m.ID)
			}
		})
		row.ContextMenu(func(menu *ui.Menu) {
			sctx := ctx.Peek()
			ct := sctx.Contact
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
		if m.Description != "" {
			kit.Tooltip(c, row, m.Description)
		}
		row.Children(func() {
			kit.BotAvatarMoving(c, cmp.Or(m.Icon, kit.BotAvatarFor(m.ID)), 24, kit.BotIdle)
			ui.Text(m.Name).Style(style.FontSize(kit.RowFont), style.TextColor(pal.Foreground), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
			ui.Row().Key("role").Style(style.Gap(7), style.Align(style.Center), style.Shrink(0)).Children(func() {
				if m.lead {
					ui.Icon(icons.Crown).Style(style.FontSize(15), style.TextColor(pal.Primary))
					ui.Text(i18n.T(c, "bot_card_lead")).Style(style.FontSize(kit.RowFont), style.TextColor(pal.Primary), style.SingleLine(true))
				} else {
					ui.Text(i18n.T(c, "bot_member_role")).Style(style.FontSize(kit.RowFont), style.TextColor(pal.SecondaryInk()), style.SingleLine(true))
				}
			})
		})
	})
}

type inspectorChannel struct {
	ID, Name, Driver, PackageID, TargetRecipient string
	Enabled, online, writable                    bool
}

func (p *controller) inspectorChannels(c *ui.Context, ctx *ui.Memo[SlotContext], connect, close func()) {
	visible := ui.NewMemoFunc(func() []inspectorChannel {
		s := ctx.Get()
		var rows []inspectorChannel
		for _, ch := range p.channels {
			if ch.TargetRecipient == s.Contact.Key {
				rows = append(rows, inspectorChannel{ch.ID, ch.Name, ch.Driver, ch.PackageID, ch.TargetRecipient, ch.Enabled, ch.Enabled && p.channelOnline(ch), s.CanWrite})
			}
		}
		return rows
	}, slices.Equal[[]inspectorChannel])
	writable := ui.NewMemo(func() bool { return ctx.Get().CanWrite })
	inspectorList(c, visible, 2, func() {
		pal := theme.Of(c)
		label := i18n.T(c, "bot_channel_connect")
		button := ui.ButtonBase().Key("connect").Label(label).OnClick(connect).Style(style.Height(34), style.MarginStart(23), style.Gap(7), style.Align(style.Center), style.Justify(style.Start), style.Cursor(style.CursorPointer), style.TextColor(pal.Primary))
		if !writable.Get() {
			button.Disabled(true).Style(style.TextColor(pal.SecondaryInk()))
		}
		button.Children(func() {
			ui.Icon(icons.Plus).Style(style.FontSize(14), style.Shrink(0))
			ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
		})
	}, func(ch inspectorChannel) { p.renderChannelRow(c, ch, close) })
}

func (p *controller) channelOnline(ch bot.ChannelConfig) bool {
	for _, st := range p.channelStatuses {
		if st.ChannelKey == ch.ChannelKey() && st.ConnectionKey == ch.ID && st.Connected {
			return true
		}
	}
	return false
}

func (p *controller) renderChannelRow(c *ui.Context, channel inspectorChannel, closePopover func()) {
	pal := theme.Of(c)
	dlg := &p.channel
	platform, _ := i18n.Lookup(c, "bot_channel_driver_"+channel.Driver)
	platform = cmp.Or(platform, channel.PackageID, channel.Driver)
	title := cmp.Or(strings.TrimSpace(channel.Name), platform)
	// Configuration and revision can change without changing this row.
	withLatest := func(run func(bot.ChannelConfig)) {
		for _, ch := range p.channels {
			if ch.ID == channel.ID && ch.TargetRecipient == channel.TargetRecipient {
				if closePopover != nil {
					closePopover()
				}
				run(ch)
				return
			}
		}
	}
	edit := func() { withLatest(dlg.openEdit) }
	configLabel := i18n.T(c, "bot_contact_configure")
	deleteLabel := i18n.T(c, "bot_contact_delete")
	kit.InspectorStatusRow(c, "bot-ch-more-"+channel.ID, title, configLabel, !channel.writable, edit, func() {
		p.renderChannelMark(c, channel.Driver)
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
			if channel.online {
				tone = pal.Success
			}
			ui.Box().Key("status").Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(tone), style.Shrink(0))
		}
	}, func(m *kit.Menu) {
		if m.Item(configLabel).Chosen() {
			edit()
		}
		m.Separator()
		if m.Item(deleteLabel).Danger().Chosen() {
			withLatest(func(target bot.ChannelConfig) {
				dlg.deleting = &target
				dlg.changed()
			})
		}
	})
}

func (p *controller) renderChannelMark(c *ui.Context, driver string) {
	pal := theme.Of(c)
	brand := map[string]string{"weixin": "wechat"}[driver]
	glyph := icons.Brand(cmp.Or(brand, driver))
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

func (p *controller) renderContactMemorySection(c *ui.Context, ctx *ui.Memo[SlotContext], closePopover func(), open *ui.Signal[bool]) {
	type memory struct {
		ID, Title   string
		UpdatedAtMs int64
	}
	entries := ui.NewMemoFunc(func() []memory {
		ct := ctx.Get().Contact
		data := p.contactMemories
		if data == nil || !data.done || data.failed || data.node != ct.Node || data.target != ct.Key {
			return nil
		}
		items := make([]memory, len(data.entries))
		for i, e := range data.entries {
			items[i] = memory{e.ID, e.Title, e.UpdatedAtMs}
		}
		return items
	}, slices.Equal[[]memory])
	pal := theme.Of(c)
	openMem := func(entry string) func() {
		if p.services.OpenMemory == nil {
			return nil
		}
		return func() {
			ct := ctx.Peek().Contact
			if closePopover != nil {
				closePopover()
			}
			botID := ct.ID
			p.services.OpenMemory(ct.Node, viewapi.MemoryFilter{Bot: &botID, Entry: entry})
		}
	}
	group := kit.SidebarGroup{Key: "memory", Open: open, Title: i18n.T(c, "bot_contact_memory")}
	if run := openMem(""); run != nil {
		group.Actions = func(color style.Color) {
			label := i18n.T(c, "bot_contact_memory_all")
			ui.ButtonBase().Key("all").Label(label).Style(style.Cursor(style.CursorPointer), style.Height(30)).OnClick(run).Children(func() {
				ui.Text(label).Style(style.FontSize(kit.RowFont), style.TextColor(color))
			})
		}
	}
	composer.OverviewExtraSection(c, group, func() {
		ui.For(entries, func(ent memory) string { return ent.ID }, func(ent memory) {
			ui.Dynamic(func() {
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
			})
		})
	})
}
