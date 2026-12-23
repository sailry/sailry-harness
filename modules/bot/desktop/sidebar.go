package botdesktop

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/shell"

	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"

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
	p.observe()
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
	dlg := &p.channel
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
				ui.Row().Key("trail").Style(style.Gap(4), style.Align(style.Center), style.Shrink(0)).Children(func() {
					if pinned {
						ui.Icon(icons.Pin).Key("pin").Style(style.FontSize(12), style.TextColor(theme.Of(c).SecondaryInk()), style.Shrink(0))
					}
					if badge.Trailing != nil {
						badge.Trailing(c)
					}
					if description != "" {
						// Align the dot with the hover action that replaces it.
						ui.Box().Key("status").Style(style.Width(20), style.Height(20), style.Align(style.Center), style.Justify(style.Center), style.Shrink(0)).Children(func() {
							kit.StatusDot(c, tone, description).Style(style.Width(6), style.Height(6))
						})
					}
				})
			}
		}

		contactSelected := p.selectedKey == ct.Key && p.activeNode() == ct.Node
		in := sidebarContactInput{
			node: ct.Node, key: ct.Key, id: ct.ID, kind: ct.Kind, name: ct.Name, locale: c.Locale(),
			selected: contactSelected, pinned: ct.Pinned, builtin: ct.Builtin, connected: p.connected(),
			editable: !ct.Builtin && ct.ID != "" && p.services.OpenRosterEditor != nil,
			dialog:   dlg,
		}
		cache := &p.sidebarCache[i]
		if cache.input != in {
			cache.input = in
			cache.row = p.buildSidebarRow(c, in)
		}
		// The avatar and contributed decorations may change every frame.
		rows[i] = cache.row
		avatar := ContactView{ID: ct.ID, Kind: ct.Kind, Icon: ct.Icon, MemberAvatars: ct.MemberAvatars}
		// Preserve running animations across unrelated provider snapshots.
		rows[i].LeadingKey = fmt.Sprintf("%q:%q:%q:%q:%d", avatar.ID, avatar.Kind, avatar.Icon, avatar.MemberAvatars, motion)
		rows[i].Leading = func(c *ui.Context) { renderContactAvatar(c, avatar, 24, motion) }
		rows[i].Trailing = trailing
		// A decorator can capture data beyond the built-in indicator.
		if trailing != nil && badge.Trailing == nil {
			rows[i].TrailingKey = fmt.Sprintf("%t:%d:%s", pinned, tone, description)
		}
		rows[i].Description = description
		rows[i].Unread = ct.Unread || badge.WaitingCount > 0
	}

	return []shell.SidebarSection{{
		Key:        "bots",
		Title:      i18n.T(c, "bot_page_title"),
		AddLabel:   i18n.T(c, "bot_contact_add"),
		AddInPlace: true,
		AddMenu:    addMenu,
		// The menu reads the controller's current sort order when it opens.
		HeaderActionsKey: fmt.Sprintf("%p", p),
		HeaderActions: func(c *ui.Context, muted style.Color) {
			label := i18n.T(c, "sidebar_sort")
			kit.MenuButton(c, "bot-sidebar-sort", func(b ui.Element) {
				kit.IconLook(c, b, icons.ListFilter, label, "", 20, false).Style(style.TextColor(muted))
			}, func(m *kit.Menu) {
				if m.Item(i18n.T(c, "session_order_recent")).Checked(p.sidebarSort == 0).Chosen() {
					p.sidebarSort = 0
					p.publish()
				}
				if m.Item(i18n.T(c, "session_order_created")).Checked(p.sidebarSort == 1).Chosen() {
					p.sidebarSort = 1
					p.publish()
				}
				if m.Item(i18n.T(c, "session_order_name")).Checked(p.sidebarSort == 2).Chosen() {
					p.sidebarSort = 2
					p.publish()
				}
			}, kit.MenuOptions{Fill: true}).Key("bot-sort")
		},
		EmptyKey: "bot_sidebar_empty",
		Empty: func(c *ui.Context) {
			kit.EmptyBox(c, "empty", i18n.T(c, "bot_sidebar_empty"))
		},
		Limit: p.cfg.sidebarLimit,
		Rows:  rows,
	}}
}

func (p *controller) buildSidebarRow(c *ui.Context, in sidebarContactInput) shell.SidebarSectionRow {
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

	return shell.SidebarSectionRow{
		Key:      ct.Node.String() + "/" + ct.Key,
		Title:    contactDisplayName(c, ct),
		Selected: in.selected,
		Open:     func() { p.selectSidebarContact(ct) },
		Drag: &panes.Drag{
			Target: panes.Target{Kind: PaneKind, ID: encodeBotPaneID(ct.Node, ct.Key, protocol.SessionID{})},
		},
		Menu: menu,
	}
}

func (p *controller) renderSidebar(c *ui.Context) {
	dlg := &p.channel
	openEditor := func(kind string) func() {
		return func() {
			if p.services.OpenRosterEditor != nil {
				p.services.OpenRosterEditor(p.activeNode(), kind, "")
			}
		}
	}

	filter := draftSignal(&p.sidebarQuery)
	ui.Column().Key("bot-sidebar").Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		// Top bar: rounded search + "+" menu pill.
		ui.Row().Key("top").Style(style.Width(style.Fill), style.Padding(10, 10, 8, 10), style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Row().Key("search-box").Style(style.Grow(1), style.MinWidth(0), style.Height(32), style.Padding(0, 4, 0, 12), style.Gap(6), style.Align(style.Center), style.Radius(16), style.BorderWidth(1), style.BorderColor(func() style.Color { return theme.Of(c).Input })).Children(func() {
				ui.Icon(icons.Search).Style(style.FontSize(14), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }), style.Shrink(0))
				ui.TextInputBase(filter).Key("search-input").
					Placeholder(func() string { return i18n.T(c, "bot_search_placeholder") }).Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).Foreground }), style.Grow(1), style.MinWidth(0))
				ui.Show(func() bool { return filter.Get() != "" }, func() {
					ui.Dynamic(func() {
						kit.IconButton(c, icons.Close, i18n.T(c, "bot_filter_clear"), 20, false).Key("clear").OnClick(func() {
							filter.Set("")
						})
					})
				})
				ui.Box().Key("sep").Style(style.Width(1), style.Height(16), style.Background(func() style.Color { return theme.Of(c).Border }), style.Shrink(0))
				ui.Dynamic(func() {
					const addMenuID = "bot-sidebar-add"
					addTip := i18n.T(c, "bot_contact_add")
					newBotLabel := i18n.T(c, "bot_contact_new_bot")
					newGroupLabel := i18n.T(c, "bot_contact_new_group")
					templateLabel := i18n.T(c, "bot_contact_template")
					kit.MenuButton(c, addMenuID, func(b ui.Element) {
						kit.IconLook(c, b, icons.Plus, addTip, "", 24, false)
						kit.MenuGhostLook(c, b, addMenuID).Style(style.Radius(12))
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
					}, kit.MenuOptions{At: style.AnchorBottomEnd, Self: style.AnchorTopEnd}).Key("add")
				})
			})
		})

		// Retain the scroll container and compare only the visible contact data.
		// Session history and its revisions do not belong to the row.
		type contactRow struct {
			contact            ContactView
			selected           bool
			badge              SidebarBadge
			preview, timestamp string
		}
		rows := ui.NewMemoFunc(func() []contactRow {
			p.observe()
			query := strings.ToLower(strings.TrimSpace(filter.Get()))
			filtered := make([]contactRow, 0, len(p.contacts))
			for _, ct := range p.contacts {
				preview := p.contactPreview(c, ct)
				if query != "" && !strings.Contains(strings.ToLower(contactDisplayName(c, ct)), query) && !strings.Contains(strings.ToLower(preview), query) && !strings.Contains(strings.ToLower(ct.Description), query) {
					continue
				}
				display := ContactView{Node: ct.Node, Key: ct.Key, ID: ct.ID, Kind: ct.Kind, Name: ct.Name, Builtin: ct.Builtin, Pinned: ct.Pinned, Icon: ct.Icon, MemberAvatars: slices.Clone(ct.MemberAvatars), Replying: ct.Replying, Unread: ct.Unread}
				filtered = append(filtered, contactRow{contact: display, selected: p.selectedKey == ct.Key && p.activeNode() == ct.Node, badge: p.contactBadge(c, ct), preview: preview, timestamp: formatBotTimestamp(c, ct.LastActivity)})
			}
			return filtered
		}, func(a, b []contactRow) bool { return reflect.DeepEqual(a, b) })
		ui.ScrollView().Key("list").Style(style.Grow(1), style.MinHeight(0), style.Padding(2, 8, 8, 8), style.Gap(2)).Children(func() {

			empty := ui.NewMemo(func() string {
				if len(rows.Get()) != 0 {
					return ""
				}
				p.observe()
				if len(p.contacts) == 0 {
					return "empty"
				}
				return "no-matches"
			})
			ui.Dynamic(func() {
				switch empty.Get() {
				case "empty":
					kit.EmptyBox(c, "empty", i18n.T(c, "bot_sidebar_empty"))
				case "no-matches":
					kit.EmptyBox(c, "no-matches", i18n.T(c, "bot_sidebar_no_matches"))
				}
			})
			key := func(item contactRow) string { return item.contact.Node.String() + "/" + item.contact.Key }
			ui.For(rows.Get, key, func(item contactRow) {
				ui.Dynamic(func() {
					pal := theme.Of(c)
					ct, selected, badge := item.contact, item.selected, item.badge
					rowKey := key(item)
					displayName := contactDisplayName(c, ct)
					pinLabel := i18n.T(c, "bot_contact_pin")
					if ct.Pinned {
						pinLabel = i18n.T(c, "bot_contact_unpin")
					}
					addChannelLabel := i18n.T(c, "bot_channel_add")
					editLabel := i18n.T(c, "bot_contact_edit")
					deleteLabel := i18n.T(c, "bot_contact_delete")
					row := ui.ButtonBase().Key(rowKey).Label(displayName).Style(style.Width(style.Fill), style.Padding(10, 10), style.Gap(12), style.Radius(pal.RadiusLg), style.Align(style.Center), style.Cursor(style.CursorPointer)).
						AccessSelected(selected)
					hovered := ui.NewSignal(false)
					row.OnHover(hovered.Set)
					switch {
					case selected:
						row.Style(style.Background(pal.Foreground.Alpha(0.08)))
					default:
						row.Style(style.Hover(style.Background(pal.Foreground.Alpha(0.04))))
					}
					row.OnClick(func() {
						if p.selectSidebarContact(ct) {
							p.invalidate()
						}
					})
					row.ContextMenu(func(m *ui.Menu) {
						m.Item(pinLabel).Disabled(!p.connected()).OnClick(func() {
							p.toggleContactPinned(ct.Key)
						})
						m.Item(addChannelLabel).Disabled(!p.connected()).OnClick(func() {
							dlg.openNew(ct.Key)
						})
						if !ct.Builtin && ct.ID != "" && p.services.OpenRosterEditor != nil {
							m.Separator()
							editKind, deleteKind := "bot", "delete-bot"
							if ct.Kind == "group" {
								editKind, deleteKind = "group", "delete-group"
							}
							m.Item(editLabel).OnClick(func() {
								p.services.OpenRosterEditor(ct.Node, editKind, ct.ID)
							})
							m.Item(deleteLabel).Danger().OnClick(func() {
								p.services.OpenRosterEditor(ct.Node, deleteKind, ct.ID)
							})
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

						}
						tone, description := contactIndicator(c, ct, badge)
						row.Description(description)
						ui.Box().Key("avatar-wrap").Style(style.Width(40), style.Height(40), style.Shrink(0)).Children(func() {
							renderContactAvatar(c, ct, 40, motion)
							if description != "" {
								ui.Dynamic(func() {
									bg := under
									if hovered.Get() && !selected {
										bg = pal.Background.Mix(pal.Foreground, .04)
									}
									kit.StatusRing(c, tone, bg).Label(description).Style(style.Position(style.Absolute), style.Top(-1), style.Right(-1))
								})
							}
						})
						ui.Column().Key("meta").Style(style.Grow(1), style.MinWidth(0), style.Gap(kit.TitleGap)).Children(func() {
							ui.Row().Key("top-line").Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
								ui.Text(displayName).Key("name").Style(style.FontSize(kit.RowFont), style.TextColor(pal.BodyInk()), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
								if ct.Pinned {
									ui.Icon(icons.Pin).Key("pin").Style(style.FontSize(12), style.TextColor(pal.SecondaryInk()), style.Shrink(0))
								}
								if ts := item.timestamp; ts != "" {
									ui.Text(ts).Key("ts").Style(style.FontSize(kit.RowFont), style.FontFeatures("tnum"), style.TextColor(pal.SecondaryInk()), style.SingleLine(true), style.Shrink(0))
								}
								if badge.Trailing != nil {
									badge.Trailing(c)
								}
							})
							preview := item.preview
							ui.Row().Key("bottom-line").Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
								ui.Text(preview).Key("preview").Style(style.FontSize(kit.RowFont), style.TextColor(pal.SecondaryInk()), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
							})
						})
					})
				})
			})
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
			ID:        welcomeTargetID(ct),
			Group:     ct.Kind == "group",
			Label:     contactDisplayName(c, ct),
			Avatar:    func(c *ui.Context, size float32) { renderContactAvatar(c, ct, size, kit.BotIdle) },
			AvatarKey: ct.Icon + "\x00" + strings.Join(ct.MemberAvatars, "\x00"),
			Open:      func() { p.startNewContactSession(ct.Node, ct.Key) },
		})
	}
	return targets
}
