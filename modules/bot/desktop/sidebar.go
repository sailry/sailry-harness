package botdesktop

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

const (
	minValidTimestampSec = 946684800    // 2000-01-01T00:00:00Z in seconds
	minValidTimestampMs  = 946684800000 // 2000-01-01T00:00:00Z in milliseconds
)

func formatBotTimestamp(c *ui.Context, at int64) string {
	if at <= 0 {
		return ""
	}
	// Normalize Unix seconds to milliseconds; reject tiny/epoch values so
	// sequence numbers or unset timestamps never format as "01/01".
	atMs := at
	if atMs >= minValidTimestampSec && atMs < minValidTimestampMs {
		atMs *= 1000
	}
	if atMs < minValidTimestampMs {
		return ""
	}
	t := time.UnixMilli(atMs).Local()
	now := time.Now().Local()
	ty, tm, td := t.Date()
	ny, nm, nd := now.Date()
	if ty == ny && tm == nm && td == nd {
		return t.Format("15:04")
	}
	yy, ym, yd := now.AddDate(0, 0, -1).Date()
	if ty == yy && tm == ym && td == yd {
		return i18n.T(c, "bot_yesterday")
	}
	return t.Format("01/02")
}

func (p *controller) contactPreview(c *ui.Context, contact ContactView) string {
	if contact.SessionID != (protocol.SessionID{}) {
		if entry, ok := p.sessionPreviews[contact.SessionID]; ok && entry.text != "" {
			return entry.text
		}
	}
	if s := kit.ConversationPreview(contact.SessionTitle); s != "" && !strings.EqualFold(s, strings.TrimSpace(contact.Name)) {
		return s
	}
	if s := kit.ConversationPreview(contact.Description); s != "" {
		return s
	}
	return i18n.T(c, "bot_chat_start_hint")
}

func contactDisplayName(c *ui.Context, ct ContactView) string {
	if ct.Builtin && ct.Kind == "group" {
		if c != nil {
			return i18n.T(c, "team_default")
		}
		return i18n.In("en", "team_default")
	}
	return ct.Name
}

func renderContactAvatar(c *ui.Context, ct ContactView, size float32, motion kit.BotMotion) {
	if ct.Kind == "group" {
		kit.SquadAvatarMoving(c, ct.ID, ct.MemberAvatars, size, motion)
		return
	}
	icon := ct.Icon
	if icon == "" {
		icon = kit.BotAvatarFor(ct.ID)
	}
	kit.BotAvatarMoving(c, icon, size, motion)
}

func sessionLastActivity(s viewapi.Session) int64 {
	var at int64
	if run := s.Activity.Run; run != nil {
		if run.StartedMs != nil {
			at = max(at, *run.StartedMs)
		}
		if run.FinishedMs != nil {
			at = max(at, *run.FinishedMs)
		}
	}
	return at
}

func botSessionTitleIsGeneric(c *ui.Context, ct ContactView, title string) bool {
	if title == "" {
		return true
	}
	if name := strings.TrimSpace(ct.Name); name != "" && strings.EqualFold(title, name) {
		return true
	}
	if disp := strings.TrimSpace(contactDisplayName(c, ct)); disp != "" && strings.EqualFold(title, disp) {
		return true
	}
	if ct.Kind == "group" && ct.ID == bot.DefaultGroupID && strings.EqualFold(title, "Default group") {
		return true
	}
	return false
}

func (p *controller) botSessionTitle(c *ui.Context, ct ContactView, s viewapi.Session) (string, bool) {
	return p.resolveSessionTitle(c, ct, s.ID, kit.ConversationPreview(s.Activity.Title))
}

func (p *controller) resolveSessionTitle(c *ui.Context, ct ContactView, id protocol.SessionID, raw string) (string, bool) {
	if !botSessionTitleIsGeneric(c, ct, raw) {
		return raw, false
	}
	if entry, ok := p.sessionPreviews[id]; ok && entry.text != "" {
		return entry.text, true
	}
	return i18n.T(c, "conversation"), false
}

func (p *controller) runSessionCommand(node protocol.NodeID, cmd protocol.Command) {
	if p.closed || !p.connected() || p.services.PrepareOn == nil || p.services.ExecuteOn == nil || p.services.Async == nil {
		return
	}
	services := p.services
	ctx := p.ctx
	services.Async(func() {
		req, err := services.PrepareOn(node, cmd)
		if err != nil {
			return
		}
		_, _ = services.ExecuteOn(ctx, node, req)
	})
}

// Both sidebar layouts use the same status priority. Keep the exact
// waiting count in the accessible description without sizing a row to it.
func contactIndicator(c *ui.Context, ct ContactView, badge SidebarBadge) (kit.Tone, string) {
	switch {
	case badge.Failed:
		return kit.Negative, i18n.T(c, "activity_failed")
	case badge.WaitingCount > 0:
		return kit.Caution, i18n.T(c, "bot_badge_waiting", "count", badge.WaitingCount)
	case ct.Replying || badge.Running:
		return kit.Info, i18n.T(c, "activity_running")
	case ct.Unread:
		return kit.Info, i18n.T(c, "notification_unread")
	}
	return kit.Neutral, ""
}

func (p *controller) sidebarSections(c *ui.Context) []shell.SidebarSection {
	openEditor := func(kind string) func() {
		return func() {
			if p.services.OpenRosterEditor != nil {
				p.services.OpenRosterEditor(p.activeNode(), kind, "")
			}
		}
	}

	addMenu := []shell.SidebarMenuEntry{
		{Label: i18n.T(c, "bot_contact_new_bot"), Run: openEditor("bot")},
		{Label: i18n.T(c, "bot_contact_new_group"), Run: openEditor("group")},
		{Label: i18n.T(c, "bot_contact_template"), Run: openEditor("market-bots")},
	}
	if len(p.cfg.createMenuItems) > 0 {
		active, _ := p.selectedContact()
		sctx := p.slotContext(active)
		for _, fn := range p.cfg.createMenuItems {
			for _, item := range fn(c, sctx) {
				addMenu = append(addMenu, shell.SidebarMenuEntry{
					Label: item.Label,
					Run: func() {
						if item.OnClick != nil {
							current, _ := p.selectedContact()
							item.OnClick(p.slotContext(current))
						}
					},
				})
			}
		}
	}

	contacts := p.sortedContacts(c)
	if len(p.sidebarCache) != len(contacts) {
		p.sidebarCache = make(sidebarRowCache, len(contacts))
	}
	dlg := channelDialogOf(c)
	rows := make([]shell.SidebarSectionRow, len(contacts))
	for i, ct := range contacts {
		badge := p.contactBadge(c, ct)
		motion := kit.BotIdle
		switch {
		case ct.Replying || badge.Running:
			motion = kit.BotWorking
		case ct.Unread || badge.WaitingCount > 0:
			motion = kit.BotUnread
		}
		tone, description := contactIndicator(c, ct, badge)
		var trailing func(*ui.Context)
		pinned := ct.Pinned
		if pinned || description != "" || badge.Trailing != nil {
			trailing = func(c *ui.Context) {
				ui.Row(c.Key("trail")).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
					if pinned {
						ui.Icon(c.Key("pin"), icons.Pin).FontSize(12).TextColor(theme.Of(c).SecondaryInk()).Shrink(0)
					}
					if badge.Trailing != nil {
						badge.Trailing(c)
					}
					if description != "" {
						// Align the dot with the hover action that replaces it.
						ui.Box(c.Key("status")).Size(20, 20).Center().Shrink(0).Children(func() {
							kit.StatusDot(c, tone, description).Size(6, 6)
						})
					}
				})
			}
		}

		contactSelected := p.selectedKey == ct.Key && p.activeNode() == ct.Node
		var activeSID protocol.SessionID
		if conv, ok := p.conversations[convKey{node: ct.Node, key: ct.Key}]; ok && conv.SelectedSession != nil {
			activeSID = conv.SelectedSession()
		} else if len(ct.Sessions) > 0 {
			activeSID = ct.SessionID
		}

		sourceSessions := ct.Sessions
		if p.sidebarArchived {
			sourceSessions = ct.ArchivedSessions
		}
		in := sidebarContactInput{
			node: ct.Node, key: ct.Key, id: ct.ID, kind: ct.Kind, name: ct.Name, locale: c.Locale(),
			selected: contactSelected, pinned: ct.Pinned, builtin: ct.Builtin, connected: p.connected(),
			editable: !ct.Builtin && ct.ID != "" && p.services.OpenRosterEditor != nil,
			active:   activeSID, order: p.sidebarSort, dialog: dlg,
		}
		cache := &p.sidebarCache[i]
		if p.sidebarRowChanged(cache, in, sourceSessions) {
			cache.row = p.buildSidebarRow(c, in, cache.sessions)
		}
		// The avatar and contributed decorations may change every frame.
		rows[i] = cache.row
		avatar := ContactView{ID: ct.ID, Kind: ct.Kind, Icon: ct.Icon, MemberAvatars: ct.MemberAvatars}
		rows[i].Leading = func(c *ui.Context) { renderContactAvatar(c, avatar, 24, motion) }
		rows[i].Trailing = trailing
		rows[i].Description = description
		rows[i].Unread = ct.Unread || badge.WaitingCount > 0
	}

	return []shell.SidebarSection{{
		Key:        "bots",
		Title:      i18n.T(c, "bot_page_title"),
		AddLabel:   i18n.T(c, "bot_contact_add"),
		AddInPlace: true,
		AddMenu:    addMenu,
		HeaderActions: func(c *ui.Context, muted ui.Color) {
			label := i18n.T(c, "sidebar_sort")
			kit.MenuButton(c.Key("bot-sort"), "bot-sidebar-sort", func(b ui.Element) {
				kit.IconLook(c, b, icons.ListFilter, label, "", 20, false).TextColor(muted)
			}, func(m *kit.Menu) {
				if m.Item(i18n.T(c, "session_order_recent")).Checked(p.sidebarSort == 0).Chosen() {
					p.sidebarSort = 0
				}
				if m.Item(i18n.T(c, "session_order_created")).Checked(p.sidebarSort == 1).Chosen() {
					p.sidebarSort = 1
				}
				if m.Item(i18n.T(c, "session_order_name")).Checked(p.sidebarSort == 2).Chosen() {
					p.sidebarSort = 2
				}
				m.Separator()
				if m.Item(i18n.T(c, "sidebar_sessions_active")).Checked(!p.sidebarArchived).Chosen() {
					p.sidebarArchived = false
				}
				if m.Item(i18n.T(c, "sidebar_sessions_archived")).Checked(p.sidebarArchived).Chosen() {
					p.sidebarArchived = true
				}
			}, kit.MenuOptions{Fill: true})
		},
		Empty: func(c *ui.Context) {
			kit.EmptyBox(c, "empty", i18n.T(c, "bot_sidebar_empty"))
		},
		Limit: p.cfg.sidebarLimit,
		Rows:  rows,
	}}
}

func (p *controller) buildSidebarRow(c *ui.Context, in sidebarContactInput, sessions []sidebarSessionInput) shell.SidebarSectionRow {
	ct := ContactView{Node: in.node, Key: in.key, ID: in.id, Kind: in.kind, Name: in.name, Pinned: in.pinned, Builtin: in.builtin}
	dlg := in.dialog
	var menu []shell.SidebarMenuEntry
	if in.connected {
		pinLabel := i18n.T(c, "bot_contact_pin")
		if ct.Pinned {
			pinLabel = i18n.T(c, "bot_contact_unpin")
		}
		menu = append(menu,
			shell.SidebarMenuEntry{
				Label: pinLabel,
				Run:   func() { p.toggleContactPinned(ct.Key) },
			},
			shell.SidebarMenuEntry{
				Label: i18n.T(c, "bot_channel_add"),
				Run: func() {
					p.selectContact(ct.Node, ct.Key)
					dlg.openNew(ct.Key)
				},
			},
		)
	}
	if in.editable {
		editKind, deleteKind := "bot", "delete-bot"
		if ct.Kind == "group" {
			editKind, deleteKind = "group", "delete-group"
		}
		menu = append(menu,
			shell.SidebarMenuEntry{
				Label: i18n.T(c, "bot_contact_edit"),
				Run:   func() { p.services.OpenRosterEditor(ct.Node, editKind, ct.ID) },
			},
			shell.SidebarMenuEntry{
				Label:  i18n.T(c, "bot_contact_delete"),
				Danger: true,
				Run:    func() { p.services.OpenRosterEditor(ct.Node, deleteKind, ct.ID) },
			},
		)
	}

	type item struct {
		sidebarSessionInput
		label, sortName string
	}
	orderedSessions := make([]item, len(sessions))
	for i, s := range sessions {
		label, _ := p.resolveSessionTitle(c, ct, s.id, kit.ConversationPreview(s.title))
		orderedSessions[i] = item{sidebarSessionInput: s, label: label}
		if in.order == 2 {
			orderedSessions[i].sortName = strings.ToLower(label)
		}
	}
	slices.SortFunc(orderedSessions, func(a, b item) int {
		switch in.order {
		case 1: // created
		case 2: // name
			if d := strings.Compare(a.sortName, b.sortName); d != 0 {
				return d
			}
		default:
			if a.updated != b.updated {
				return cmp.Compare(b.updated, a.updated)
			}
		}
		return cmp.Compare(b.created, a.created)
	})
	children := make([]shell.SidebarSectionRow, 0, len(orderedSessions))
	childMatched := false
	for _, s := range orderedSessions {
		sessSelected := in.selected && in.active == s.id
		childMatched = childMatched || sessSelected
		running, waiting, unread := s.running, s.waiting, s.attention.Unread
		busy := running || waiting
		status := viewmodel.Idle
		switch {
		case waiting:
			status = viewmodel.Waiting
		case running:
			status = viewmodel.Running
		case unread:
			status = viewmodel.Unread
		}
		var updated time.Time
		if ts := s.updated; ts > 0 {
			updated = time.UnixMilli(ts)
		}
		nodeID := ct.Node
		children = append(children, shell.SidebarSectionRow{
			Key:   s.id.String(),
			Title: s.label,
			Trailing: func(c *ui.Context) {
				sidebar.SessionIndicator(c, status, updated, c.Now())
			},
			Selected: sessSelected,
			Running:  running,
			Open: func() {
				p.selectSidebarContact(ct, s.id)
			},
			Drag: &panes.Drag{
				Target: panes.Target{Kind: PaneKind, ID: encodeBotPaneID(ct.Node, ct.Key, s.id)},
			},
			OnRename: func(nextTitle string) {
				p.runSessionCommand(nodeID, protocol.Command{
					Kind: "rename_session",
					Data: protocol.CommandRenameSessionPayload{Session: s.id, ExpectedRevision: s.revision, Title: nextTitle},
				})
			},
			MenuBuilder: func(c *ui.Context, m *ui.Menu, actions shell.SidebarSectionRowActions) {
				if s.archived {
					if m.Item(i18n.T(c, "backup_unarchive")).Chosen() {
						p.runSessionCommand(nodeID, protocol.Command{
							Kind: "set_session_archived",
							Data: protocol.CommandSetSessionArchivedPayload{Session: s.id, ExpectedRevision: s.revision, Archived: false},
						})
					}
					if m.Item(i18n.T(c, "session_delete")).Chosen() {
						actions.ConfirmDelete(s.label, func() {
							p.runSessionCommand(nodeID, protocol.Command{
								Kind: "remove_session",
								Data: protocol.CommandRemoveSessionPayload{Session: s.id, ExpectedRevision: s.revision},
							})
						})
					}
					return
				}
				if m.Item(i18n.T(c, "workspace_rename")).Chosen() {
					actions.StartRename()
				}
				readKey := "session_mark_unread"
				if unread {
					readKey = "session_mark_read"
				}
				if m.Item(i18n.T(c, readKey)).Disabled(busy).Chosen() {
					p.runSessionCommand(nodeID, protocol.Command{
						Kind: "set_session_read",
						Data: protocol.CommandSetSessionReadPayload{Session: s.id, ExpectedRevision: s.attention.Revision, Read: unread},
					})
				}
				m.Separator()
				if m.Item(i18n.T(c, "workspace_archive")).Disabled(busy).Chosen() {
					p.runSessionCommand(nodeID, protocol.Command{
						Kind: "set_session_archived",
						Data: protocol.CommandSetSessionArchivedPayload{Session: s.id, ExpectedRevision: s.revision, Archived: true},
					})
				}
				if m.Item(i18n.T(c, "session_delete")).Chosen() {
					actions.ConfirmDelete(s.label, func() {
						p.runSessionCommand(nodeID, protocol.Command{
							Kind: "remove_session",
							Data: protocol.CommandRemoveSessionPayload{Session: s.id, ExpectedRevision: s.revision},
						})
					})
				}
				m.Separator()
				m.Submenu(i18n.T(c, "content_copy"), func(m *ui.Menu) {
					if m.Item(i18n.T(c, "workspace_copy_title")).Chosen() {
						c.WriteClipboard(s.label)
					}
					if m.Item(i18n.T(c, "session_copy_id")).Chosen() {
						c.WriteClipboard(s.id.String())
					}
				})
			},
		})
	}

	return shell.SidebarSectionRow{
		Key:      ct.Node.String() + "/" + ct.Key,
		Title:    contactDisplayName(c, ct),
		Selected: in.selected && !childMatched,
		Open: func() {
			p.selectSidebarContact(ct, protocol.SessionID{})
		},
		Drag: &panes.Drag{
			Target: panes.Target{Kind: PaneKind, ID: encodeBotPaneID(ct.Node, ct.Key, protocol.SessionID{})},
		},
		Menu:        menu,
		Collapsible: true,
		DefaultOpen: true, // Sessions may arrive after the contact first renders.
		AddLabel:    i18n.T(c, "workspace_new_session"),
		Add: func() {
			p.startNewContactSession(ct.Node, ct.Key)
		},
		Children:   children,
		ChildLimit: 5,
	}
}

func (p *controller) renderSidebar(c *ui.Context) {
	pal := theme.Of(c)
	dlg := channelDialogOf(c)
	openEditor := func(kind string) func() {
		return func() {
			if p.services.OpenRosterEditor != nil {
				p.services.OpenRosterEditor(p.activeNode(), kind, "")
			}
		}
	}

	ui.Column(c.Key("bot-sidebar")).Fill().Children(func() {
		// Top bar: rounded search + "+" menu pill.
		ui.Row(c.Key("top")).FillWidth().Padding(10, 10, 8, 10).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Row(c.Key("search-box")).Grow(1).MinWidth(0).Height(32).Padding(0, 4, 0, 12).Gap(6).
				AlignItems(ui.Center).Radius(16).Border(1, pal.Input).Children(func() {
				ui.Icon(c, icons.Search).FontSize(14).TextColor(pal.MutedForeground).Shrink(0)
				ui.TextInputBase(c.Key("search-input"), &p.sidebarQuery).
					Placeholder(i18n.T(c, "bot_search_placeholder")).
					FontSize(kit.RowFont).TextColor(pal.Foreground).Grow(1).MinWidth(0)
				if p.sidebarQuery != "" {
					kit.IconButton(c.Key("clear"), icons.Close, i18n.T(c, "bot_filter_clear"), 20, false).OnClick(func() {
						p.sidebarQuery = ""
					})
				}
				ui.Box(c.Key("sep")).Width(1).Height(16).Background(pal.Border).Shrink(0)
				const addMenuID = "bot-sidebar-add"
				addTip := i18n.T(c, "bot_contact_add")
				newBotLabel := i18n.T(c, "bot_contact_new_bot")
				newGroupLabel := i18n.T(c, "bot_contact_new_group")
				templateLabel := i18n.T(c, "bot_contact_template")
				kit.MenuButton(c.Key("add"), addMenuID, func(b ui.Element) {
					open := kit.MenuOpen(c, addMenuID)
					kit.IconLook(c, b, icons.Plus, addTip, "", 24, open)
					b.Radius(12)
				}, func(m *kit.Menu) {
					if m.Item(newBotLabel).Chosen() {
						openEditor("bot")()
					}
					if m.Item(newGroupLabel).Chosen() {
						openEditor("group")()
					}
					if m.Item(templateLabel).Chosen() {
						openEditor("market-bots")()
					}
					if len(p.cfg.createMenuItems) > 0 {
						active, _ := p.selectedContact()
						sctx := p.slotContext(active)
						var extra []CreateMenuItem
						for _, fn := range p.cfg.createMenuItems {
							extra = append(extra, fn(c, sctx)...)
						}
						if len(extra) > 0 {
							m.Separator()
							for _, item := range extra {
								it := m.Item(item.Label)
								if item.Icon != nil {
									it.Icon(item.Icon)
								}
								if it.Chosen() && item.OnClick != nil {
									item.OnClick(sctx)
								}
							}
						}
					}
				}, kit.MenuOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
			})
		})

		query := strings.ToLower(strings.TrimSpace(p.sidebarQuery))
		filtered := make([]ContactView, 0, len(p.contacts))
		for _, ct := range p.contacts {
			if query != "" {
				name := strings.ToLower(contactDisplayName(c, ct))
				prev := strings.ToLower(p.contactPreview(c, ct))
				desc := strings.ToLower(ct.Description)
				if !strings.Contains(name, query) && !strings.Contains(prev, query) && !strings.Contains(desc, query) {
					continue
				}
			}
			filtered = append(filtered, ct)
		}

		ui.Scroll(c.Key("list")).Grow(1).MinHeight(0).Padding(2, 8, 8, 8).Gap(2).Children(func() {
			if len(p.contacts) == 0 {
				kit.EmptyBox(c, "empty", i18n.T(c, "bot_sidebar_empty"))
				return
			}
			if len(filtered) == 0 {
				kit.EmptyBox(c, "no-matches", i18n.T(c, "bot_sidebar_no_matches"))
				return
			}
			for _, contact := range filtered {
				ct := contact
				selected := p.selectedKey == ct.Key && p.activeNode() == ct.Node
				badge := p.contactBadge(c, ct)
				rowKey := ct.Node.String() + "/" + ct.Key
				displayName := contactDisplayName(c, ct)
				pinLabel := i18n.T(c, "bot_contact_pin")
				if ct.Pinned {
					pinLabel = i18n.T(c, "bot_contact_unpin")
				}
				addChannelLabel := i18n.T(c, "bot_channel_add")
				editLabel := i18n.T(c, "bot_contact_edit")
				deleteLabel := i18n.T(c, "bot_contact_delete")
				row := ui.ButtonBase(c.Key(rowKey)).Label(displayName).FillWidth().
					Padding(10, 10).Gap(12).Radius(pal.RadiusLg).AlignItems(ui.Center).Cursor(ui.CursorPointer).
					AccessSelected(selected)
				rowHovered := row.Hovered()
				switch {
				case selected:
					row.Background(pal.Foreground.Alpha(0.08))
				case rowHovered:
					row.Background(pal.Foreground.Alpha(0.04))
				}
				row.OnClick(func() {
					p.selectSidebarContact(ct, protocol.SessionID{})
				})
				row.ContextMenu(func(m *ui.Menu) {
					if m.Item(pinLabel).Disabled(!p.connected()).Chosen() {
						p.toggleContactPinned(ct.Key)
					}
					if m.Item(addChannelLabel).Disabled(!p.connected()).Chosen() {
						dlg.openNew(ct.Key)
					}
					if !ct.Builtin && ct.ID != "" && p.services.OpenRosterEditor != nil {
						m.Separator()
						editKind, deleteKind := "bot", "delete-bot"
						if ct.Kind == "group" {
							editKind, deleteKind = "group", "delete-group"
						}
						if m.Item(editLabel).Chosen() {
							p.services.OpenRosterEditor(ct.Node, editKind, ct.ID)
						}
						if m.Item(deleteLabel).Danger().Chosen() {
							p.services.OpenRosterEditor(ct.Node, deleteKind, ct.ID)
						}
					}
				})
				row.Children(func() {
					motion := kit.BotIdle
					switch {
					case ct.Replying || badge.Running:
						motion = kit.BotWorking
					case ct.Unread || badge.WaitingCount > 0:
						motion = kit.BotUnread
					}
					under := pal.Background
					switch {
					case selected:
						under = pal.Background.Mix(pal.Foreground, 0.08)
					case rowHovered:
						under = pal.Background.Mix(pal.Foreground, 0.04)
					}
					tone, description := contactIndicator(c, ct, badge)
					row.Description(description)
					ui.Box(c.Key("avatar-wrap")).Size(40, 40).Shrink(0).Children(func() {
						renderContactAvatar(c, ct, 40, motion)
						if description != "" {
							kit.StatusRing(c, tone, under).Label(description).Absolute().Top(-1).Right(-1)
						}
					})
					ui.Column(c.Key("meta")).Grow(1).MinWidth(0).Gap(kit.TitleGap).Children(func() {
						ui.Row(c.Key("top-line")).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c.Key("name"), displayName).FontSize(kit.RowFont).
								TextColor(pal.BodyInk()).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
							if ct.Pinned {
								ui.Icon(c.Key("pin"), icons.Pin).FontSize(12).TextColor(pal.SecondaryInk()).Shrink(0)
							}
							if ts := formatBotTimestamp(c, ct.LastActivity); ts != "" {
								ui.Text(c.Key("ts"), ts).FontSize(kit.RowFont).FontFeatures("tnum").TextColor(pal.SecondaryInk()).SingleLine().Shrink(0)
							}
							if badge.Trailing != nil {
								badge.Trailing(c)
							}
						})
						preview := p.contactPreview(c, ct)
						ui.Row(c.Key("bottom-line")).FillWidth().AlignItems(ui.Center).Children(func() {
							ui.Text(c.Key("preview"), preview).FontSize(kit.RowFont).TextColor(pal.SecondaryInk()).
								SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						})
					})
				})
			}
		})
	})
}

func (p *controller) sortedContacts(c *ui.Context) []ContactView {
	contacts := slices.Clone(p.contacts)
	slices.SortFunc(contacts, func(a, b ContactView) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		switch p.sidebarSort {
		case 1: // created
			if d := cmp.Compare(b.CreationOrder, a.CreationOrder); d != 0 {
				return d
			}
		case 2: // name
			if d := strings.Compare(strings.ToLower(contactDisplayName(c, a)), strings.ToLower(contactDisplayName(c, b))); d != 0 {
				return d
			}
		default: // updated
			if d := cmp.Compare(b.LastActivity, a.LastActivity); d != 0 {
				return d
			}
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})

	return contacts
}

func welcomeTargetID(ct ContactView) string {
	return string(PageID) + "|" + encodeBotPaneID(ct.Node, ct.Key, protocol.SessionID{})
}

func (p *controller) welcomeTargets(c *ui.Context, node string) []shell.WelcomeTarget {
	var targets []shell.WelcomeTarget
	for _, ct := range p.sortedContacts(c) {
		if node != "" && ct.Node.String() != node {
			continue
		}
		targets = append(targets, shell.WelcomeTarget{
			ID:     welcomeTargetID(ct),
			Group:  ct.Kind == "group",
			Label:  contactDisplayName(c, ct),
			Avatar: func(c *ui.Context, size float32) { renderContactAvatar(c, ct, size, kit.BotIdle) },
			Open:   func() { p.startNewContactSession(ct.Node, ct.Key) },
		})
	}
	return targets
}
