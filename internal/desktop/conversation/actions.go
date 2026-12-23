package conversation

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Message actions. The buttons always show, as Kit's MessageFooter; the time
// shows while the pointer is over the footer, which alone reads its hover, so
// hovering rebuilds no more than that row.

// AnswerText is what Copy copies of a reply: its answer's text blocks.
func AnswerText(blocks []Block) string {
	var first string
	var rest strings.Builder
	for _, b := range blocks[AnswerFrom(blocks):] {
		if b.Kind != TextBlock || strings.TrimSpace(b.Text) == "" {
			continue
		}
		if first == "" {
			first = b.Text
			continue
		}
		if rest.Len() == 0 {
			rest.WriteString(first)
		}
		rest.WriteString("\n\n")
		rest.WriteString(b.Text)
	}
	if rest.Len() == 0 {
		return first
	}
	return rest.String()
}

// Resendable reports a run that can run again: one that failed, stopped or
// broke off.
func Resendable(st RunStatus) bool {
	return st == Failed || st == Interrupted || st == Cancelled
}

var citationURIEscaper = strings.NewReplacer("<", "%3C", ">", "%3E", "\\", "%5C", "\n", "%0A", "\r", "%0D")

// cited places turn-relative rune endpoints across all text blocks without
// changing canonical text, copy/export output or citation numbering.
func cited(blocks []Block, cites []Citation) []Block {
	if len(cites) == 0 {
		return blocks
	}
	last := -1
	for i := len(blocks) - 1; i >= 0; i-- {
		if blocks[i].Kind == TextBlock {
			last = i
			break
		}
	}
	if last < 0 {
		return blocks
	}
	out := blocks
	cloned := false
	offset := 0
	for i := range out {
		if out[i].Kind != TextBlock {
			continue
		}
		text := out[i].Text
		length := utf8.RuneCountInString(text)
		marks := map[int][]int{}
		for number, citation := range cites {
			position := -1
			switch {
			case citation.End < 0:
				// Negative endpoints encode entry starts as -(offset+1); zero
				// remains the existing model's unpositioned-source sentinel.
				start := -(citation.End + 1)
				if start >= offset && start < offset+length {
					position = start - offset
				}
			case citation.End > offset && citation.End <= offset+length:
				position = citation.End - offset
			case i == last && (citation.End == 0 || citation.End > offset+length):
				position = length
			}
			if position >= 0 {
				marks[position] = append(marks[position], number)
			}
		}
		if len(marks) > 0 {
			positions := make([]int, 0, len(marks))
			for position := range marks {
				positions = append(positions, position)
			}
			slices.Sort(positions)
			var result strings.Builder
			// Convert only requested rune offsets, walking each byte at most once.
			runeOffset, byteOffset := 0, 0
			for _, position := range positions {
				start := byteOffset
				if position == length {
					byteOffset = len(text)
				} else {
					for runeOffset < position {
						_, width := utf8.DecodeRuneInString(text[byteOffset:])
						byteOffset += width
						runeOffset++
					}
				}
				result.WriteString(text[start:byteOffset])
				for _, number := range marks[position] {
					uri := citationURIEscaper.Replace(cites[number].URI)
					fmt.Fprintf(&result, " [%d](<%s>)", number+1, uri)
				}
			}
			result.WriteString(text[byteOffset:])
			if !cloned {
				out = slices.Clone(blocks)
				cloned = true
			}
			out[i].Text = result.String()
		}
		offset += length
	}
	return out
}

// quiet gives a message's action the footer's lighter tone, the text's own
// while the pointer is on it.
func quiet(c *ui.Context, b ui.Element) ui.Element {
	p := theme.Of(c)
	return b.Style(st.TextColor(p.Description()), st.Hover(st.TextColor(p.Foreground)), st.Pressed(st.TextColor(p.Foreground)))
}

// A guidance input shares its parent's actions except for Edit.
func (s *State) turnControls(t *Turn) func() Controls {
	cache := s.cache
	if cache == nil || cache.controls == nil {
		return func() Controls { return t.Controls }
	}
	if t.ID == cache.id {
		return cache.controls
	}
	return func() Controls {
		ctl := cache.controls()
		ctl.NoEdit = true
		return ctl
	}
}

// footer is the ended run's row: Copy, Read aloud, the fork menu (Fork,
// Rewind, New worktree), Retry where the run can run again, the export
// menu (Markdown, HTML, Image), and the time it finished while the pointer
// is over the reply (over) or the row.
func (s *State) footer(c *ui.Context, t *Turn, over func() bool, actions Actions) {
	p := theme.Of(c)
	text := replyText(t)
	cache := s.cache
	currentText := func() string {
		if cache != nil && cache.pagedAnswer != nil {
			if i := ui.Untrack(cache.index); i >= 0 {
				return replyText(&cache.mount.turns[i])
			}
		}
		return text
	}
	session := s.renderSession
	row := ui.Row().Key("footer").Style(st.Width(st.Fill), st.Gap(8), st.Align(st.Center), st.TextColor(p.Description()))
	hover := ui.NewSignal(false)
	row.OnHover(hover.Set)
	hovered := func() bool { return over() || hover.Get() || row.FocusWithin() }
	row.Style(ui.LiveOpacity(func() float32 {
		if hovered() {
			return 1
		}
		return 0.55
	}))
	row.Children(func() {
		if text != "" {
			quiet(c, kit.IconButton(c, icons.Copy, i18n.T(c, "turn_copy"), 28, false)).OnClick(func() {
				s.copyText(c, currentText())
				kit.Copied(c)
			})
			reading := ui.NewMemo(func() bool {
				if cache != nil && cache.mount != nil {
					cache.mount.revision.Get()
				}
				if s.ReaderActive != nil {
					return s.ReaderActive(t.ID)
				}
				return s.reading == t.ID
			})
			ui.Dynamic(func() {
				icon, label := icons.Volume, "reader_read"
				if reading.Get() {
					icon, label = icons.Square, "reader_stop"
				}
				quiet(c, kit.IconButton(c, icon, i18n.T(c, label), 28, false)).OnClick(func() {
					if s.ReaderActive == nil {
						if s.reading == t.ID {
							s.reading = ""
						} else {
							s.reading = t.ID
						}
					}
					actions.Read(t.ID, currentText())
					s.NotifySession(session)
				})
			})
		}
		hidden, controls := s.hideTurnMenus, s.turnControls(t)
		ui.Dynamic(func() {
			ctl := controls()
			if !t.Reply.Notice {
				// A read-only session forks, rewinds and branches nothing.
				if !hidden && !ctl.ReadOnly {
					if ctl.Busy {
						ui.Row().Key("fork-busy").Style(st.Width(28), st.Height(28), st.Align(st.Center), st.Justify(st.Center)).Label(i18n.T(c, "chat_fork")).Role(ui.RoleStatus).
							Children(func() { kit.Loader(c, kit.IconFont) })
					} else {
						kit.MenuButton(c, "fork-"+t.ID, func(b ui.Element) {
							quiet(c, kit.IconLook(c, b, icons.Network, i18n.T(c, "chat_fork"), "", 28, false))
						}, func(m *kit.Menu) {
							if m.Item(i18n.T(c, "chat_fork")).Icon(icons.Network).Disabled(ctl.NoFork).Chosen() {
								actions.Fork(t.ID)
							}
							if m.Item(i18n.T(c, "chat_rewind")).Icon(icons.Undo).Disabled(ctl.NoRewind).Chosen() {
								s.AskRewind(session, t.ID)
							}
							if !ctl.HideWorktree && m.Item(i18n.T(c, "worktree_create")).Icon(icons.Plus).Disabled(ctl.NoWorktree).Chosen() {
								actions.Worktree(t.ID)
							}
						})
					}
				}
				if Resendable(t.Reply.Status) && (!ctl.ReadOnly || ctl.Retryable) {
					quiet(c, kit.IconButton(c, icons.RotateCw, i18n.T(c, "chat_retry"), 28, false)).OnClick(func() { actions.Retry(t.ID) })
				}
			}
			// The demo's conversations are in no file: it has no export menu.
			if !kit.Demo(c) && !hidden {
				exportMenu(c, "export-"+t.ID, t.ID, ctl.NoExport, actions)
			}
		})
		if !t.Reply.Finished.IsZero() {
			ui.Show(hovered, func() { ui.Text(t.Reply.Finished.Format("15:04")).Style(st.FontSize(kit.RowFont), st.SingleLine(true)) })
		}
		if s.replyFooter != nil && t.ID != "" && !t.Reply.Notice {
			s.replyFooter(c, t.ID, !t.Reply.Finished.IsZero())
		}
	})
}

// replyText keeps the answer of every exchange when guidance interrupted
// a task; work in a later segment does not hide an earlier answer from Copy.
func replyText(t *Turn) string {
	if len(t.Segments) == 0 {
		return AnswerText(t.Reply.Blocks)
	}
	var texts []string
	for index, segment := range t.Segments {
		end := len(t.Reply.Blocks)
		if index+1 < len(t.Segments) {
			end = t.Segments[index+1].From
		}
		if text := AnswerText(t.Reply.Blocks[segment.From:end]); text != "" {
			texts = append(texts, text)
		}
	}
	return strings.Join(texts, "\n\n")
}

// ExportSupported reports whether this system exports format.
func ExportSupported(format ExportFormat) bool {
	return format != ExportImage || runtime.GOOS == "darwin" || runtime.GOOS == "windows"
}

// exportMenu is the More menu exporting a turn ("" the conversation) as
// Markdown, HTML or an image; disabled while the Node does not answer.
func exportMenu(c *ui.Context, id, turn string, disabled bool, actions Actions) {
	kit.MenuButton(c, id, func(b ui.Element) {
		quiet(c, kit.IconLook(c, b, icons.EllipsisVertical, i18n.T(c, "more"), "", 28, false))
	}, func(m *kit.Menu) {
		for i, key := range []string{"conversation_export_markdown", "conversation_export_html", "conversation_export_image"} {
			if m.Item(i18n.T(c, key)).Disabled(disabled || !ExportSupported(ExportFormat(i))).Chosen() {
				actions.Export(turn, ExportFormat(i))
			}
		}
	})
}

// userFooter is under a user message, at the end: the time it was sent
// while the pointer is over the message (over) or the row, Expand or
// Collapse for a long message, Copy and Edit. The toggle shows whether the
// pointer is there or not, after the time so that it stays in place.
func (s *State) userFooter(c *ui.Context, t *Turn, over func() bool, fold userFold, actions Actions) {
	s.userFooterAligned(c, t, over, fold, actions, false)
}

func (s *State) userFooterAligned(c *ui.Context, t *Turn, over func() bool, fold userFold, actions Actions, alignStart bool) {
	p := theme.Of(c)
	justify := st.End
	if alignStart {
		justify = st.Start
	}
	row := ui.Row().Key("user-footer").Style(st.Width(st.Fill), st.Gap(8), st.Justify(justify), st.Align(st.Center)).Style(st.TextColor(p.Description()))
	hover := ui.NewSignal(false)
	row.OnHover(hover.Set)
	hovered := func() bool { return over() || hover.Get() || row.FocusWithin() }
	// Reflow may move the footer without crossing the line limit.
	if fold.long != nil {
		fold.long = ui.NewMemo(fold.long).Get
	}
	row.Style(ui.LiveOpacity(func() float32 {
		if t.Delivery != NoDelivery || hovered() || fold.long != nil && fold.long() {
			return 1
		}
		return 0
	}))
	row.Children(func() {
		if t.Delivery != NoDelivery {
			cache := s.cache
			ui.Text(func() string {
				delivery := t.Delivery
				if cache != nil && cache.delivery != nil && cache.id == t.ID {
					delivery = cache.delivery()
				}
				switch delivery {
				case Sending:
					return i18n.T(c, "turn_sending")
				case WaitingToStart:
					return i18n.T(c, "turn_queued")
				}
				return ""
			}).Style(st.FontSize(kit.RowFont), st.SingleLine(true))
		}
		if t.Delivery == NoDelivery && !t.Sent.IsZero() {
			ui.Show(hovered, func() { ui.Text(t.Sent.Format("15:04")).Style(st.FontSize(kit.RowFont), st.SingleLine(true)) })
		}
		session := s.renderSession
		if fold.long != nil {
			ui.Dynamic(func() {
				if !fold.long() {
					return
				}
				label, chevron := i18n.T(c, "message_expand"), icons.ChevronDown
				open := fold.open()
				if open {
					label, chevron = i18n.T(c, "message_collapse"), icons.ChevronUp
				}
				quiet(c, kit.GhostLook(c, ui.ButtonBase().Key("fold").Label(label).Expanded(open), false)).Style(st.Height(28), st.PaddingX(8), st.Gap(4)).Children(func() {
					ui.Text(label).Style(st.FontSize(kit.RowFont), st.SingleLine(true))
					ui.Icon(chevron).Style(st.FontSize(kit.IconFont))
				}).OnClick(func() { s.toggleFor(session, fold.key); s.notifyDisclosure(session, fold.key) })
			})
		}
		if t.User != "" {
			quiet(c, kit.IconButton(c, icons.Copy, i18n.T(c, "message_copy"), 28, false)).OnClick(func() {
				s.copyText(c, t.User)
				kit.Copied(c)
			})
		}
		// A read-only session has no Edit; elsewhere it is disabled while it
		// cannot apply or an editor is already open.
		if t.Delivery == NoDelivery && !alignStart {
			controls := s.turnControls(t)
			visible := ui.NewMemo(func() bool { return !controls().ReadOnly })
			ui.Dynamic(func() {
				if !visible.Get() {
					return
				}
				quiet(c, kit.IconButton(c, icons.Writing, i18n.T(c, "message_edit"), 28, t.Editing != nil)).
					Disabled(func() bool { return controls().NoEdit || t.Editing != nil }).OnClick(func() { actions.Edit(t.ID) })
			})
		}
	})
}

// confirmRewind asks before a rewind: the turn is kept, the later messages go
// and the files stay.
func (s *State) confirmRewind(c *ui.Context, m *sessionMount, turn string) {
	open := ui.NewSignal(true)
	kit.Confirm(c, open, func() kit.Confirmation {
		return kit.Confirmation{
			Title: i18n.T(c, "chat_rewind"), Message: i18n.T(c, "chat_rewind_confirm"), Buttons: []string{i18n.T(c, "interaction_cancel"), i18n.T(c, "chat_rewind_action")}, Default: 1, Destructive: []int{1},
		}
	}, func(answer int) {
		if s.rewind != turn || s.rewindOf != m.id {
			return
		}
		s.rewind, s.rewindOf = "", ""
		m.revision.Set(m.revision.Peek() + 1)
		if answer == 1 {
			m.actions.Rewind(turn)
		}
	})
}

// AskRewind opens the rewind confirmation for a turn of session.
func (s *State) AskRewind(session, turn string) {
	s.rewind, s.rewindOf = turn, session
	s.NotifySession(session)
}
