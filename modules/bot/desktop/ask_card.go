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
	p.configureDeskHistory(&spec, contact)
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

func renderBotAskOptionRow(c *ui.Context, key string, label func() string, selected, disabled func() bool, onClick func()) {
	row := ui.ButtonBase().Key(key).Label(label).Style(style.Width(style.Fill), style.Padding(10, 12), style.Gap(10), style.Align(style.Center), style.Cursor(style.CursorPointer), style.BorderWidth(1)).Disabled(disabled).AccessSelected(selected)
	row.Style(style.Dynamic(func() style.Attr {
		p := theme.Of(c)
		if selected() {
			return style.Of(style.Radius(p.Radius), style.Background(p.Primary.Alpha(0.08)), style.BorderColor(p.Primary))
		}
		if disabled() {
			return style.Of(style.Radius(p.Radius), style.BorderColor(p.Border))
		}
		return style.Of(style.Radius(p.Radius), style.BorderColor(p.Border), style.Hover(style.Background(p.Hover)))
	}))
	row.Children(func() {
		radio := ui.Box().Key("radio").Style(style.Width(16), style.Height(16), style.Radius(8), style.Shrink(0), style.Align(style.Center), style.Justify(style.Center))
		radio.Style(style.BorderWidth(1.5), style.BorderColor(func() style.Color {
			p := theme.Of(c)
			if selected() {
				return p.Primary
			}
			return p.MutedForeground.Alpha(0.5)
		})).Children(func() {
			ui.Show(selected, func() {
				ui.Box().Key("dot").Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(func() style.Color { return theme.Of(c).Primary }))
			})
		})
		ui.Text(label).Key("label").Style(style.FontSize(kit.RowFont), style.LineHeight(1.45), style.Grow(1), style.MinWidth(0), style.TextColor(func() style.Color { return theme.Of(c).Foreground }))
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
	card := ui.Column().Key("sailry-ask").Style(style.Width(style.Fill), style.Gap(8), style.Padding(12, 14), style.BorderWidth(1), style.Dynamic(func() style.Attr {
		p := theme.Of(c)
		return style.Of(style.Radius(p.RadiusLg), style.Background(p.Foreground.Alpha(0.03)), style.BorderColor(p.Border))
	}))
	chosen := ui.NewSignal("")
	selected := ui.NewSignal(-1)
	custom := ui.NewSignal("")
	label := func(key string) func() string {
		return func() string { return i18n.T(c, key) }
	}
	retired := false
	ui.OnCleanup(func() { retired = true })
	pending := ui.NewSignal(false)
	var attempt uint64
	canWrite := func() bool {
		return !retired && !pending.Get() && send != nil && (writable == nil || writable())
	}
	otherIdx := len(spec.Options)

	card.Children(func() {
		// Keep the Markdown and the editor mounted when the language, theme
		// or write permission changes. Only settlement replaces the controls.
		unanswered := func() bool { return chosen.Get() == "" }
		ui.Row().Key("head").Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Show(unanswered, func() {
				warning := func() style.Color { return theme.Of(c).Warning }
				ui.Icon(icons.TriangleAlert).Style(style.FontSize(14), style.TextColor(warning), style.Shrink(0))
				ui.Text(label("bot_ask_title")).Key("title").Style(style.FontSize(kit.RowFont), style.TextColor(warning), style.SingleLine(true))
			}, func() {
				ui.Icon(icons.Check).Style(style.FontSize(14), style.TextColor(func() style.Color { return theme.Of(c).Success }), style.Shrink(0))
				ui.Text(func() string { return i18n.T(c, "bot_ask_selected", "choice", chosen.Get()) }).Key("done").Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }), style.SingleLine(true), style.Ellipsis("…"))
			})
		})
		kit.Markdown(c, spec.Question, kit.MarkdownProps{Variant: kit.Chat}).Key("q").Style(style.Width(style.Fill))
		ui.Show(unanswered, func() {
			disabled := ui.NewMemo(func() bool { return !canWrite() })
			ui.Column().Key("opts").Style(style.Width(style.Fill), style.Gap(6), style.MarginTop(4)).Children(func() {
				for i, opt := range spec.Options {
					renderBotAskOptionRow(c, fmt.Sprintf("opt-%d", i), func() string { return opt }, func() bool { return selected.Get() == i }, disabled.Get, func() { selected.Set(i) })
				}
				other := func() bool { return selected.Get() == otherIdx }
				renderBotAskOptionRow(c, "opt-other", label("bot_ask_other"), other, disabled.Get, func() { selected.Set(otherIdx) })
				ui.Show(other, func() {
					placeholder := label("bot_ask_other_placeholder")
					ui.TextAreaBase(custom).Lines(2, 4).Key("other-input").Label(placeholder).Placeholder(placeholder).Style(style.Width(style.Fill), style.FontSize(kit.RowFont), style.Padding(8, 10), style.BorderWidth(1), style.Dynamic(func() style.Attr {
						p := theme.Of(c)
						return style.Of(style.PlaceholderColor(p.HeadingInk()), style.Radius(p.Radius), style.BorderColor(p.Border))
					})).Disabled(disabled.Get)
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
				cancelLabel, confirmLabel := label("bot_ask_cancel"), label("bot_ask_confirm")
				kit.SecondaryLook(c, ui.ButtonBase().Label(cancelLabel)).Key("cancel").Children(func() {
					ui.Text(cancelLabel).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
				}).Disabled(func() bool { return disabled.Get() || selected.Get() < 0 && strings.TrimSpace(custom.Get()) == "" }).OnClick(func() { selected.Set(-1); custom.Set("") })
				kit.PrimaryLook(c, ui.ButtonBase().Label(confirmLabel), false).Key("confirm").Disabled(func() bool { return disabled.Get() || finalAnswer() == "" }).Children(func() { ui.Text(confirmLabel).Style(style.FontSize(kit.RowFont), style.SingleLine(true)) }).OnClick(func() {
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
							kit.Toast(c, kit.Failed, i18n.T(c, "bot_ask_send_unavailable"))
						}
						pending.Set(false)
					}
					if !send(reply, settle) {
						settle(false)
					}
				})
			})
		})
	})
	return true
}
