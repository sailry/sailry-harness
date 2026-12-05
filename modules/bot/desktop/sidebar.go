package botdesktop

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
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

func stripInlineMarkdown(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	atLineStart := true
	for i := 0; i < len(s); {
		if atLineStart {
			j := i
			for j < len(s) && s[j] == '#' {
				j++
			}
			if j > i && j < len(s) && s[j] == ' ' {
				i = j + 1
				atLineStart = false
				continue
			}
			atLineStart = false
		}
		if s[i] == '\n' {
			b.WriteByte(' ')
			i++
			atLineStart = true
			continue
		}
		// Copy inline code spans verbatim without stripping * or _ inside them.
		if s[i] == '`' {
			if end := strings.IndexByte(s[i+1:], '`'); end >= 0 {
				b.WriteString(s[i+1 : i+1+end])
				i = i + 1 + end + 1
				continue
			}
			i++
			continue
		}
		// Markdown link or image: [label](url) / ![alt](url) with balanced brackets/parens.
		linkStart := i
		if s[i] == '!' && i+1 < len(s) && s[i+1] == '[' {
			linkStart = i + 1
		}
		if s[linkStart] == '[' {
			depth := 0
			closeBracket := -1
			for k := linkStart; k < len(s) && s[k] != '\n'; k++ {
				if s[k] == '[' {
					depth++
				} else if s[k] == ']' {
					depth--
					if depth == 0 {
						closeBracket = k
						break
					}
				}
			}
			if closeBracket > linkStart && closeBracket+1 < len(s) && s[closeBracket+1] == '(' {
				pDepth := 0
				closeParen := -1
				for k := closeBracket + 1; k < len(s) && s[k] != '\n'; k++ {
					if s[k] == '(' {
						pDepth++
					} else if s[k] == ')' {
						pDepth--
						if pDepth == 0 {
							closeParen = k
							break
						}
					}
				}
				if closeParen > closeBracket+1 {
					b.WriteString(stripInlineMarkdown(s[linkStart+1 : closeBracket]))
					i = closeParen + 1
					continue
				}
			}
		}
		if (s[i] == '*' || s[i] == '~') && i+1 < len(s) && s[i+1] == s[i] {
			i += 2
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func extractAskBlockPreview(raw string) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var out []string
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "```") {
			lang := strings.ToLower(strings.TrimSpace(strings.TrimLeft(trimmed, "`")))
			if lang == "sailry-ask" || lang == "sailry-task-ask" {
				end := -1
				for j := i + 1; j < len(lines); j++ {
					if strings.HasPrefix(strings.TrimSpace(lines[j]), "```") {
						end = j
						break
					}
				}
				if end > i {
					var ask struct {
						Question string `json:"question"`
					}
					body := strings.TrimSpace(strings.Join(lines[i+1:end], "\n"))
					if json.Unmarshal([]byte(body), &ask) == nil && strings.TrimSpace(ask.Question) != "" {
						out = append(out, strings.TrimSpace(ask.Question))
					}
					i = end
					continue
				}
			}
		}
		out = append(out, lines[i])
	}
	return strings.Join(out, "\n")
}

func normalizePreviewText(raw string) string {
	s := strings.TrimSpace(stripInlineMarkdown(extractAskBlockPreview(raw)))
	if s == "" {
		return ""
	}
	return strings.Join(strings.Fields(s), " ")
}

func (p *controller) contactPreview(c *ui.Context, contact ContactView) string {
	if contact.SessionID != (protocol.SessionID{}) {
		if entry, ok := p.sessionPreviews[contact.SessionID]; ok && entry.text != "" {
			return entry.text
		}
	}
	if s := normalizePreviewText(contact.SessionTitle); s != "" && !strings.EqualFold(s, strings.TrimSpace(contact.Name)) {
		return s
	}
	if s := normalizePreviewText(contact.Description); s != "" {
		return s
	}
	return i18n.T(c, "bot_chat_start_hint")
}

func (p *controller) refreshSessionPreviews() {
	if p.closed || !p.connected() || p.services.PrepareOn == nil || p.services.ExecuteOn == nil || p.services.Async == nil || p.services.Post == nil {
		return
	}
	byNode := make(map[protocol.NodeID][]ContactView)
	reqFP := make(map[protocol.SessionID]string)
	for _, contact := range p.contacts {
		if contact.SessionID == (protocol.SessionID{}) {
			continue
		}
		if cached, ok := p.sessionPreviews[contact.SessionID]; ok && cached.fp == contact.SessionFP {
			continue
		}
		byNode[contact.Node] = append(byNode[contact.Node], contact)
		reqFP[contact.SessionID] = contact.SessionFP
	}
	if len(byNode) == 0 {
		return
	}
	services := p.services
	ctx := p.ctx
	services.Async(func() {
		fetched := make(map[protocol.SessionID]string)
		succeeded := make(map[protocol.SessionID]bool)
		for nodeID, list := range byNode {
			for start := 0; start < len(list); start += 8 {
				end := min(start+8, len(list))
				ids := make([]protocol.SessionID, 0, end-start)
				for _, ct := range list[start:end] {
					ids = append(ids, ct.SessionID)
				}
				req, err := services.PrepareOn(nodeID, protocol.Command{
					Kind: "read_activity",
					Data: &protocol.CommandReadActivityPayload{Sessions: ids},
				})
				if err != nil {
					continue
				}
				out, err := services.ExecuteOn(ctx, nodeID, req)
				if err != nil || out.Kind != "activity" {
					continue
				}
				for _, sid := range ids {
					succeeded[sid] = true
				}
				var previews []protocol.ActivityPreview
				switch v := out.Data.(type) {
				case []protocol.ActivityPreview:
					previews = v
				default:
					if raw, merr := json.Marshal(out.Data); merr == nil {
						_ = json.Unmarshal(raw, &previews)
					}
				}
				for _, item := range previews {
					if item.Text != nil {
						if txt := normalizePreviewText(*item.Text); txt != "" {
							fetched[item.Session] = txt
						}
					}
				}
			}
		}
		if len(succeeded) == 0 {
			return
		}
		services.Post(func(*ui.Context) {
			if p.closed {
				return
			}
			changed := false
			for sid := range succeeded {
				cur := p.sessionPreviews[sid]
				cur.fp = reqFP[sid]
				if txt, ok := fetched[sid]; ok && cur.text != txt {
					cur.text = txt
					changed = true
				}
				p.sessionPreviews[sid] = cur
			}
			if changed {
				p.invalidate()
			}
		})
	})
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

func (p *controller) renderSidebar(c *ui.Context) {
	pal := theme.Of(c)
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
				name := strings.ToLower(ct.Name)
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
				ui.Column(c.Key("empty")).FillWidth().Padding(32, 16).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, i18n.T(c, "bot_sidebar_empty")).FontSize(kit.RowFont).TextColor(pal.Foreground)
					ui.Text(c, i18n.T(c, "bot_sidebar_empty_hint")).FontSize(kit.RowFont).TextColor(pal.MutedForeground).TextAlign(ui.Center)
					kit.PrimaryBusy(c.Key("create-first"), i18n.T(c, "bot_contact_new_bot"), false, false).OnClick(openEditor("bot"))
				})
				return
			}
			if len(filtered) == 0 {
				ui.Column(c.Key("no-matches")).FillWidth().Padding(28, 16).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, i18n.T(c, "bot_sidebar_no_matches")).FontSize(kit.RowFont).TextColor(pal.MutedForeground)
					kit.Secondary(c.Key("reset-filter"), i18n.T(c, "bot_filter_clear")).OnClick(func() {
						p.sidebarQuery = ""
					})
				})
				return
			}
			for _, contact := range filtered {
				ct := contact
				selected := p.selectedKey == ct.Key && p.activeNode() == ct.Node
				var badge SidebarBadge
				for _, dec := range p.cfg.sidebarDecorators {
					b := dec(c, ct)
					badge.WaitingCount += b.WaitingCount
					badge.Running = badge.Running || b.Running
					badge.Failed = badge.Failed || b.Failed
					if b.Trailing != nil {
						badge.Trailing = b.Trailing
					}
				}
				rowKey := ct.Node.String() + "/" + ct.Key
				editLabel := i18n.T(c, "bot_contact_edit")
				deleteLabel := i18n.T(c, "bot_contact_delete")
				row := ui.ButtonBase(c.Key(rowKey)).Label(ct.Name).FillWidth().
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
					p.selectContact(ct.Node, ct.Key)
				})
				row.ContextMenu(func(m *ui.Menu) {
					if ct.ID != "" && p.services.OpenRosterEditor != nil {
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
					warnFg := pal.Foreground
					if pal.Dark {
						warnFg = pal.Background
					}
					ui.Box(c.Key("avatar-wrap")).Size(40, 40).Shrink(0).Children(func() {
						renderContactAvatar(c, ct, 40, motion)
						switch {
						case badge.Failed:
							ui.Box(c.Key("fail-badge")).Size(16, 16).Radius(8).
								Background(pal.Danger).Border(1.5, under).Center().
								Absolute().Top(-2).Right(-2).Children(func() {
								ui.Text(c.Key("t"), "!").FontSize(kit.CaptionFont).TextColor(pal.DangerForeground).SingleLine()
							})
						case badge.WaitingCount == 1:
							ui.Box(c.Key("wait-badge")).Height(18).Padding(0, 5).Radius(9).
								Background(pal.Warning).Border(1.5, under).Center().
								Absolute().Top(-4).Right(-4).Children(func() {
								ui.Text(c.Key("t"), i18n.T(c, "bot_badge_waiting")).FontSize(kit.CaptionFont).TextColor(warnFg).SingleLine()
							})
						case badge.WaitingCount > 1:
							countLabel := fmt.Sprintf("%d", badge.WaitingCount)
							if badge.WaitingCount > 99 {
								countLabel = "99+"
							}
							ui.Box(c.Key("wait-count-badge")).MinWidth(18).Height(18).Padding(0, 4).Radius(9).
								Background(pal.Warning).Border(1.5, under).Center().
								Absolute().Top(-4).Right(-4).Children(func() {
								ui.Text(c.Key("t"), countLabel).FontSize(kit.CaptionFont).FontFeatures("tnum").TextColor(warnFg).SingleLine()
							})
						case ct.Unread:
							ui.Box(c.Key("unread-badge")).Size(10, 10).Radius(5).
								Background(pal.Danger).Border(1.5, under).
								Absolute().Top(-1).Right(-1)
						case ct.Replying || badge.Running:
							ui.Box(c.Key("run-badge")).Size(10, 10).Radius(5).
								Background(pal.Primary).Border(1.5, under).
								Absolute().Bottom(-1).Right(-1)
						}
					})
					ui.Column(c.Key("meta")).Grow(1).MinWidth(0).Gap(kit.TitleGap).Children(func() {
						ui.Row(c.Key("top-line")).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c.Key("name"), ct.Name).FontSize(kit.RowFont).
								TextColor(pal.Foreground).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
							if ts := formatBotTimestamp(c, ct.LastActivity); ts != "" {
								ui.Text(c.Key("ts"), ts).FontSize(kit.CaptionFont).FontFeatures("tnum").TextColor(pal.MutedForeground).SingleLine().Shrink(0)
							}
							if badge.Trailing != nil {
								badge.Trailing(c)
							}
						})
						preview := p.contactPreview(c, ct)
						previewColor := pal.MutedForeground
						if ct.Unread {
							previewColor = pal.Foreground.Alpha(0.8)
						}
						ui.Row(c.Key("bottom-line")).FillWidth().AlignItems(ui.Center).Children(func() {
							ui.Text(c.Key("preview"), preview).FontSize(kit.RowFont).TextColor(previewColor).
								SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
						})
					})
				})
			}
		})
	})
}
