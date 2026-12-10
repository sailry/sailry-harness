package botdesktop

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

const (
	contactMemoryLimit = 5
	membersTabOrder    = 20
	cardPadX           = 16
	cardAvatarSize     = 30
	cardAvatarGap      = 10
	cardBodyInsetX     = 8
)

func (p *controller) clearContactMemories() {
	if r := p.contactMemories; r != nil {
		r.cancel()
		p.contactMemories = nil
	}
}

func (p *controller) syncContactMemories() {
	contact, ok := p.selectedContact()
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
					kind := i18n.T(c, "bot_profile_kind_bot")
					if isGroup {
						kind = i18n.T(c, "bot_profile_kind_group", "count", len(ct.Members))
					}
					ui.Text(c.Key("kind"), kind).FontSize(kit.RowFont).TextColor(pal.MutedForeground).SingleLine()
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
											ui.Text(c.Key("d"), mem.Description).FontSize(kit.CaptionFont).TextColor(pal.HeadingInk()).SingleLine().Ellipsis("…")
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

func (p *controller) contactOverview(c *ui.Context, ct ContactView) *viewapi.ConversationOverview {
	sctx := p.slotContext(ct)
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
			p.renderInspectorCard(c, ct, extraSections, meta.EmptyLabel, closePopover)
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

type cardTabState struct {
	tab int
}

func (p *controller) renderInspectorCard(c *ui.Context, ct ContactView, extra []InspectorSection, emptyLabel string, closePopover func()) {
	pal := theme.Of(c)
	dlg := channelDialogOf(c)
	isGroup := ct.Kind == "group"
	closeThen := func(run func()) func() {
		return func() {
			if closePopover != nil {
				closePopover()
			}
			run()
		}
	}

	root := ui.Column(c.Key("bot-inspector-" + ct.Key)).FillWidth().MinHeight(0)
	st := ui.Local(root, "tab", func() cardTabState { return cardTabState{} })

	root.Children(func() {
		// Header: avatar centered beside name + model + single-line description, with vertical "..." menu.
		ui.Row(c.Key("head")).FillWidth().Shrink(0).Padding(14, 12, 10, cardPadX).Gap(cardAvatarGap).AlignItems(ui.Center).Children(func() {
			renderContactAvatar(c, ct, cardAvatarSize, kit.BotIdle)
			ui.Column(c.Key("info")).Grow(1).MinWidth(0).Gap(kit.TitleGap).Children(func() {
				ui.Row(c.Key("title-row")).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c.Key("name"), contactDisplayName(c, ct)).FontSize(kit.RowFont).TextColor(pal.Foreground).
						SingleLine().Ellipsis("…").Shrink(0)
					if ct.ModelName != "" {
						ui.Text(c.Key("model"), ct.ModelName).FontSize(kit.RowFont).TextColor(pal.Description()).
							SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
					}
				})
				if ct.Description != "" {
					desc := ui.Text(c.Key("desc"), ct.Description).FontSize(kit.RowFont).TextColor(pal.Description()).
						SingleLine().Ellipsis("…").FillWidth()
					kit.Tooltip(c, desc, ct.Description)
				}
			})
			menuID := "bot-card-menu-" + ct.Key
			moreTip := i18n.T(c, "more")
			addChannelLabel := i18n.T(c, "bot_channel_add")
			settingsLabel := i18n.T(c, "bot_card_bot_settings")
			editKind := "bot"
			if isGroup {
				settingsLabel = i18n.T(c, "bot_card_group_settings")
				editKind = "group"
			}
			kit.MenuButton(c.Key("actions"), menuID, func(b ui.Element) {
				open := kit.MenuOpen(c, menuID)
				kit.IconLook(c, b, icons.EllipsisVertical, moreTip, "", 28, open)
				b.TextColor(pal.HeadingInk())
			}, func(m *kit.Menu) {
				if m.Item(addChannelLabel).Icon(icons.Network).Disabled(!p.connected()).Chosen() {
					closeThen(func() { dlg.openNew(ct.Key) })()
				}
				if !ct.Builtin && ct.ID != "" && p.services.OpenRosterEditor != nil {
					if m.Item(settingsLabel).Icon(icons.Settings2).Chosen() {
						closeThen(func() { p.services.OpenRosterEditor(ct.Node, editKind, ct.ID) })()
					}
				}
			})
		})

		if isGroup {
			p.renderGroupInspectorBody(c, ct, extra, st, closePopover)
		} else {
			p.renderBotInspectorBody(c, ct, extra, emptyLabel, closePopover)
		}
	})
}

type groupTab struct {
	id     string
	title  string
	order  int
	render func(c *ui.Context, closePopover func())
}

func (p *controller) renderGroupInspectorBody(c *ui.Context, ct ContactView, extra []InspectorSection, st *cardTabState, closePopover func()) {
	tabs := []groupTab{
		{
			id:    "members",
			title: i18n.T(c, "bot_card_tab_members"),
			order: membersTabOrder,
			render: func(c *ui.Context, closePopover func()) {
				p.renderGroupMembersAndChannels(c, ct, closePopover)
			},
		},
	}
	for _, sec := range extra {
		if !sec.Tab || sec.Render == nil {
			continue
		}
		s := sec
		tabs = append(tabs, groupTab{
			id:     s.ID,
			title:  s.Title,
			order:  s.Order,
			render: s.Render,
		})
	}
	slices.SortStableFunc(tabs, func(a, b groupTab) int {
		return cmp.Compare(a.order, b.order)
	})

	if st.tab < 0 || st.tab >= len(tabs) {
		st.tab = 0
	}
	if len(tabs) > 1 {
		labels := make([]string, len(tabs))
		for i, t := range tabs {
			labels[i] = t.title
		}
		ui.Row(c.Key("tabs")).FillWidth().Shrink(0).Padding(0, cardPadX, 6, cardPadX).Children(func() {
			kit.Segmented(c.Key("seg"), "bot-card-tabs-"+ct.Key, &st.tab, labels, kit.SegmentedProps{Block: true}).FillWidth()
		})
	}

	ui.Scroll(c.Key("body")).FillWidth().Shrink(1).MinHeight(0).Padding(0, cardBodyInsetX, 10, cardBodyInsetX).Children(func() {
		ui.Column(c.Key("sections")).FillWidth().Gap(4).Children(func() {
			if len(tabs) > 0 && tabs[st.tab].render != nil {
				tabs[st.tab].render(c, closePopover)
			}
		})
	})
}

func (p *controller) renderBotInspectorBody(c *ui.Context, ct ContactView, extra []InspectorSection, emptyLabel string, closePopover func()) {
	bound := p.boundChannelsFor(ct.Key)
	hasMemories := p.contactMemories != nil && p.contactMemories.done && !p.contactMemories.failed && len(p.contactMemories.entries) > 0

	var visibleSections []InspectorSection
	for _, sec := range extra {
		if sec.GroupOnly || sec.Empty || sec.Render == nil {
			continue
		}
		visibleSections = append(visibleSections, sec)
	}
	slices.SortStableFunc(visibleSections, func(a, b InspectorSection) int {
		return cmp.Compare(a.Order, b.Order)
	})

	ui.Scroll(c.Key("body")).FillWidth().Shrink(1).MinHeight(0).Padding(0, cardBodyInsetX, 10, cardBodyInsetX).Children(func() {
		ui.Column(c.Key("sections")).FillWidth().Gap(8).Children(func() {
			if len(visibleSections) == 0 && len(bound) == 0 && !hasMemories {
				label := strings.TrimSpace(emptyLabel)
				if label == "" {
					label = i18n.T(c, "bot_card_empty")
				}
				ui.Box(c.Key("empty-wrap")).FillWidth().Padding(4, 8).Children(func() {
					kit.EmptyBox(c, "empty", label)
				})
				return
			}
			for _, sec := range visibleSections {
				sec.Render(c, closePopover)
			}
			if len(bound) > 0 {
				p.renderBoundChannelsSection(c, ct, bound, closePopover)
			}
			if hasMemories {
				p.renderContactMemorySection(c, ct, closePopover)
			}
		})
	})
}

func (p *controller) renderGroupMembersAndChannels(c *ui.Context, ct ContactView, closePopover func()) {
	pal := theme.Of(c)
	bound := p.boundChannelsFor(ct.Key)

	ui.Column(c.Key("members-section")).FillWidth().Gap(4).Padding(4, 8).Children(func() {
		ui.Row(c.Key("hdr")).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c.Key("t"), i18n.T(c, "bot_contact_members")).FontSize(kit.RowFont).TextColor(pal.HeadingInk()).Grow(1)
		})
		for _, mem := range ct.Members {
			m := mem
			row := ui.ButtonBase(c.Key("mem-"+m.Key)).Label(m.Name).FillWidth().Padding(6, 8).Radius(pal.Radius).Gap(10).
				AlignItems(ui.Center).Cursor(ui.CursorPointer).OnClick(func() {
				if closePopover != nil {
					closePopover()
				}
				if conv, ok := p.conversations[convKey{node: ct.Node, key: ct.Key}]; ok && conv.InsertMention != nil {
					conv.InsertMention("role", m.ID)
				}
			})
			if row.Hovered() {
				row.Background(pal.Hover)
			}
			row.Children(func() {
				kit.BotAvatarMoving(c, cmp.Or(m.Icon, kit.BotAvatarFor(m.ID)), 28, kit.BotIdle)
				ui.Column(c.Key("info")).Grow(1).MinWidth(0).Gap(kit.TitleGap).Children(func() {
					ui.Text(c.Key("n"), m.Name).FontSize(kit.RowFont).TextColor(pal.Foreground).SingleLine().Ellipsis("…")
					if m.Description != "" {
						ui.Text(c.Key("d"), m.Description).FontSize(kit.CaptionFont).TextColor(pal.Description()).SingleLine().Ellipsis("…")
					}
				})
			})
		}
		for _, ch := range bound {
			p.renderChannelRow(c, ct, ch, closePopover)
		}
	})
}

func (p *controller) renderBoundChannelsSection(c *ui.Context, ct ContactView, bound []bot.ChannelConfig, closePopover func()) {
	pal := theme.Of(c)
	dlg := channelDialogOf(c)
	ui.Column(c.Key("channels-section")).FillWidth().Gap(4).Padding(4, 8).Children(func() {
		ui.Row(c.Key("hdr")).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c.Key("t"), i18n.T(c, "bot_channel_external")).FontSize(kit.RowFont).TextColor(pal.HeadingInk()).Grow(1)
			kit.IconButton(c.Key("add-ch"), icons.Plus, i18n.T(c, "bot_channel_add"), 20, false).
				TextColor(pal.HeadingInk()).Disabled(!p.connected()).OnClick(func() {
				if closePopover != nil {
					closePopover()
				}
				dlg.openNew(ct.Key)
			})
		})
		for _, ch := range bound {
			p.renderChannelRow(c, ct, ch, closePopover)
		}
	})
}

func (p *controller) renderChannelRow(c *ui.Context, _ ContactView, ch bot.ChannelConfig, closePopover func()) {
	pal := theme.Of(c)
	dlg := channelDialogOf(c)
	channel := ch
	platform := i18n.T(c, "bot_channel_driver_"+channel.Driver)
	title := cmp.Or(strings.TrimSpace(channel.Name), platform)
	ui.Row(c.Key("ch-"+channel.ID)).FillWidth().Padding(6, 8).Radius(pal.Radius).Gap(10).AlignItems(ui.Center).Children(func() {
		p.renderChannelMark(c, channel)
		ui.Column(c.Key("info")).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c.Key("n"), title).FontSize(kit.RowFont).TextColor(pal.Foreground).SingleLine().Ellipsis("…")
			ui.Row(c.Key("d")).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
				ui.Text(c.Key("plat"), platform).FontSize(kit.CaptionFont).TextColor(pal.MutedForeground).SingleLine().Ellipsis("…")
				ui.Text(c.Key("ext"), i18n.T(c, "bot_channel_external")).FontSize(kit.CaptionFont).TextColor(pal.MutedForeground).SingleLine()
				if !channel.Enabled {
					ui.Text(c.Key("dis"), i18n.T(c, "bot_channel_disabled")).FontSize(kit.CaptionFont).TextColor(pal.MutedForeground).SingleLine()
				}
			})
		})
		configLabel := i18n.T(c, "bot_contact_configure")
		deleteLabel := i18n.T(c, "bot_contact_delete")
		kit.MenuButton(c.Key("more"), "bot-ch-more-"+channel.ID, func(b ui.Element) {
			kit.IconLook(c, b.Disabled(!p.connected()), icons.EllipsisVertical, configLabel, "", 24, false)
			b.TextColor(pal.HeadingInk())
		}, func(m *kit.Menu) {
			if m.Item(configLabel).Chosen() {
				if closePopover != nil {
					closePopover()
				}
				dlg.openEdit(channel)
			}
			m.Separator()
			if m.Item(deleteLabel).Danger().Chosen() {
				if closePopover != nil {
					closePopover()
				}
				target := channel
				dlg.deleting = &target
			}
		}, kit.MenuOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
	})
}

func (p *controller) renderChannelMark(c *ui.Context, ch bot.ChannelConfig) {
	pal := theme.Of(c)
	brand := map[string]string{"weixin": "wechat"}[ch.Driver]
	glyph := icons.Brand(cmp.Or(brand, ch.Driver))
	if glyph == nil {
		glyph = icons.Network
	}
	ui.Box(c.Key("mark")).Size(28, 28).Radius(14).Background(pal.Secondary).Center().Shrink(0).Children(func() {
		ui.Icon(c.Key("glyph"), glyph).FontSize(14).TextColor(pal.MutedForeground)
		if !ch.Enabled {
			return
		}
		connected := false
		for _, st := range p.channelStatuses {
			if st.ChannelKey == ch.ChannelKey() && st.ConnectionKey == ch.ID {
				connected = st.Connected
				break
			}
		}
		tone := pal.Description()
		if connected {
			tone = pal.Success
		}
		ui.Box(c.Key("status")).Absolute().Right(-1).Bottom(-1).Size(9, 9).Radius(4.5).
			Background(tone).Border(2, pal.Background)
	})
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
	ui.Column(c.Key("memory-section")).FillWidth().Gap(4).Padding(4, 8).Children(func() {
		ui.Row(c.Key("hdr")).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c.Key("t"), i18n.T(c, "bot_contact_memory")).FontSize(kit.RowFont).TextColor(pal.HeadingInk()).Grow(1)
			if run := openMem(""); run != nil {
				btn := ui.ButtonBase(c.Key("all")).Label(i18n.T(c, "bot_contact_memory_all")).Cursor(ui.CursorPointer).OnClick(run)
				btn.Children(func() {
					ui.Text(c.Key("lbl"), i18n.T(c, "bot_contact_memory_all")).FontSize(kit.RowFont).TextColor(pal.Primary)
				})
			}
		})
		for _, entry := range data.entries {
			ent := entry
			detail := i18n.T(c, "bot_contact_memory_updated", "when", time.UnixMilli(ent.UpdatedAtMs).Local().Format("2006-01-02 15:04"))
			row := ui.ButtonBase(c.Key("mem-entry-"+ent.ID)).Label(ent.Title).FillWidth().Padding(6, 8).Radius(pal.Radius).
				Cursor(ui.CursorPointer)
			if run := openMem(ent.ID); run != nil {
				row.OnClick(run)
			}
			if row.Hovered() {
				row.Background(pal.Hover)
			}
			row.Children(func() {
				ui.Column(c.Key("info")).FillWidth().Gap(kit.TitleGap).Children(func() {
					ui.Text(c.Key("title"), ent.Title).FontSize(kit.RowFont).TextColor(pal.Foreground).SingleLine().Ellipsis("…")
					ui.Text(c.Key("detail"), detail).FontSize(kit.CaptionFont).TextColor(pal.MutedForeground).SingleLine().Ellipsis("…")
				})
			})
		}
	})
}
