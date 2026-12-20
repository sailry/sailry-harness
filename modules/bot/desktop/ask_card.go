package botdesktop

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Each page or split owns its renderer and sender. Never look up a controller
// by Node: two windows can display the very same contact and session.
func (p *controller) mountDeskConversation(spec viewapi.ConversationSpec, contact string, pane bool) viewapi.Conversation {
	var mounted viewapi.Conversation
	closed := false
	node := spec.Node
	spec.MarkdownBlocks = map[string]func(*ui.Context, string, string) bool{
		"sailry-ask": func(c *ui.Context, session, code string) bool {
			id, err := protocol.ParseSessionID(session)
			if err != nil || id == (protocol.SessionID{}) || node == (protocol.NodeID{}) || contact == "" {
				return false
			}
			writable := func() bool {
				p.observe()
				if closed || p.closed || p.ctx.Err() != nil || !p.connected() || p.activeNode() != node || !pane && p.selectedKey != contact {
					return false
				}
				ct, ok := p.contactByKey[contact]
				s := p.sessions[id]
				return ok && ct.Node == node && ct.SessionID == id && s != nil && !s.Archived && p.deskRecipient(*s) == contact &&
					(spec.CanSend == nil || spec.CanSend()) && (spec.SendBlocked == nil || !spec.SendBlocked()) &&
					mounted.SelectedSession != nil && mounted.SelectedSession() == id && mounted.SendMessage != nil
			}
			return renderBotAskMarkdownBlock(c, code, writable, func(text string, settled func(bool)) bool {
				return p.currentAskRecipient(node, id, contact) && mounted.SendMessage(viewapi.SendMessageRequest{Text: text, OnSettled: settled})
			})
		},
	}
	mounted = p.services.MountConversation(spec)
	if closeMount := mounted.Close; closeMount != nil {
		mounted.Close = func() { closed = true; closeMount() }
	}
	return mounted
}

// A click can precede the next catalog sync. Recheck the current Node
// inventory once on submit, not for each button on every signal update.
func (p *controller) currentAskRecipient(node protocol.NodeID, id protocol.SessionID, contact string) bool {
	if p.services.Snapshot == nil {
		return false
	}
	snap, ok := p.services.Snapshot(node)
	if !ok || snap == nil || snap.Node != node {
		return false
	}
	current := p.sessions[id]
	if current == nil {
		return false
	}
	found := false
	for i := range snap.Sessions {
		s := &snap.Sessions[i]
		if s.ID == id {
			if found || s.Archived || s.CreationOrder != current.CreationOrder || p.deskRecipient(*s) != contact {
				return false
			}
			found = true
		} else if !s.Archived && s.CreationOrder >= current.CreationOrder && p.catalogDesk(s) != nil && p.deskRecipient(*s) == contact {
			return false
		}
	}
	return found
}

type botAskBlockSpec struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
}

func parseBotAskBlock(raw string) (botAskBlockSpec, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 16*1024 || trimmed[0] != '{' {
		return botAskBlockSpec{}, false
	}
	var spec botAskBlockSpec
	if json.Unmarshal([]byte(trimmed), &spec) != nil {
		return botAskBlockSpec{}, false
	}
	spec.Question = strings.TrimSpace(spec.Question)
	if spec.Question == "" {
		return botAskBlockSpec{}, false
	}
	cleanOpts := make([]string, 0, min(len(spec.Options), 6))
	for _, opt := range spec.Options {
		if len(cleanOpts) >= 6 {
			break
		}
		if s := strings.TrimSpace(opt); s != "" {
			cleanOpts = append(cleanOpts, s)
		}
	}
	spec.Options = cleanOpts
	return spec, true
}

func renderBotAskOptionRow(c *ui.Context, key, label string, selected, disabled bool, onClick func()) {
	pal := theme.Of(c)
	row := ui.ButtonBase().Key(key).Label(label).Style(style.Width(style.Fill), style.Padding(10, 12), style.Radius(pal.Radius), style.Gap(10), style.Align(style.Center), style.Cursor(style.CursorPointer)).Disabled(disabled).AccessSelected(selected)
	if selected {
		row.Style(style.Background(pal.Primary.Alpha(0.08)), style.BorderWidth(1), style.BorderColor(pal.Primary))
	} else {
		row.Style(style.BorderWidth(1), style.BorderColor(pal.Border))
		if !disabled {
			row.Style(style.Hover(style.Background(pal.Hover)))
		}
	}
	row.Children(func() {
		radio := ui.Box().Key("radio").Style(style.Width(16), style.Height(16), style.Radius(8), style.Shrink(0), style.Align(style.Center), style.Justify(style.Center))
		if selected {
			radio.Style(style.BorderWidth(1.5), style.BorderColor(pal.Primary)).Children(func() {
				ui.Box().Key("dot").Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(pal.Primary))
			})
		} else {
			radio.Style(style.BorderWidth(1.5), style.BorderColor(pal.MutedForeground.Alpha(0.5)))
		}
		ui.Text(label).Key("label").Style(style.FontSize(kit.RowFont), style.LineHeight(1.45), style.Grow(1), style.MinWidth(0), style.TextColor(pal.Foreground))
	}).OnClick(onClick)
}

// A Node alone never identifies a writable transcript. History and other
// surfaces without an exact sender keep the question readable but disabled.
func renderSessionAsk(c *ui.Context, code string, send func(string, func(bool)) bool) bool {
	return renderBotAskMarkdownBlock(c, code, nil, send)
}

func renderBotAskMarkdownBlock(c *ui.Context, raw string, writable func() bool, send func(string, func(bool)) bool) bool {
	spec, ok := parseBotAskBlock(raw)
	if !ok {
		return false
	}
	pal := theme.Of(c)

	card := ui.Column().Key("sailry-ask").Style(style.Width(style.Fill), style.Gap(8), style.Padding(12, 14), style.Radius(pal.RadiusLg), style.Background(pal.Foreground.Alpha(0.03)), style.BorderWidth(1), style.BorderColor(pal.Border))
	chosen := ui.NewSignal("")
	selected := ui.NewSignal(-1)
	custom := ui.NewSignal("")
	titleLabel := i18n.T(c, "bot_ask_title")
	otherLabel := i18n.T(c, "bot_ask_other")
	otherPlaceholder := i18n.T(c, "bot_ask_other_placeholder")
	confirmLabel := i18n.T(c, "bot_ask_confirm")
	cancelLabel := i18n.T(c, "bot_ask_cancel")
	unavailableMsg := i18n.T(c, "bot_ask_send_unavailable")
	retired := false
	ui.OnCleanup(func() { retired = true })
	pending := ui.NewSignal(false)
	var attempt uint64
	canWrite := func() bool {
		return !retired && !pending.Get() && send != nil && (writable == nil || writable())
	}
	otherIdx := len(spec.Options)

	card.Children(func() {
		ui.DynamicOn(chosen.Get, func(answer string) {
			isResolved := answer != ""
			ui.Row().Key("head").Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
				if isResolved {
					ui.Icon(icons.Check).Style(style.FontSize(14), style.TextColor(pal.Success), style.Shrink(0))
					ui.Text(i18n.T(c, "bot_ask_selected", "choice", answer)).Key("done").Style(style.FontSize(kit.RowFont), style.TextColor(pal.MutedForeground), style.SingleLine(true), style.Ellipsis("…"))
				} else {
					ui.Icon(icons.TriangleAlert).Style(style.FontSize(14), style.TextColor(pal.Warning), style.Shrink(0))
					ui.Text(titleLabel).Key("title").Style(style.FontSize(kit.RowFont), style.TextColor(pal.Warning), style.SingleLine(true))
				}
			})
			kit.Markdown(c, spec.Question, kit.MarkdownProps{Variant: kit.Chat}).Key("q").Style(style.Width(style.Fill))
			if !isResolved {
				ui.Column().Key("opts").Style(style.Width(style.Fill), style.Gap(6), style.MarginTop(4)).Children(func() {
					ui.Dynamic(func() {
						idx := selected.Get()
						for i, opt := range spec.Options {
							renderBotAskOptionRow(c, fmt.Sprintf("opt-%d", i), opt, idx == i, !canWrite(), func() { selected.Set(i) })
						}
						renderBotAskOptionRow(c, "opt-other", otherLabel, idx == otherIdx, !canWrite(), func() { selected.Set(otherIdx) })
					})
					ui.Show(func() bool { return selected.Get() == otherIdx }, func() {
						ui.TextAreaBase(custom).Lines(2, 4).Key("other-input").Label(otherPlaceholder).Placeholder(otherPlaceholder).Style(style.Width(style.Fill), style.PlaceholderColor(pal.HeadingInk()), style.FontSize(kit.RowFont), style.Padding(8, 10), style.Radius(pal.Radius), style.BorderWidth(1), style.BorderColor(pal.Border)).Disabled(func() bool { return !canWrite() })
					})
				})
				finalAnswer := func() string {
					idx := selected.Get()
					if idx == otherIdx {
						return strings.TrimSpace(custom.Get())
					}
					if idx >= 0 && idx < len(spec.Options) {
						return strings.TrimSpace(spec.Options[idx])
					}
					return ""
				}
				ui.Row().Key("actions").Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8), style.MarginTop(4)).Children(func() {
					kit.Secondary(c, cancelLabel).Key("cancel").Disabled(func() bool { return !canWrite() || selected.Get() < 0 && strings.TrimSpace(custom.Get()) == "" }).OnClick(func() { selected.Set(-1); custom.Set("") })
					kit.Primary(c, confirmLabel, false).Key("confirm").Disabled(func() bool { return !canWrite() || finalAnswer() == "" }).Children(func() { ui.Text(confirmLabel).Style(style.FontSize(kit.RowFont), style.SingleLine(true)) }).OnClick(func() {
						if !canWrite() || chosen.Peek() != "" {
							return
						}
						reply := finalAnswer()
						if reply == "" {
							return
						}
						// Acceptance only queues a send. Keep the answer editable on
						// failure and ignore duplicate or retired completions.
						attempt++
						current := attempt
						pending.Set(true)
						settle := func(ok bool) {
							if retired || current != attempt || !pending.Peek() {
								return
							}
							if ok {
								chosen.Set(reply)
							} else {
								kit.Toast(c, kit.Failed, unavailableMsg)
							}
							pending.Set(false)
						}
						if !send(reply, settle) {
							settle(false)
						}
					})
				})
			}
		})
	})
	return true
}
