//go:build !mygo1

package composer

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The queue strip over the input surface: the messages sent while a reply
// runs, each with Edit, Send now and Remove, dragged by its handle to another
// place; Edit opens the message in an editor in the strip with Cancel and
// Save. A message whose guidance is pending shows the loader in the handle's
// place and Withdraw, with Edit and Remove disabled, and Send now too unless
// the guidance is aimed at the turn taking guidance now. A message still on
// its way to the queue is a last row whose actions are all disabled. Every
// row starts with the same slot (queueLead), so the labels share one edge. A child
// session's strip is read-only: Read opens the text with Copy, Close and
// Remove, and nothing is sent ahead or dragged (live/queue/render.rs). Rows
// fade in and out where the strip's own motion takes them. One message is its
// row alone; from two, the strip's first row counts the messages and folds
// the rest away; it is folded until the user unfolds it, for each
// conversation's composer. The strip lists queued input only: a row says
// nothing about why it waits, and background results held back from
// delivery are not rows (AGENTS.md, Removed UI).

// queueState is the strip's: the message edited and its draft.
type queueState struct {
	generation      uint64
	revision        uint64
	loading, saving bool
	editing         string
	text            string
	original        string
}

// trayMotion is how the tray comes, goes and changes height, in Kit's normal
// duration: its lower edge stays on the surface while its upper edge rises or
// falls, so it comes out from behind the surface and goes back there, fading.
// It is the strip's one change of size; what is inside moves with it.
var trayMotion = ui.ElementTransition{
	Duration: 180 * time.Millisecond,
	Ease:     ui.CubicBezier(0.2, 0, 0, 1),
	Enter:    &ui.Motion{Collapse: true, YPercent: 100, Opacity: 0},
	Exit:     &ui.Motion{Collapse: true, YPercent: 100, Opacity: 0},
}

// queueFade is how the header, the rows' body and the rows the strip lays
// out itself come and go: fading in place, carried by the tray. A part the
// layout moves inside the tray, as the body under a header appearing, moves
// in step with the tray's height, so it holds still on the screen where
// nothing else moves it.
var queueFade = ui.ElementTransition{
	Duration: trayMotion.Duration,
	Ease:     trayMotion.Ease,
	Position: true,
	Colors:   true,
	Enter:    &ui.Motion{Opacity: 0},
	Exit:     &ui.Motion{Opacity: 0},
}

// queueLabel is a row's text: a continuation's marker, a notice's title,
// the compaction's, the preview, or the names of its files.
func queueLabel(c *ui.Context, q Queued) string {
	switch {
	case q.Marker != nil:
		if label := q.Marker.in(c); label != "" {
			return label
		}
		return i18n.T(c, "turn_continued")
	case q.Notice:
		return i18n.T(c, "background_notice_title")
	case q.Compaction:
		return i18n.T(c, "chat_compact")
	case q.Text == "" && len(q.Attachments) > 0:
		return i18n.T(c, "chat_attachment_count", "count", len(q.Attachments))
	}
	return q.Text
}

// noticeTray renders a status strip cleanly above the composer surface (or
// above the queue tray when both are visible) with an 8 DIP gap so its tinted
// fill never tucks behind or bleeds through the frosted composer box.
func (s *State) noticeTray(c *ui.Context, ctx *Context) {
	p := theme.Of(c)
	const gap float32 = 8
	shown := ctx.Notice != nil && !ctx.inlineModelHint() && strings.TrimSpace(ctx.Notice.Text) != ""
	queueShown := len(ctx.Queue) > 0 || s.queue.editing != "" || ctx.Outgoing != nil
	inset := float32(18)
	if queueShown {
		inset = 26
	}
	room := func() float32 {
		if h := s.noticeBox.Bounds(c).H; h > 0 {
			return h + gap
		}
		return 0
	}
	ui.Column(c.Key("notice-slot")).FillWidth().Children(func() {
		reserve := ui.Box(c.Key("notice-room")).FillWidth()
		var held float32
		if shown {
			held = reserve.Jump("room", room())
		} else {
			held = reserve.AnimateTo("room", 0, ui.Animation{Duration: trayMotion.Duration, Ease: trayMotion.Ease})
		}
		reserve.Height(held)
		ui.Column(c.Key("notice-edge")).FillWidth().Height(0).Children(func() {
			if !shown {
				return
			}
			notice := ctx.Notice
			fill := surfaceFill(p)
			borderColor := p.Border
			textColor := p.MutedForeground
			if !p.Dark {
				fill = fill.Alpha(0.5)
			}
			if notice.Warning {
				wash, ink := float32(0.12), float32(0.45)
				if p.Dark {
					wash, ink = 0.16, 0.2
				}
				fill = p.Warning.Alpha(wash)
				borderColor = p.Warning.Alpha(0.28)
				textColor = p.Warning.Mix(p.Foreground, ink)
			}
			tray := ui.Column(c.Key("notice")).Absolute().Left(inset).Right(inset).Bottom(gap)
			tray = kit.Frost(c, tray.Padding(4).Radius(p.RadiusLg).Border(1, borderColor), fill, kit.SurfaceTint)
			tray.Bind(&s.noticeBox).Label(notice.Text).Transition(trayMotion).DrawOver(func(*ui.Painter, ui.Rect) {
				if d := room() - held; d > 0.5 || d < -0.5 {
					c.Invalidate()
				}
			}).Children(func() {
				row := ui.Row(c.Key("notice-row")).FillWidth().MinWidth(0).Height(32).Gap(8).AlignItems(ui.Center)
				row.PaddingX(10).Children(func() {
					if notice.Warning {
						ui.Box(c.Key("icon")).Size(20, 20).Center().Shrink(0).Children(func() {
							ui.Icon(c, icons.TriangleAlert).FontSize(14).TextColor(textColor)
						})
					}
					ui.Text(c.Key("msg"), notice.Text).FontSize(kit.RowFont).TextColor(textColor).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
					if notice.ActionLabel != "" && notice.OnAction != nil {
						btn := ui.ButtonBase(c.Key("action")).Label(notice.ActionLabel).Height(24).PaddingX(10).Radius(p.RadiusLg).
							Cursor(ui.CursorPointer).Center().Shrink(0).FocusRingColor(p.Ring)
						if notice.Warning {
							alpha := float32(0.14)
							switch {
							case btn.Pressed():
								alpha = 0.32
							case btn.Hovered() || btn.FocusVisible():
								alpha = 0.24
							}
							btn.Background(p.Warning.Alpha(alpha))
						} else if btn.Hovered() || btn.FocusVisible() {
							btn.Background(p.Hover)
						}
						btn.Children(func() {
							ui.Text(c, notice.ActionLabel).FontSize(kit.CaptionFont).TextColor(textColor).SingleLine()
						}).OnClick(notice.OnAction)
					}
				})
			})
		})
	})
}

// queueTray is 8 in from the surface's sides, padding 4, the top corners
// rounded 2xl, a step lighter than the surface in a light theme, its lower
// edge tucked a corner's radius behind the surface so no gap shows beside
// the surface's rounded corners. One message waiting is its row alone, with
// its actions. From two, the header naming how many wait, which folds the
// tray to that one row and unfolds it again, then a hairline and the rows,
// scrolling past 132 DIPs, or the editor of one of them. The tray is folded
// until the user unfolds it (State.queueOpen), and unfolded whatever that
// says while a message is edited, so an editor and its draft are never
// hidden.
//
// The tray hangs from the surface's edge (queue-edge), which stays where it
// is as the dock grows and shrinks above the surface, so the tray's lower
// edge holds still as it comes, goes or changes height, and a tray going
// leaves from where it showed. Taken out of the flow for that, it takes its
// room in the dock as the room above the edge (queue-room), as tall as the
// tray showed last frame; a frame drawn with less room asks for the next.
// The tray gone, the room closes over the tray's own duration and curve, as
// the tray's copy goes, rather than at once: the transcript resting on the
// dock follows it down instead of jumping.
func (s *State) queueTray(c *ui.Context, ctx *Context, actions Actions) {
	q := &s.queue
	if q.editing != "" && !queued(ctx, q.editing) {
		q.editing = "" // sent or removed meanwhile
	}
	p := theme.Of(c)
	r := p.Radius2xl()
	// The tray tucks behind the composer; a child session has none, so
	// its tray is closed below too.
	below, tuck := float32(0), r
	if ctx.Child {
		below, tuck = r, 0
	}
	shown := len(ctx.Queue) > 0 || q.editing != "" || ctx.Outgoing != nil
	room := func() float32 { return max(s.queueBox.Bounds(c).H-tuck, 0) }
	ui.Column(c.Key("queue-slot")).FillWidth().Children(func() {
		reserve := ui.Box(c.Key("queue-room")).FillWidth()
		var held float32
		if shown {
			held = reserve.Jump("room", room())
		} else {
			held = reserve.AnimateTo("room", 0, ui.Animation{Duration: trayMotion.Duration, Ease: trayMotion.Ease})
		}
		reserve.Height(held)
		ui.Column(c.Key("queue-edge")).FillWidth().Height(tuck).Margin(0, 0, -tuck, 0).Children(func() {
			if !shown {
				return
			}
			// The tray and the neutral input overlap. Tint only the tray,
			// including its single-message and editing states.
			tint := float32(0.10)
			if p.Dark {
				tint = 0.18
			}
			fill := p.Primary.Alpha(tint).Over(p.Sidebar)
			folds := waiting(ctx) > 1
			open := !folds || s.queueOpen || q.editing != ""
			tray := ui.Column(c.Key("queue")).Absolute().Left(16).Right(16).Bottom(0).Padding(4, 4, 4+tuck, 4).Radius(r, r, below, below)
			kit.Frost(c, tray, fill, kit.SurfaceTint).Bind(&s.queueBox).Label(i18n.T(c, "queue_count", "count", len(ctx.Queue))).
				Transition(trayMotion).DrawOver(func(*ui.Painter, ui.Rect) {
				if d := room() - held; d > 0.5 || d < -0.5 {
					c.Invalidate()
				}
			}).Children(func() {
				if folds {
					s.queueHeader(c, ctx, open)
				}
				if !open {
					return
				}
				// The hairline 4 under the header, then the rows 4 under
				// it; without a header, the rows alone.
				body := ui.Column(c.Key("queue-body")).FillWidth().Shrink(0).Gap(4).Transition(queueFade)
				if folds {
					body.Padding(4, 0, 0, 0)
				}
				body.Children(func() {
					if folds {
						ui.Divider(c.Key("queue-line")).Background(p.Primary.Alpha(0.18))
					}
					if q.editing != "" {
						s.queueEditor(c, ctx, actions)
						return
					}
					s.queueList(c, ctx, actions)
				})
			})
		})
	})
}

// waiting is how many messages the tray lists: the queue's, and the one on
// its way to it.
func waiting(ctx *Context) int {
	n := len(ctx.Queue)
	if ctx.Outgoing != nil {
		n++
	}
	return n
}

// queueHeader is the tray's first row, as high as a message's and quieter:
// a chevron in the rows' leading slot, pointing right while the tray is
// folded and down while it is unfolded, then the number of messages waiting,
// both muted. The whole row is the disclosure, as the transcript's: a click,
// Enter or Space folds and unfolds the rows. It takes no fold while a
// message is edited.
func (s *State) queueHeader(c *ui.Context, ctx *Context, open bool) {
	p := theme.Of(c)
	label := count(c, "queue_messages_one", "queue_messages_count", waiting(ctx))
	editing := s.queue.editing != ""
	t := ui.ButtonBase(c.Key("queue-header")).Label(label).Expanded(open).Disabled(editing).FillWidth().MinWidth(0).Height(32).
		PaddingX(8).Gap(8).Radius(p.Radius2xl()).Shrink(0).Justify(ui.Start).AlignItems(ui.Center).TextColor(p.MutedForeground).Transition(queueFade)
	if !editing {
		t.Cursor(ui.CursorPointer)
		if t.Hovered() || t.FocusVisible() {
			t.Background(p.Hover)
		}
	}
	chevron := icons.ChevronRight
	if open {
		chevron = icons.ChevronDown
	}
	t.Children(func() {
		queueLead(c, false, chevron)
		ui.Text(c, label).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0).TextColor(p.MutedForeground)
	}).OnClick(func() { s.queueOpen = !s.queueOpen })
}

// queueList is the tray's rows, scrolling past 132 DIPs, moving in step with
// the tray as the hairline over them comes or goes.
func (s *State) queueList(c *ui.Context, ctx *Context, actions Actions) {
	ui.Scroll(c.Key("queue-list")).FillWidth().MaxHeight(132).Gap(4).Transition(queueFade).Children(func() {
		if ctx.Child {
			// Nothing is reordered from a child's strip.
			for _, item := range ctx.Queue {
				s.queueRow(c, ctx, actions, item, func() {})
			}
		} else if len(ctx.Queue) > 0 {
			// Dragged by the handle into another place: the move goes
			// to the conversation, before the message now after it.
			list := slices.Clone(ctx.Queue)
			kit.SortableList(c, &list, func(q Queued) string { return q.ID }, kit.SortableListProps{
				Gap: 4, Handle: i18n.T(c, "queue_drag"), Disabled: queueBlocked(ctx),
				OnMove: func(_, to int) { actions.MoveQueued(list[to].ID, after(list, list[to].ID)) },
			}, func(item Queued, handle func()) { s.queueRow(c, ctx, actions, item, handle) })
		}
		if ctx.Outgoing != nil {
			s.outgoingRow(c, *ctx.Outgoing)
		}
	})
}

// promotable is the first message Enter in an empty draft sends: not a notice
// or a compaction, and not already guiding; "" for none, or while read-only.
func promotable(ctx *Context) string {
	if ctx.Readonly {
		return ""
	}
	for _, q := range ctx.Queue {
		if !q.Notice && !q.Compaction && !q.Guided {
			return q.ID
		}
	}
	return ""
}

func queued(ctx *Context, id string) bool {
	for _, q := range ctx.Queue {
		if q.ID == id {
			return true
		}
	}
	return false
}

// queueBlocked reports whether the strip's actions are held: the composer is
// read-only, or a child session's Node is away.
func queueBlocked(ctx *Context) bool {
	if ctx.Child {
		return !ctx.Activity.Connected
	}
	return ctx.Readonly
}

// queueSmall is a row's action: a small round ghost icon button.
func queueSmall(c *ui.Context, key string, icon *ui.SVG, tip string, disabled bool, fn func()) {
	kit.IconButton(c.Key(key), icon, tip, 24, false).Radius(12).Disabled(disabled).OnClick(fn)
}

// queueLead is a row's leading slot, 24 square as the drag handle is: the
// loader while the row is being taken, or the muted icon of what the row is.
// No row leaves it empty.
func queueLead(c *ui.Context, loading bool, icon *ui.SVG) {
	ui.Box(c.Key("lead")).Size(24, 24).Center().Shrink(0).Children(func() {
		if loading {
			kit.Loader(c, 14)
			return
		}
		ui.Icon(c, icon).FontSize(14).TextColor(theme.Of(c).MutedForeground)
	})
}

// queueRow is 32 high, rounded 2xl: the leading slot, the label, a file icon
// when it carries files, then its actions; small round ghost buttons. The
// slot is the drag handle (SortableList's, dimmed while read-only) on a row
// that can be moved: a message or a compaction outside a child session. A
// row that cannot shows its state there: the loader while its guidance is
// pending or, on a background notice, while it is the next to be delivered;
// otherwise the muted icon of its kind, the background command's for a
// notice, which is delivered in its own order. A child session's row has
// Read in Edit's place and no Send now.
func (s *State) queueRow(c *ui.Context, ctx *Context, actions Actions, item Queued, handle func()) {
	p := theme.Of(c)
	label := queueLabel(c, item)
	blocked := queueBlocked(ctx)
	row := ui.Row(c.Key(item.ID)).FillWidth().MinWidth(0).Height(32).PaddingX(8).Gap(8).Radius(p.Radius2xl()).
		AlignItems(ui.Center).Shrink(0).Label(label).Transition(queueFade)
	if row.Hovered() {
		row.Background(p.Hover)
	}
	row.Children(func() {
		switch {
		case item.Guided:
			queueLead(c, true, nil)
		case item.Notice:
			queueLead(c, ctx.Queue[0].ID == item.ID, icons.Terminal)
		case !ctx.Child:
			handle()
		case item.Compaction:
			queueLead(c, false, icons.Minimize)
		default:
			queueLead(c, false, icons.Chat)
		}
		if item.Marker != nil && strings.TrimSpace(item.Summary) != "" {
			ui.Text(c.Key("label"), label).FontSize(kit.RowFont).SingleLine().Shrink(0)
			ui.Text(c.Key("summary"), strings.TrimSpace(item.Summary)).FontSize(kit.RowFont).TextColor(p.MutedForeground).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
		} else {
			ui.Text(c, label).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0)
		}
		if len(item.Attachments) > 0 {
			ui.Icon(c, icons.File).FontSize(16).Shrink(0)
		}
		if !item.Notice && !item.Compaction {
			icon, tip := icons.Replace, "queue_edit"
			if ctx.Child {
				icon, tip = icons.FileText, "queue_read"
			}
			queueSmall(c, "edit", icon, i18n.T(c, tip), blocked || item.Guided, func() {
				s.queue = queueState{editing: item.ID, text: item.Text, original: item.Text, revision: item.Revision, generation: s.queue.generation + 1}
				s.loadQueued(item)
			})
		}
		if item.Guided {
			queueSmall(c, "withdraw", icons.Undo, i18n.T(c, "queue_withdraw"), blocked, func() { actions.WithdrawGuidance(item.ID) })
		}
		if !item.Notice && !ctx.Child && !item.Guided {
			queueSmall(c, "send", icons.ArrowUp, i18n.T(c, "queue_send_now"), blocked, func() { actions.SendQueued(item.ID) })
		}
		queueSmall(c, "delete", icons.Delete, i18n.T(c, "queue_delete"), blocked || item.Guided, func() { actions.RemoveQueued(item.ID) })
	})
}

// outgoingRow is the message on its way to the queue: the loader in the
// leading slot, its label, and Edit, Send now and Remove, all disabled until
// the Node lists it (queue-outgoing).
func (s *State) outgoingRow(c *ui.Context, item Queued) {
	p := theme.Of(c)
	label := queueLabel(c, item)
	ui.Row(c.Key("outgoing")).FillWidth().MinWidth(0).Height(32).PaddingX(8).Gap(8).Radius(p.Radius2xl()).
		AlignItems(ui.Center).Shrink(0).Label(label).Transition(queueFade).Children(func() {
		queueLead(c, true, nil)
		ui.Text(c, label).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0).TextColor(p.MutedForeground)
		if len(item.Attachments) > 0 {
			ui.Icon(c, icons.File).FontSize(16).Shrink(0)
		}
		queueSmall(c, "edit", icons.Replace, i18n.T(c, "queue_edit"), true, func() {})
		if !item.Guided {
			queueSmall(c, "send", icons.ArrowUp, i18n.T(c, "queue_send_now"), true, func() {})
		}
		queueSmall(c, "delete", icons.Delete, i18n.T(c, "queue_delete"), true, func() {})
	})
}

func (s *State) loadQueued(item Queued) {
	if item.Load == nil {
		return
	}
	q := &s.queue
	generation := q.generation
	q.loading = true
	item.Load(func(text string, ok bool) {
		if q.editing != item.ID || q.generation != generation {
			return
		}
		q.loading = false
		if ok {
			q.text = text
		}
	})
}

// after is the ID of the message after id, "" at the end.
func after(list []Queued, id string) string {
	for i, q := range list {
		if q.ID == id && i+1 < len(list) {
			return list[i+1].ID
		}
	}
	return ""
}

// queueEditor is the message in a text area, then Reload when the queued
// message changed meanwhile, Cancel and Save, then the message's files as the
// draft's cards, without their actions, at the text's inset. Enter saves,
// Shift+Enter breaks the line, Escape cancels (the conversation's Escape
// order, State.Escape). A child session's is read-only: the text, then Copy,
// Close and Remove.
func (s *State) queueEditor(c *ui.Context, ctx *Context, actions Actions) {
	p := theme.Of(c)
	q := &s.queue
	var item Queued
	for _, x := range ctx.Queue {
		if x.ID == q.editing {
			item = x
		}
	}
	changed := item.Text != q.original || item.Revision != q.revision
	empty := strings.TrimSpace(q.text) == "" && len(item.Attachments) == 0
	save := func() {
		if changed || empty || q.loading || q.saving {
			return
		}
		if item.Save != nil {
			q.saving = true
			id, generation, text := q.editing, q.generation, strings.TrimSpace(q.text)
			item.Save(text, func(ok bool) {
				if q.editing != id || q.generation != generation {
					return
				}
				q.saving = false
				if ok && strings.TrimSpace(q.text) == text {
					*q = queueState{generation: generation}
				}
			})
		} else {
			actions.SaveQueued(q.editing, strings.TrimSpace(q.text))
			*q = queueState{generation: q.generation}
		}
	}
	ui.Column(c.Key("queue-editor")).FillWidth().Padding(4).Gap(8).Children(func() {
		name := "queue_edit"
		if ctx.Child {
			name = "queue_read"
		}
		area := ui.TextAreaBase(c.Key("queue-input"), &q.text).Label(i18n.T(c, name)).Lines(1, 6).FontSize(14).
			LineHeight(1.5).TextColor(p.Foreground).Padding(4).AutoFocus().Disabled(q.loading || q.saving).ReadOnly(ctx.Child)
		composing := area.Composing() // the callback runs after this pass
		area.OnTextKey(func(k ui.TextKey) bool {
			if k.Key == ui.KeyEnter && k.Mods == 0 && !composing && !ctx.Child {
				save()
				return true
			}
			return false
		})
		// One row: the message's files at the text's inset, scrolling in
		// the room they have, then the actions at the end.
		ui.Row(c.Key("queue-actions")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			if len(item.Attachments) > 0 {
				s.strip(c.Key("queue-attachments"), item.Attachments, nil).Shrink(1).MinWidth(0).PaddingX(4)
			}
			ui.Spacer(c)
			button := func(key, label string) ui.Element {
				return kit.Ghost(c.Key(key), label, false).Height(28).PaddingX(12).Radius(14).Border(1, p.Border).
					Children(func() { ui.Text(c, label).FontSize(kit.RowFont) })
			}
			if ctx.Child {
				kit.IconButton(c.Key("copy"), icons.Copy, i18n.T(c, "message_copy"), 28, false).Radius(14).Disabled(q.loading).
					OnClick(func() {
						c.WriteClipboard(q.text)
						kit.Copied(c)
					})
				button("close", i18n.T(c, "close")).OnClick(func() { *q = queueState{generation: q.generation + 1} })
				id := q.editing
				kit.IconButton(c.Key("remove"), icons.Delete, i18n.T(c, "queue_delete"), 28, false).Radius(14).
					Disabled(queueBlocked(ctx) || changed).OnClick(func() {
					*q = queueState{generation: q.generation + 1}
					actions.RemoveQueued(id)
				})
				return
			}
			if changed {
				reload := button("reload", i18n.T(c, "queue_reload"))
				kit.Tooltip(c, reload, i18n.T(c, "queue_reload_draft"))
				reload.OnClick(func() {
					q.text, q.original = item.Text, item.Text
					q.revision = item.Revision
					s.loadQueued(item)
				})
			}
			button("cancel", i18n.T(c, "settings_cancel")).OnClick(func() { *q = queueState{generation: q.generation + 1} })
			kit.PrimaryBusy(c.Key("save"), i18n.T(c, "queue_save"), changed || empty || q.loading, q.saving).Height(28).Radius(14).OnClick(save)
		})
	})
}
