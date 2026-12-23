package composer

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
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

// Keep the slot mounted while its contents come and go. Its animated height
// reserves exactly the space above the composer, including during an exit.
var trayMotion = ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.CubicBezier(.2, 0, 0, 1)}
var trayHeight = ui.Animate(&ui.Transition{Animation: trayMotion, Height: true})
var trayFade = style.Of(ui.Animate(&ui.Transition{Animation: trayMotion, Opacity: true, Pose: true}),
	style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)))
var queueFade = style.Of(ui.Animate(&ui.Transition{Animation: trayMotion, Position: true, Colors: true, Opacity: true}),
	style.Enter(style.Opacity(0)), style.Exit(style.Opacity(0)))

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
	const gap float32 = 8
	type presentation struct {
		Text, ActionLabel string
		Warning           bool
	}
	shown := ui.NewMemo(func() presentation {
		s.observe(NoticePart)
		n := ctx.Notice
		if n == nil || n.ModelHint || strings.TrimSpace(n.Text) == "" {
			return presentation{}
		}
		v := presentation{Text: n.Text, Warning: n.Warning}
		if n.OnAction != nil {
			v.ActionLabel = n.ActionLabel
		}
		return v
	})
	inset := func() float32 {
		s.observe(QueuePart)
		if len(ctx.Queue) > 0 || s.queue.editing != "" || ctx.Outgoing != nil {
			return 26
		}
		return 18
	}
	ui.Column().Key("notice-slot").Style(style.Width(style.Fill), style.PaddingX(inset), trayHeight).Children(func() {
		ui.Dynamic(func() {
			notice := shown.Get()
			if notice.Text == "" {
				return
			}
			p := theme.Of(c)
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
			tray := ui.Column().Key("notice").Style(style.Width(style.Fill), style.MarginBottom(gap), style.Padding(4), style.Radius(p.RadiusLg), style.BorderWidth(1), style.BorderColor(borderColor), trayFade)
			s.noticeBox = kit.Frost(c, tray, fill, kit.SurfaceTint)
			tray.Label(notice.Text).Children(func() {
				row := ui.Row().Key("notice-row").Style(style.Width(style.Fill), style.MinWidth(0), style.Height(32), style.Gap(8), style.Align(style.Center))
				row.Style(style.PaddingX(10)).Children(func() {
					if notice.Warning {
						ui.Box().Key("icon").Style(style.Size(20), style.Align(style.Center), style.Justify(style.Center), style.Shrink(0)).Children(func() {
							ui.Icon(icons.TriangleAlert).Style(style.FontSize(14), style.TextColor(textColor))
						})
					}
					ui.Text(notice.Text).Style(style.FontSize(kit.RowFont), style.TextColor(textColor), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0))
					if notice.ActionLabel != "" {
						btn := ui.ButtonBase().Key("action").Label(notice.ActionLabel).Style(style.Height(24), style.PaddingX(10), style.Radius(p.RadiusLg), style.Cursor(style.CursorPointer), style.Align(style.Center), style.Justify(style.Center), style.Shrink(0)).FocusRingColor(p.Ring)
						if notice.Warning {
							active := style.Background(p.Warning.Alpha(.24))
							btn.Style(style.Background(p.Warning.Alpha(.14)), style.Hover(active), style.FocusVisible(active), style.Pressed(style.Background(p.Warning.Alpha(.32))))
						} else {
							btn.Style(style.Hover(style.Background(p.Hover)), style.FocusVisible(style.Background(p.Hover)))
						}
						btn.Children(func() {
							ui.Text(notice.ActionLabel).Style(style.FontSize(kit.CaptionFont), style.TextColor(textColor), style.SingleLine(true))
						}).OnClick(func() {
							if n := ctx.Notice; n != nil && n.OnAction != nil {
								n.OnAction()
							}
						})
					}
				})
			})
		})
	})
}

// Snapshot display values, not the host's mutable slice or its per-update
// callbacks. The native editor owns its text between loads. An unchanged
// refresh must leave its selection, the drag handles and the row fades alone.
func (s *State) queueBody(c *ui.Context, ctx *Context, draw func()) {
	type row struct {
		id, label, summary string
		revision           uint64
		files              int
		marker, notice     bool
		compaction, guided bool
	}
	type layout struct {
		state                queueState
		open, child, blocked bool
		folds, outgoing      bool
	}
	type body struct {
		layout
		rows []row
	}
	key := ui.NewMemoFunc(func() body {
		s.observe(QueuePart)
		b := body{layout: layout{state: s.queue, open: s.queueOpen, child: ctx.Child, blocked: queueBlocked(ctx), folds: waiting(ctx) > 1}}
		b.state.text = ""
		if b.folds && !b.open && b.state.editing == "" {
			return b
		}
		add := func(item Queued) {
			b.rows = append(b.rows, row{item.ID, queueLabel(c, item), item.Summary, item.Revision, len(item.Attachments), item.Marker != nil, item.Notice, item.Compaction, item.Guided})
		}
		if b.state.editing != "" {
			if item := queuedItem(ctx, b.state.editing); item != nil {
				add(*item)
			}
			return b
		}
		b.rows = make([]row, 0, waiting(ctx))
		for _, item := range ctx.Queue {
			add(item)
		}
		if ctx.Outgoing != nil {
			b.outgoing = true
			add(*ctx.Outgoing)
		}
		return b
	}, func(a, b body) bool { return a.layout == b.layout && slices.Equal(a.rows, b.rows) })
	ui.Dynamic(func() { key.Get(); draw() })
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
// A negative margin tucks the tray behind the surface. Its slot stays in
// flow and is bottom aligned so a height change cannot move the input.
func (s *State) queueTray(c *ui.Context, ctx *Context, actions Actions) {
	q := &s.queue
	ui.Column().Key("queue-slot").Style(style.Width(style.Fill), style.PaddingX(16), style.Justify(style.End), trayHeight).Children(func() {
		ui.Show(func() bool {
			s.observe(QueuePart)
			if q.editing != "" && queuedItem(ctx, q.editing) == nil {
				*q = queueState{generation: q.generation + 1}
			}
			return waiting(ctx) > 0
		}, func() {
			// Bind the tray's geometry and material without remounting its editor.
			tray := ui.Column().Key("queue").Style(style.Width(style.Fill), style.Shrink(1), style.MinHeight(0), trayFade, style.Dynamic(func() style.Attr {
				r := theme.Of(c).Radius2xl()
				// A child session has no composer to tuck behind.
				if ctx.Child {
					return style.Of(style.Padding(4), style.Radius(r))
				}
				return style.Of(style.MarginBottom(-r), style.Padding(4, 4, 4+r, 4), style.Radius(r, r, 0, 0))
			}))
			s.queueBox = kit.FrostFunc(c, tray, func(p *theme.Palette) style.Color {
				tint := float32(0.10)
				if p.Dark {
					tint = 0.18
				}
				return p.Primary.Alpha(tint).Over(p.Sidebar)
			}, kit.SurfaceTint)
			tray.Label(func() string { s.observe(QueuePart); return i18n.T(c, "queue_count", "count", len(ctx.Queue)) }).Children(func() {
				ui.Show(func() bool { s.observe(QueuePart); return waiting(ctx) > 1 }, func() { s.queueHeader(c, ctx, s.queueOpen || q.editing != "") })
				s.queueBody(c, ctx, func() {
					folds := waiting(ctx) > 1
					if folds && !s.queueOpen && q.editing == "" {
						return
					}
					// The hairline 4 under the header, then the rows 4 under
					// it; without a header, the rows alone.
					body := ui.Column().Key("queue-body").Style(style.Width(style.Fill), style.Shrink(0), style.Gap(4)).Style(queueFade)
					if folds {
						body.Style(style.Padding(4, 0, 0, 0))
					}
					body.Children(func() {
						if folds {
							ui.Divider().Key("queue-line").Style(style.Background(func() style.Color { return theme.Of(c).Primary.Alpha(0.18) }))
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
	label := func() string {
		s.observe(QueuePart)
		return count(c, "queue_messages_one", "queue_messages_count", waiting(ctx))
	}
	expanded := func() bool { s.observe(QueuePart); return s.queueOpen || s.queue.editing != "" }
	editing := func() bool { s.observe(QueuePart); return s.queue.editing != "" }
	t := ui.ButtonBase().Key("queue-header").Label(label).Expanded(expanded).Disabled(editing).
		Style(style.Width(style.Fill), style.MinWidth(0), style.Height(32), style.PaddingX(8), style.Gap(8), style.Shrink(0), style.Justify(style.Start), style.Align(style.Center), queueFade,
			style.Dynamic(func() style.Attr {
				p := theme.Of(c)
				return style.Of(style.Radius(p.Radius2xl()), style.TextColor(p.MutedForeground),
					style.When(!editing(), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)), style.FocusVisible(style.Background(p.Hover))))
			}))
	t.Children(func() {
		ui.Show(expanded, func() { queueLead(c, false, icons.ChevronDown) }, func() { queueLead(c, false, icons.ChevronRight) })
		ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0))
	}).OnClick(func() { s.queueOpen = !s.queueOpen; s.Refresh(QueuePart) })
}

// queueList is the tray's rows, scrolling past 132 DIPs, moving in step with
// the tray as the hairline over them comes or goes.
func (s *State) queueList(c *ui.Context, ctx *Context, actions Actions) {
	ui.ScrollView().Key("queue-list").Style(style.Width(style.Fill), style.MaxHeight(132), style.Gap(4)).Style(queueFade).Children(func() {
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
				OnMove: func(_, to int) {
					// Reconcile the local order even if the host rejects the move.
					s.queue.generation++
					actions.MoveQueued(list[to].ID, after(list, list[to].ID))
				},
			}, func(item Queued, handle func()) {
				ui.Dynamic(func() { s.queueRow(c, ctx, actions, item, handle) })
			})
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

func queuedItem(ctx *Context, id string) *Queued {
	for i := range ctx.Queue {
		if ctx.Queue[i].ID == id {
			return &ctx.Queue[i]
		}
	}
	return nil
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
	kit.IconButton(c, icon, tip, 24, false).Key(key).Style(style.Radius(12)).Disabled(disabled).OnClick(fn)
}

// queueLead is a row's leading slot, 24 square as the drag handle is: the
// loader while the row is being taken, or the muted icon of what the row is.
// No row leaves it empty.
func queueLead(c *ui.Context, loading bool, icon *ui.SVG) {
	ui.Box().Key("lead").Style(style.Size(24), style.Align(style.Center), style.Justify(style.Center), style.Shrink(0)).Children(func() {
		if loading {
			kit.Loader(c, 14)
			return
		}
		ui.Icon(icon).Style(style.FontSize(14), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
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
	label := queueLabel(c, item)
	blocked := queueBlocked(ctx)
	row := ui.Row().Key(item.ID).Style(style.Width(style.Fill), style.MinWidth(0), style.Height(32), style.PaddingX(8), style.Gap(8), style.Align(style.Center), style.Shrink(0)).Label(label).Style(queueFade)
	row.Style(style.Dynamic(func() style.Attr {
		p := theme.Of(c)
		return style.Of(style.Radius(p.Radius2xl()), style.Hover(style.Background(p.Hover)))
	}))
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
			ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(0))
			ui.Text(strings.TrimSpace(item.Summary)).Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		} else {
			ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0))
		}
		if len(item.Attachments) > 0 {
			ui.Icon(icons.File).Style(style.FontSize(16), style.Shrink(0))
		}
		if !item.Notice && !item.Compaction {
			icon, tip := icons.Replace, "queue_edit"
			if ctx.Child {
				icon, tip = icons.FileText, "queue_read"
			}
			queueSmall(c, "edit", icon, i18n.T(c, tip), blocked || item.Guided, func() {
				current := queuedItem(ctx, item.ID)
				if current == nil {
					return
				}
				s.queue = queueState{editing: current.ID, text: current.Text, original: current.Text, revision: current.Revision, generation: s.queue.generation + 1}
				s.loadQueued(*current)
				s.Refresh(QueuePart)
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
	ui.Row().Key("outgoing").Style(style.Width(style.Fill), style.MinWidth(0), style.Height(32), style.PaddingX(8), style.Gap(8), style.Radius(p.Radius2xl()), style.Align(style.Center), style.Shrink(0)).Label(label).Style(queueFade).Children(func() {
		queueLead(c, true, nil)
		ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.TextColor(p.MutedForeground))
		if len(item.Attachments) > 0 {
			ui.Icon(icons.File).Style(style.FontSize(16), style.Shrink(0))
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
		s.Refresh(QueuePart)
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

// queueBody already tracks the item and attachment count. Keep each card
// mounted across fresh descriptors, and open the current gallery on release.
func (s *State) queueAttachments(c *ui.Context, ctx *Context, item *Queued) ui.Element {
	id := item.ID
	type card struct {
		id       string
		display  attachmentDisplay
		progress float32
	}
	files := func() []*Attachment {
		if q := queuedItem(ctx, id); q != nil {
			return q.Attachments
		}
		return nil
	}
	return attachmentStrip(c, func() {
		for i := range item.Attachments {
			key := ui.NewMemo(func() card {
				s.observe(QueuePart)
				if list := files(); i < len(list) {
					a := list[i]
					return card{a.ID, a.display(), a.Progress}
				}
				return card{}
			})
			ui.Dynamic(func() {
				shown := key.Get()
				if list := files(); i < len(list) {
					s.card(c, list[i], func() {
						if current := files(); i < len(current) && current[i].ID == shown.id && current[i].Image == shown.display.image {
							s.showImage(current[i], current)
						}
					}, nil)
				}
			})
		}
	})
}

// queueEditor is the message in a text area, then Reload when the queued
// message changed meanwhile, Cancel and Save, then the message's files as the
// draft's cards, without their actions, at the text's inset. Enter saves,
// Shift+Enter breaks the line, Escape cancels (the conversation's Escape
// order, State.Escape). A child session's is read-only: the text, then Copy,
// Close and Remove.
func (s *State) queueEditor(c *ui.Context, ctx *Context, actions Actions) {
	q := &s.queue
	item := queuedItem(ctx, q.editing)
	if item == nil {
		return
	}
	changed := item.Text != q.original || item.Revision != q.revision
	draft := ui.NewSignal(q.text)
	empty := func() bool { return strings.TrimSpace(draft.Get()) == "" && len(item.Attachments) == 0 }
	save := func() {
		item := queuedItem(ctx, q.editing)
		if item == nil || item.Text != q.original || item.Revision != q.revision || empty() || q.loading || q.saving {
			return
		}
		if item.Save != nil {
			q.saving = true
			s.Refresh(QueuePart)
			id, generation, text := q.editing, q.generation, strings.TrimSpace(q.text)
			item.Save(text, func(ok bool) {
				if q.editing != id || q.generation != generation {
					return
				}
				q.saving = false
				defer s.Refresh(QueuePart)
				if ok && strings.TrimSpace(q.text) == text {
					*q = queueState{generation: generation}
				}
			})
		} else {
			actions.SaveQueued(q.editing, strings.TrimSpace(q.text))
			*q = queueState{generation: q.generation}
			s.Refresh(QueuePart)
		}
	}
	ui.Column().Key("queue-editor").Style(style.Width(style.Fill), style.Padding(4), style.Gap(8)).Children(func() {
		name := "queue_edit"
		if ctx.Child {
			name = "queue_read"
		}
		area := ui.TextAreaBase(draft).Lines(1, 6).ReadOnly(ctx.Child).OnChange(func() { q.text = draft.Peek() })
		area.Key("queue-input").Label(i18n.T(c, name)).Style(style.FontSize(14), style.LineHeight(1.5), style.TextColor(func() style.Color { return theme.Of(c).Foreground }), style.Padding(4)).AutoFocus().Disabled(q.loading || q.saving)
		area.OnTextKey(func(k ui.TextKey) bool {
			if k.Key == ui.KeyEnter && k.Mods == 0 && !area.Composing() && !ctx.Child {
				save()
				return true
			}
			return false
		})
		// One row: the message's files at the text's inset, scrolling in
		// the room they have, then the actions at the end.
		ui.Row().Key("queue-actions").Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			if len(item.Attachments) > 0 {
				s.queueAttachments(c, ctx, item).Style(style.Shrink(1), style.MinWidth(0), style.PaddingX(4))
			}
			ui.Spacer()
			button := func(key, label string) ui.Element {
				return kit.Ghost(c, label, false).Key(key).Style(style.Height(28), style.PaddingX(12), style.Radius(14), style.BorderWidth(1), style.BorderColor(func() style.Color { return theme.Of(c).Border })).Children(func() { ui.Text(label).Style(style.FontSize(kit.RowFont)) })
			}
			if ctx.Child {
				kit.IconButton(c, icons.Copy, i18n.T(c, "message_copy"), 28, false).Style(style.Radius(14)).Disabled(q.loading).OnClick(func() {
					c.WriteClipboard(q.text)
					kit.Copied(c)
				})
				button("close", i18n.T(c, "close")).OnClick(func() { *q = queueState{generation: q.generation + 1}; s.Refresh(QueuePart) })
				id := q.editing
				kit.IconButton(c, icons.Delete, i18n.T(c, "queue_delete"), 28, false).Style(style.Radius(14)).Disabled(queueBlocked(ctx) || changed).OnClick(func() {
					*q = queueState{generation: q.generation + 1}
					s.Refresh(QueuePart)
					actions.RemoveQueued(id)
				})
				return
			}
			if changed {
				reload := button("reload", i18n.T(c, "queue_reload"))
				kit.Tooltip(c, reload, i18n.T(c, "queue_reload_draft"))
				reload.OnClick(func() {
					latest := queuedItem(ctx, q.editing)
					if latest == nil {
						return
					}
					q.text, q.original = latest.Text, latest.Text
					q.revision = latest.Revision
					s.loadQueued(*latest)
					s.Refresh(QueuePart)
				})
			}
			button("cancel", i18n.T(c, "settings_cancel")).OnClick(func() { *q = queueState{generation: q.generation + 1}; s.Refresh(QueuePart) })
			kit.PrimaryBusy(c, i18n.T(c, "queue_save"), changed || q.loading, q.saving).Disabled(func() bool { return changed || empty() || q.loading || q.saving }).Style(style.Height(28), style.Radius(14)).OnClick(save)
		})
	})
}
