package botdesktop

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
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
	contactMemoryLimit = 5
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
	p.invalidate()
}

func (p *controller) closeContactProfile() {
	if p.profileKey != "" {
		p.profileKey = ""
		p.invalidate()
	}
}

func (p *controller) renderContactProfile(c *ui.Context) {
	if p.profileKey == "" {
		return
	}
	ct, ok := p.contactByKey[p.profileKey]
	if !ok {
		p.profileKey = ""
		return
	}
	pal := theme.Of(c)
	isGroup := ct.Kind == "group"
	w, h := c.Size()
	width := min(w-40, float32(400))
	open := true
	panel := kit.Dialog(c.Key("bot-contact-profile"), &open, func() {
		ui.Column(c.Key("frame")).Width(width).MaxHeight(min(h-64, 560)).Shrink(1).MinHeight(0).Gap(12).Children(func() {
			ui.Row(c.Key("head")).FillWidth().Shrink(0).Gap(12).AlignItems(ui.Center).Padding(0, 32, 0, 0).Children(func() {
				renderContactAvatar(c, ct, 44, kit.BotIdle)
				ui.Column(c.Key("who")).Grow(1).Shrink(1).MinWidth(0).Gap(kit.TitleGap).Children(func() {
					ui.Text(c.Key("name"), ct.Name).FontSize(kit.DialogTitleFont).TextColor(pal.PopoverForeground).SingleLine().Ellipsis("…")
					renderContactKind(c, ct)
				})
			})
			if ct.Description != "" {
				ui.Text(c.Key("desc"), ct.Description).FontSize(kit.RowFont).LineHeight(1.5).TextColor(pal.Foreground.Alpha(0.86)).FillWidth().MaxLines(4).Ellipsis("…")
			}
			sctx := p.slotContext(ct)
			var stats []ProfileStat
			for _, fn := range p.cfg.profileStats {
				stats = append(stats, fn(c, sctx)...)
			}
			if len(stats) > 0 {
				ui.Row(c.Key("stats")).FillWidth().Shrink(0).Gap(8).Children(func() {
					for _, st := range stats {
						tone := pal.Foreground
						if st.Attention {
							tone = pal.Warning
						}
						ui.Column(c.Key(st.Key)).Grow(1).Basis(0).MinWidth(0).Padding(10, 12).Radius(pal.RadiusLg).Gap(2).
							Background(pal.Foreground.Alpha(0.04)).Children(func() {
							ui.Text(c.Key("n"), st.Value).FontSize(kit.DialogTitleFont).TextColor(tone).SingleLine()
							ui.Text(c.Key("l"), st.Label).FontSize(kit.RowFont).TextColor(pal.MutedForeground).SingleLine()
						})
					}
				})
			}
			if isGroup && len(ct.Members) > 0 {
				ui.Column(c.Key("members")).FillWidth().Shrink(1).MinHeight(0).Gap(4).Children(func() {
					ui.Text(c.Key("h"), i18n.T(c, "bot_contact_members")).FontSize(kit.RowFont).TextColor(pal.HeadingInk())
					ui.Scroll(c.Key("list")).FillWidth().Shrink(1).MinHeight(0).Children(func() {
						ui.Column(c.Key("rows")).FillWidth().Gap(2).Children(func() {
							for _, member := range ct.Members {
								mem := member
								row := ui.ButtonBase(c.Key(mem.Key)).Label(mem.Name).FillWidth().Padding(6, 8).Radius(pal.Radius).Gap(10).
									AlignItems(ui.Center).Cursor(ui.CursorPointer).OnClick(func() { p.showContactProfile(mem.Key) })
								if row.Hovered() {
									row.Background(pal.Hover)
								}
								row.Children(func() {
									kit.BotAvatarMoving(c, cmp.Or(mem.Icon, kit.BotAvatarFor(mem.ID)), 24, kit.BotIdle)
									ui.Column(c.Key("t")).Grow(1).Shrink(1).MinWidth(0).Gap(kit.TitleGap).Children(func() {
										ui.Text(c.Key("n"), mem.Name).FontSize(kit.RowFont).TextColor(pal.Foreground).SingleLine().Ellipsis("…")
										if mem.Description != "" {
											ui.Text(c.Key("d"), mem.Description).FontSize(kit.RowFont).TextColor(pal.HeadingInk()).SingleLine().Ellipsis("…")
										}
									})
								})
							}
						})
					})
				})
			}
		})
	}, kit.DialogOptions{Close: p.closeContactProfile})
	panel.Label(ct.Name)
	if !open {
		p.closeContactProfile()
	}
}

func renderContactKind(c *ui.Context, ct ContactView) {
	muted := theme.Of(c).MutedForeground
	if ct.Kind != "group" {
		ui.Text(c.Key("kind"), i18n.T(c, "bot_profile_kind_bot")).FontSize(kit.RowFont).TextColor(muted).SingleLine()
		return
	}
	count := len(ct.Members)
	ui.Row(c.Key("kind")).AlignItems(ui.Center).Gap(6).MinWidth(0).
		Label(i18n.T(c, "bot_profile_kind_group", "count", count)).Children(func() {
		ui.Text(c, i18n.T(c, "bot_profile_group_members")).FontSize(kit.RowFont).TextColor(muted).SingleLine().Shrink(1).MinWidth(0)
		kit.Tag(c.Key("count"), strconv.Itoa(count)).Shrink(0)
	})
}

func (p *controller) contactOverview(c *ui.Context, ct ContactView) *viewapi.ConversationOverview {
	return p.contactOverviewFor(c, p.slotContext(ct), p.conversations[convKey{node: ct.Node, key: ct.Key}])
}

func (p *controller) contactOverviewFor(c *ui.Context, sctx SlotContext, mounted viewapi.Conversation) *viewapi.ConversationOverview {
	ct := sctx.Contact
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
	return &viewapi.ConversationOverview{
		Title:     contactDisplayName(c, ct),
		Icon:      meta.Icon,
		Active:    meta.Active,
		Badge:     meta.Badge,
		Attention: meta.Attention,
		Render: func(c *ui.Context, closePopover func()) {
			p.renderInspectorPanel(c, sctx, mounted, extraSections, meta.EmptyLabel, closePopover)
		},
	}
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

func inspectorHeading(c *ui.Context, key string) ui.Element {
	return ui.Text(c.Key("heading"), i18n.T(c, key)).FontSize(kit.RowFont).TextColor(theme.Of(c).Foreground)
}

func (p *controller) renderInspectorPanel(c *ui.Context, sctx SlotContext, mounted viewapi.Conversation, extra []InspectorSection, emptyLabel string, closePopover func()) {
	ct := sctx.Contact
	session := inspectorSession(ct, mounted)
	c = c.Key("bot-inspector").Key(ct.Node.String()).Key(ct.Key)
	if session != nil {
		c = c.Key(session.ID.String())
	}
	pal := theme.Of(c)
	group := ct.Kind == "group"
	settingsKey, kind := "bot_card_bot_settings", "bot"
	if group {
		settingsKey, kind = "bot_card_group_settings", "group"
	}
	edit := func() {
		if closePopover != nil {
			closePopover()
		}
		p.services.OpenRosterEditor(ct.Node, kind, ct.ID)
	}
	editable := p.services.OpenRosterEditor != nil && ct.ID != "" && !ct.Builtin
	sections := slices.Clone(extra)
	if group {
		people := InspectorSection{ID: "members", Title: i18n.T(c, "bot_card_tab_members"), Order: 20, Count: len(ct.Members), Render: func(c *ui.Context, close func()) {
			p.renderMembers(c, sctx, close)
		}}
		if editable {
			people.Actions = func(c *ui.Context, _ func()) {
				kit.IconButton(c.Key("edit"), icons.Plus, i18n.T(c, settingsKey), 24, false).TextColor(pal.MutedForeground).OnClick(edit)
			}
		}
		sections = append(sections, people)
	}
	if p.cfg.inspectorChannels {
		bound := p.boundChannelsFor(ct.Key)
		sections = append(sections, InspectorSection{ID: "channels", Title: i18n.T(c, "bot_channel_add"), Order: 40, Count: len(bound),
			Actions: func(c *ui.Context, close func()) {
				dlg := channelDialogOf(c)
				kit.IconButton(c.Key("add"), icons.Plus, i18n.T(c, "bot_channel_add"), 24, false).TextColor(pal.MutedForeground).Disabled(!p.connected()).OnClick(func() {
					if close != nil {
						close()
					}
					dlg.openNew(ct.Key)
				})
			},
			Render: func(c *ui.Context, close func()) {
				if len(bound) == 0 {
					kit.SidebarEmptyRow(c, i18n.T(c, "bot_channel_empty"))
					return
				}
				kit.InspectorList(c, len(bound), 2, func(c *ui.Context, i int) { p.renderChannelRow(c, bound[i], close) })
			}})
	}
	slices.SortStableFunc(sections, func(a, b InspectorSection) int { return cmp.Compare(a.Order, b.Order) })
	kit.InspectorScroll(c).Children(func() {
		ui.Column(c.Key("sections")).FillWidth().MinWidth(0).Gap(8).Children(func() {
			ui.Row(c.Key("head")).FillWidth().Padding(2, 6, 6, 6).Gap(12).AlignItems(ui.Center).Children(func() {
				renderContactAvatar(c, ct, 40, kit.BotIdle)
				ui.Column(c.Key("identity")).Grow(1).Shrink(1).MinWidth(0).Gap(kit.TitleGap).Children(func() {
					name := contactDisplayName(c, ct)
					title := ui.Text(c.Key("name"), name).FontSize(15).TextColor(pal.Foreground).FillWidth().SingleLine().Ellipsis("…")
					kit.Tooltip(c, title, cmp.Or(ct.Description, name))
					p.renderInspectorMeta(c, ct, session)
				})
				if editable {
					kit.IconButton(c.Key("settings"), icons.Settings2, i18n.T(c, settingsKey), 28, false).TextColor(pal.MutedForeground).OnClick(edit)
				}
			})
			for _, sec := range sections {
				if sec.Render == nil || sec.GroupOnly && !group {
					continue
				}
				sc := c.Key("section-" + sec.ID)
				kit.InspectorDivider(sc, sec.ID)
				g := kit.SidebarGroup{Key: sec.ID, Title: sec.Title, Count: sec.Count}
				if sec.Actions != nil {
					g.Actions = func(ui.Color) { sec.Actions(sc, closePopover) }
				}
				g.Draw(sc, func() {
					kit.SidebarTree(sc, func() {
						if sec.Empty && sec.Actions == nil && emptyLabel != "" {
							kit.SidebarEmptyRow(sc, emptyLabel)
							return
						}
						sec.Render(sc, closePopover)
					})
				})
			}
			if mem := p.contactMemories; !group && mem != nil && mem.target == ct.Key && mem.node == ct.Node {
				p.renderContactMemorySection(c, ct, closePopover)
			}
		})
	})
}

func (p *controller) renderInspectorMeta(c *ui.Context, ct ContactView, session *viewapi.Session) {
	pal := theme.Of(c)
	model := ct.ModelName
	if session != nil && session.Config.Model != "" && (model == "" || session.Config.Model != p.roleDetails[ct.Key].Model) {
		model = resolveModelDisplayName(&protocol.Snapshot{Providers: session.Roles.Providers}, &protocol.RoleModel{Provider: session.Config.Provider, Model: session.Config.Model})
	}
	ui.Row(c.Key("meta")).FillWidth().Gap(6).AlignItems(ui.Center).TextColor(pal.MutedForeground).Children(func() {
		if ct.Kind == "group" {
			renderContactKind(c, ct)
		} else {
			label := cmp.Or(model, i18n.T(c, "bot_profile_kind_bot"))
			name := ui.Text(c, label).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
			kit.Tooltip(c, name, label)
		}
		for _, opt := range permissionOptions {
			if opt.value != p.contactPermission(ct.Key) {
				continue
			}
			ui.Box(c).Width(1).Height(12).MarginX(2).Background(pal.Border)
			ui.Icon(c, opt.icon).FontSize(14)
			ui.Text(c, i18n.T(c, opt.labelKey)).FontSize(kit.RowFont).SingleLine()
			break
		}
	})
}

func (p *controller) renderMembers(c *ui.Context, sctx SlotContext, close func()) {
	ct := sctx.Contact
	pal := theme.Of(c)
	team := p.teamDetails[ct.Key]
	if len(ct.Members) == 0 {
		kit.SidebarEmptyRow(c, i18n.T(c, "bot_group_members_needed"))
		return
	}
	kit.InspectorList(c, len(ct.Members), 3, func(c *ui.Context, i int) {
		m := ct.Members[i]
		row := ui.ButtonBase(c.Key(m.Key)).Label(m.Name).FillWidth().Height(34).PaddingX(8).Radius(pal.Radius).Gap(10).AlignItems(ui.Center).Cursor(ui.CursorPointer)
		row.OnClick(func() {
			if close != nil {
				close()
			}
			if sctx.Mention != nil {
				sctx.Mention("role", m.ID)
			}
		})
		if row.Hovered() {
			row.Background(pal.Hover)
		}
		id, _ := protocol.ParseRoleID(m.ID)
		model := team.MemberModels[id]
		if model == p.roleDetails[m.Key].Model {
			model = p.contactByKey[m.Key].ModelName
		}
		if detail := cmp.Or(m.Description, model); detail != "" {
			kit.Tooltip(c, row, detail)
		}
		row.Children(func() {
			kit.BotAvatarMoving(c, cmp.Or(m.Icon, kit.BotAvatarFor(m.ID)), 22, kit.BotIdle)
			ui.Text(c, m.Name).FontSize(kit.RowFont).TextColor(pal.Foreground).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
			if team.Lead != nil && id == *team.Lead {
				ui.Icon(c, icons.Crown).FontSize(14).TextColor(pal.Primary)
				ui.Text(c, i18n.T(c, "bot_card_lead")).FontSize(kit.RowFont).TextColor(pal.Primary).SingleLine()
			} else {
				ui.Text(c, i18n.T(c, "bot_member_role")).FontSize(kit.RowFont).TextColor(pal.SecondaryInk()).SingleLine()
			}
		})
	})
}

func (p *controller) renderChannelRow(c *ui.Context, channel bot.ChannelConfig, closePopover func()) {
	pal := theme.Of(c)
	dlg := channelDialogOf(c)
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
	kit.InspectorActionRow(c, "bot-ch-more-"+channel.ID, title, configLabel, !p.connected(), edit, func() {
		p.renderChannelMark(c, channel)
		name := ui.Text(c, title).FontSize(kit.RowFont).TextColor(pal.Foreground).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
		kit.Tooltip(c, name, title)
		if !channel.Enabled {
			platform = i18n.T(c, "bot_channel_disabled")
		}
		if platform != title {
			ui.Text(c, platform).FontSize(kit.RowFont).TextColor(pal.MutedForeground).SingleLine().MaxWidth(100).Ellipsis("…")
		}
		if channel.Enabled {
			tone := pal.SecondaryInk()
			for _, st := range p.channelStatuses {
				if st.ChannelKey == channel.ChannelKey() && st.ConnectionKey == channel.ID && st.Connected {
					tone = pal.Success
					break
				}
			}
			ui.Box(c.Key("status")).Size(6, 6).Radius(3).Background(tone).Shrink(0)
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
	ui.Icon(c.Key("glyph"), glyph).FontSize(18).TextColor(pal.MutedForeground).Shrink(0)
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
	kit.InspectorDivider(c, "memory")
	kit.InspectorRows(c, "memory-section").Children(func() {
		kit.InspectorHeading(c).Children(func() {
			inspectorHeading(c, "bot_contact_memory").Grow(1)
			if run := openMem(""); run != nil {
				btn := ui.ButtonBase(c.Key("all")).Label(i18n.T(c, "bot_contact_memory_all")).Cursor(ui.CursorPointer).OnClick(run)
				btn.Children(func() {
					ui.Text(c.Key("lbl"), i18n.T(c, "bot_contact_memory_all")).FontSize(kit.RowFont).TextColor(pal.MutedForeground)
				})
			}
		})
		for _, entry := range data.entries {
			ent := entry
			detail := i18n.T(c, "bot_contact_memory_updated", "when", time.UnixMilli(ent.UpdatedAtMs).Local().Format("2006-01-02 15:04"))
			row := ui.ButtonBase(c.Key("mem-entry-" + ent.ID)).Label(ent.Title).FillWidth().Padding(6).Radius(pal.Radius).
				Cursor(ui.CursorPointer)
			if run := openMem(ent.ID); run != nil {
				row.OnClick(run)
			}
			if row.Hovered() {
				row.Background(pal.Hover)
			}
			row.Children(func() {
				ui.Column(c.Key("info")).FillWidth().Gap(kit.TitleGap).Children(func() {
					ui.Text(c.Key("title"), ent.Title).FontSize(kit.RowFont).TextColor(pal.Foreground).MaxLines(2).Ellipsis("…")
					ui.Text(c.Key("detail"), detail).FontSize(kit.RowFont).TextColor(pal.MutedForeground).SingleLine().Ellipsis("…")
				})
			})
		}
	})
}
