//go:build mygo1

package composer

import (
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// This file holds the composer's interactions: the approvals and the question
// a run waits on, each a capsule over the composer that opens a popover. The
// view models are the backend's; the State keeps only what the user is typing
// and which popover is open.

// Interactions holds the run's pending requests and unresolved answer receipts.
type Interactions struct {
	Approvals        []Approval
	Question         *Ask // nil when no question is pending
	QuestionReceipts []QuestionReceipt
}

// Approval is a call awaiting the user's decision.
type Approval struct {
	AutoAtMs int64
	ID       string
	// Child names the subagent session asking, "" for the conversation's.
	Child string
	// Title is the tool's label; Context where it acts (a path, a host).
	Title, Context string
	// Description is what the call does; Code shows it as a command.
	Description string
	Code        bool
	Notices     []string
	Changes     []Change // a change set replaces the description
	// Remember offers Allow for the session; Prefix, when set, a command
	// prefix to allow from now on.
	Remember bool
	Prefix   string
	// Unrestricted marks a call with full file and network access: Allow
	// says so in its tooltip.
	Unrestricted bool
	// Trust is the SSH host key the call asks to trust, nil for other calls.
	Trust *Trust
	// Loading marks details still being read and Failed a read that failed;
	// Reload reads them again. Allow waits for the details, Deny does not.
	Loading, Failed bool
	Reload          func()
	// Disabled marks a request that cannot be decided now: the host is not
	// connected, its turn is not running, or a decision is on its way. Busy
	// marks the request whose decision is on its way.
	Disabled, Busy bool
	// Again resends a decision whose outcome is unknown, nil without one.
	// Receipt marks such a request the run no longer lists.
	Again   func()
	Receipt bool
}

// Trust is an SSH host key awaiting trust; Changed marks a key that replaces
// the one known for the host.
type Trust struct {
	Host                   string
	Port                   int
	Algorithm, Fingerprint string
	Changed                bool
}

// ChangeKind is what a change does to its file.
type ChangeKind int

const (
	Added ChangeKind = iota
	Modified
	Renamed
	Deleted
)

// Change is a file of a change set.
type Change struct {
	Path, Destination string // Destination: a rename's new path
	Kind              ChangeKind
	Added, Removed    int
	Truncated         bool
}

// AskKind is what a question asks for.
type AskKind int

const (
	// AskChoice is a choice of Options (Multi for several), Other for a free
	// answer, or a free answer alone without them.
	AskChoice AskKind = iota
	// AskPlan reviews a plan: continue planning or start coding.
	AskPlan
	// AskForm fills Fields.
	AskForm
	// AskLink opens URL in the system browser.
	AskLink
)

// Ask is a question the model, a plan review or a connector asked.
type Ask struct {
	AutoAtMs   int64
	ID, Prompt string
	Kind       AskKind
	Options    []string
	Multi      bool
	Other      bool
	Fields     []Field
	URL        string
	Declinable bool // a form or a link: Decline shows
	// Disabled marks a question that cannot be answered while the host is
	// not connected. Busy marks an answer on its way; Retry an answer whose
	// outcome is unknown, which Submit sends again.
	Disabled, Busy, Retry bool
	Check                 func() // inspect an original answer without resubmitting it
}

type QuestionReceipt struct {
	ID, Prompt string
	Busy       bool
	Check      func()
}

// FieldKind is the input of a form field.
type FieldKind int

const (
	FieldText FieldKind = iota
	FieldNumber
	FieldBoolean
	FieldChoice
)

// Field is one input of a form. The bounds that are nil do not apply.
type Field struct {
	Name, Title, Description string
	Required                 bool
	Kind                     FieldKind
	// Text: Multiline for free text, a single line for a format.
	Multiline            bool
	MinLength, MaxLength *uint64
	// Number.
	Integer          bool
	Minimum, Maximum *float64
	// Choice: the titles of the options, Multi for several.
	Options            []string
	Multi              bool
	MinItems, MaxItems *uint64
}

// Decision is the user's answer to an approval.
type Decision int

const (
	Allow Decision = iota
	AllowSession
	AllowPrefix
	Deny
)

// Answer is the user's answer to a question: the options chosen, by index,
// and the text typed. A plan review answers Start to start coding and an
// empty Answer to continue planning; a link answers Opened; a form answers
// Values by field name: a string, a float64, a bool, an option's index or a
// []int of them.
type Answer struct {
	Choices []int
	Text    string
	Start   bool
	Opened  bool
	Values  map[string]any
}

// Actions is what the composer asks of the backend. Outcomes show as
// toasts: a decision or answer the run no longer waits on is a conflict.
type Actions interface {
	// Send submits the draft; Guide joins it to the running reply
	// (Enter while a reply runs, GuideTurn); Queue puts it behind the
	// running reply (Tab). Failures toast; the page puts the message back
	// in the draft.
	Send(m Message)
	Guide(m Message)
	Queue(m Message)
	Stop()
	// The queue: send one now (guiding the running reply while one runs),
	// withdraw its pending guidance, save its edited text, remove it, or
	// move it before another ("" for the end).
	SendQueued(id string)
	WithdrawGuidance(id string)
	SaveQueued(id, text string)
	RemoveQueued(id string)
	MoveQueued(id, before string)
	// Upload sends a file of the draft to the host, moving its Status and
	// Progress on; it retries a failed one. Discard drops it.
	Upload(a *Attachment)
	Discard(a *Attachment)
	// Dictate starts, finishes or cancels voice input, moving d on.
	Dictate(d *Dictation, cmd DictationCommand)
	// Compact compacts the conversation (/compact).
	Compact()
	// CreateWorktree, AddProject and ManageTeams open the flows that
	// make a worktree, add a project and edit the teams.
	CreateWorktree()
	AddProject()
	ManageTeams()
	// Decide answers approval id. The popover has no reason form
	// (AGENTS.md, Removed UI) and passes "".
	Decide(id string, d Decision, reason string)
	Answer(id string, a Answer)
	CancelQuestion(id string)
	DeclineQuestion(id string)
	// The activity strip: OpenChange shows a changed file's diff,
	// Badge presses a plugin badge (button "") or a button of its panel,
	// StopCommand stops a background command, OpenService forwards a
	// command's port and opens it, OpenChild opens a subagent's session.
	OpenChange(path string)
	Badge(id, button string)
	StopCommand(id string)
	OpenService(port int)
	OpenChild(id string)
}

// interaction is the State's part for the interactions.
type interaction struct {
	approvals, question, receipts bool // the popovers are open
	at                            int  // the approval shown
	// offered are the approvals the popover has opened for, or first showed
	// with: a request that arrives opens it once, and closing it keeps it
	// closed.
	offered map[string]bool
	asked   string // the question the draft is for
	chosen  *ui.Signal[int]
	choices map[int]*ui.Signal[bool]
	other   *ui.Signal[bool]
	text    string
	draft   *ui.Signal[string]
	fields  []fieldDraft
}

// fieldDraft is what the user entered in a form field. An optional field
// answers only while it is included.
type fieldDraft struct {
	include *ui.Signal[bool]
	text    *ui.Signal[string]
	chosen  *ui.Signal[int]
	choices map[int]*ui.Signal[bool]
}

// capsule is an interaction's capsule: the person icon and its label.
func capsule(c *ui.Context, label string, open bool) ui.Element {
	return chip(c, label, open, func() {
		ui.Icon(icons.CircleUser).Style(style.FontSize(14))
		chipText(c, label)
	}).HasPopup(ui.PopupDialog)
}

// toned recolors a chip of a request the run waits on in tone (Info for a
// question, Warning for approvals), so it stands apart from the strip's
// muted chips: a light wash of it behind, deepening a step on hover and
// again while pressed or open, a thin border of it, and the tone moved
// toward the foreground for its icon and text (which inherit the chip's),
// so they stay readable on light and dark themes alike.
func toned(c *ui.Context, b ui.Element, open bool, tone style.Color) ui.Element {
	p := theme.Of(c)
	wash, ink := float32(0.08), float32(0.45)
	if p.Dark {
		wash, ink = 0.12, 0.2
	}
	if open {
		wash *= 2.5
	}
	// Over keeps the base alpha. Resolve the translucent composer surface
	// first so its low opacity does not attenuate the status tint a second time.
	base := composerFill(p).Over(kit.Opaque(p.Background))
	b = kit.Frost(c, b, tone.Alpha(wash).Over(base), kit.SurfaceTint)
	if !open {
		b.Style(style.Hover(style.Background(tone.Alpha(wash*1.75).Over(base))), style.Pressed(style.Background(tone.Alpha(wash*2.5).Over(base))))
	}
	return b.Style(style.BorderWidth(1), style.BorderColor(tone.Alpha(0.4)), style.TextColor(tone.Mix(p.Foreground, ink)))
}

// chip is a small round outlined button, muted, named label, holding
// children; the strip's capsules are all chips.
func chip(c *ui.Context, label string, open bool, children func()) ui.Element {
	return chipLook(c, ui.ButtonBase().Label(label), open, children).Expanded(open)
}

// chipLook gives b, a ghost button or a menu's trigger, a chip's look: the
// composer surface's material (composerFill frosted at SurfaceTint), so the
// capsules above the input read as part of it, with Kit's ghost hover and
// press tones over that fill.
func chipLook(c *ui.Context, b ui.Element, open bool, children func()) ui.Element {
	p := theme.Of(c)
	fill := composerFill(p)
	if open {
		fill = p.Active.Over(fill)
	}
	// A faint outline: the fill already sets a chip apart from the page.
	b = kit.GhostLook(c, b, open).Style(style.Height(28), style.PaddingX(12), style.Gap(6), style.Radius(14), style.BorderWidth(1), style.BorderColor(p.Border.Alpha(0.55)), style.TextColor(p.MutedForeground), style.Shrink(0))
	kit.Frost(c, b, fill, kit.SurfaceTint)
	if !open {
		b.Style(style.Hover(style.Background(p.Hover.Over(fill))), style.Pressed(style.Background(p.Active.Over(fill))))
	}
	return b.Children(children)
}

// ChipLook gives b the look of the strip's capsules, for a host's own
// capsules over the composer (a conversation's follow-up prompts).
func ChipLook(c *ui.Context, b ui.Element, children func()) ui.Element {
	return chipLook(c, b, false, children)
}

// Capsule is one of a host's capsules over the composer: its text, what
// leads it (an icon, a muted hash), and what a click does.
type Capsule struct {
	Label   string
	Lead    func(c *ui.Context)
	OnClick func()
}

// capsuleRow keeps chips on one line, fading the edges with more to scroll.
func capsuleRow(c *ui.Context) ui.Element {
	scroll := ui.NewScrollState()
	row := ui.Row().Style(style.Overflow(style.ScrollX), style.MinWidth(0), style.Gap(8)).Scrollbars(false).TrackScroll(scroll)
	ui.Effect(func() { kit.ScrollFadeMask(row, scroll.X(), scroll.MaxX(), 90, 0.06) })
	return row
}

// CapsuleStrip lays a host's capsules over the composer on one line, inset
// 16 to the input's text: wider than the composer, it scrolls sideways
// without a bar, and fades out at an edge with more past it.
func CapsuleStrip(c *ui.Context, capsules []Capsule) ui.Element {
	row := capsuleRow(c).Style(style.Width(style.Fill), style.PaddingX(16))
	row.Children(func() {
		for i, capsule := range capsules {
			b := ui.ButtonBase().Key(i).Label(capsule.Label).Style(style.Cursor(style.CursorPointer)).OnClick(capsule.OnClick)
			chipLook(c, b, false, func() {
				if capsule.Lead != nil {
					capsule.Lead(c)
				}
				chipText(c, capsule.Label)
			})
		}
	})
	return row
}

// ChipText is a capsule's text, as the strip's capsules set theirs.
func ChipText(c *ui.Context, text string) ui.Element { return chipText(c, text) }

// chipText is a chip's text, 14 DIPs on one line, level with the chip's
// icon (kit.Level).
func chipText(c *ui.Context, text string) ui.Element {
	return kit.Level(c, ui.Text(text).Style(style.FontSize(kit.RowFont), style.SingleLine(true)), 14, text)
}

// place puts a capsule's popover (MyGo's, as it is) anchored at its bottom
// right 8 DIPs over the capsule (Anchor::BottomRight, bottom_2): Kit's
// popover padding (p_3) around a 320 DIP body (w_80), its parts gap apart,
// in the popover color. It does nothing while the popover is closed.
func place(c *ui.Context, panel, anchor ui.Element, gap float32) {
	panel.Style(style.Padding(12), style.Width(320+2*12), style.Gap(gap))
}

// Keep the transient visibility in State too, so reopening the composer
// preserves an offered request and never offers it twice.
func interactionPanel(c *ui.Context, trigger ui.Element, shown *bool, gap float32, body func()) {
	open := activityToggle(trigger, shown)
	kit.Popover(c, trigger, open, func(panel ui.Element) {
		place(c, panel, trigger, gap)
		panel.Children(body)
	}, ui.Placement{Side: ui.SideTop, Align: style.End, Offset: 8})
}

// offer opens a request's popover when the request arrives while the
// composer shows, an approval's or the question's, so a run does not wait
// behind a capsule nobody pressed; the other popover closes, so one shows
// at a time and no draft is lost. The requests a composer first shows with
// stay behind their capsule: a popover opening by itself over a window just
// opened, or a dialog, would take the first click meant for something else.
// It runs every frame, also with no request, so the first one to arrive is
// known as new.
func (s *State) offer(list []Approval, question *Ask) {
	first := s.in.offered == nil
	if first {
		s.in.offered = map[string]bool{}
	}
	for i, a := range list {
		if a.Receipt || s.in.offered[a.ID] {
			continue
		}
		// Once for each request: one that leaves the list and returns, as
		// while its host reconnects, does not open the popover again.
		s.in.offered[a.ID] = true
		if !first {
			s.in.approvals, s.in.question, s.in.at = true, false, i
		}
	}
	// A question's ID is kept apart from the approvals' by its prefix.
	if question != nil && !s.in.offered["question/"+question.ID] {
		s.in.offered["question/"+question.ID] = true
		if !first {
			s.in.question, s.in.approvals, s.in.receipts = true, false, false
		}
	}
}

func (s *State) questionReceipts(c *ui.Context, list []QuestionReceipt) {
	in := &s.in
	if len(list) == 0 {
		in.receipts = false
		return
	}
	label := i18n.T(c, "host_check_status")
	trigger := chip(c, label, in.receipts, func() {
		ui.Icon(icons.Clock).Style(style.FontSize(14))
		chipText(c, label)
	}).HasPopup(ui.PopupDialog)
	interactionPanel(c, trigger, &in.receipts, 8, func() {
		ui.ScrollView().Style(style.MaxHeight(240), style.Gap(8)).Children(func() {
			for _, receipt := range list {
				ui.Row().Key(receipt.ID).Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Text(receipt.Prompt).Style(style.FontSize(kit.RowFont), style.Grow(1), style.MinWidth(0), style.MaxLines(3))
					kit.Primary(c, label, receipt.Check == nil || receipt.Busy).Style(style.Height(28), style.Radius(14)).Children(func() { busyLabel(c, label, receipt.Busy) }).OnClick(func() {
						if receipt.Check != nil {
							receipt.Check()
						}
					})
				})
			}
		})
	})
}

func interactionSeconds(c *ui.Context, at int64) int {
	if at <= 0 {
		return 0
	}
	left := at - c.Now().UnixMilli()
	if left <= 0 {
		return 0
	}
	return min(120, int((left+999)/1000))
}

// Only the label ticks. A timer must not re-create the panel (or a focused
// input in it) each second. Stop scheduling as soon as the deadline passes.
func interactionCountdown(c *ui.Context, at int64, key, fallback string) *ui.Signal[string] {
	label := func() string {
		if seconds := interactionSeconds(c, at); seconds > 0 {
			return i18n.T(c, key, "seconds", seconds)
		}
		return fallback
	}
	text := ui.NewSignal(label())
	var cancel func()
	var schedule func()
	schedule = func() {
		if left := at - c.Now().UnixMilli(); left > 0 {
			cancel = c.After(time.Duration((left-1)%1000+1)*time.Millisecond, func() { text.Set(label()); schedule() })
		}
	}
	schedule()
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	return text
}

func pendingCapsule(c *ui.Context, label string, open bool, at int64, key string) ui.Element {
	if at <= 0 {
		return capsule(c, label, open)
	}
	text := interactionCountdown(c, at, key, label)
	return chip(c, text.Peek(), open, func() {
		ui.Icon(icons.CircleUser).Style(style.FontSize(14))
		ui.Dynamic(func() { chipText(c, text.Get()) })
	}).Label(text).HasPopup(ui.PopupDialog)
}

// approvals shows one pending request at a time; with several, a "1/2"
// position and previous and next buttons page through them. With only
// receipts left the capsule says so.
func (s *State) approvals(c *ui.Context, list []Approval, actions Actions) {
	p := theme.Of(c)
	pending := 0
	for _, a := range list {
		if !a.Receipt {
			pending++
		}
	}
	label := i18n.T(c, "approval_receipt")
	if pending > 0 {
		label = i18n.T(c, "approval_live_count", "count", pending)
	}
	var at int64
	if len(list) == 1 && !list[0].Receipt && !list[0].Busy {
		at = list[0].AutoAtMs
	}
	trigger := pendingCapsule(c, label, s.in.approvals, at, "approval_auto_once")
	if pending > 0 {
		toned(c, trigger, s.in.approvals, p.Warning)
	}
	s.in.at = min(max(s.in.at, 0), len(list)-1)
	interactionPanel(c, trigger, &s.in.approvals, 12, func() {
		page := ui.NewSignal(s.in.at)
		ui.Dynamic(func() {
			s.in.at = page.Get()
			if len(list) > 1 {
				ui.Row().Key("pager").Style(style.Gap(4)).Children(func() {
					ui.Textf("%d/%d", s.in.at+1, len(list)).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
					ui.Spacer()
					kit.IconButton(c, icons.ChevronLeft, i18n.T(c, "knowledge_previous"), 24, false).Disabled(s.in.at == 0).OnClick(func() { page.Set(s.in.at - 1) })
					kit.IconButton(c, icons.ChevronRight, i18n.T(c, "knowledge_next"), 24, false).Disabled(s.in.at == len(list)-1).OnClick(func() { page.Set(s.in.at + 1) })
				})
			}
			a := list[s.in.at]
			ui.Column().Key(a.ID).Style(style.Gap(8)).Label(a.Title).Children(func() { s.approval(c, a, actions) })
		})
	})
}

// approval is one request: its title (who asks, the tool, where, on one
// line), the request in a card (the host key, the command, the text or the
// change set), the notices, and Deny and Allow, Allow with a menu of the
// wider grants. Deny takes no reason (AGENTS.md, Removed UI). Details still
// being read show a spinner, a failed read Retry.
func (s *State) approval(c *ui.Context, a Approval, actions Actions) {
	p := theme.Of(c)
	ui.Row().Key("title").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		title := a.Title
		if a.Child != "" {
			title = a.Child + " · " + title
		}
		// The title keeps its width beside a context and gives way alone.
		shown := ui.Text(title).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(0))
		if a.Context == "" {
			shown.Style(style.Shrink(1), style.MinWidth(0))
		}
		if a.Context != "" {
			ui.Text(a.Context).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1), style.MinWidth(0), style.TextColor(p.MutedForeground))
		}
	})
	if !a.Busy && !a.Receipt && a.AutoAtMs > 0 {
		text := interactionCountdown(c, a.AutoAtMs, "approval_auto_once", "")
		ui.Show(func() bool { return text.Get() != "" }, func() { ui.Text(text).Style(style.FontSize(kit.RowFont), style.TextColor(p.Warning)) })
	}
	description := a.Description
	if t := a.Trust; t != nil {
		key := "approval_ssh_trust"
		if t.Changed {
			key = "approval_ssh_replace"
		}
		description = i18n.T(c, key, "host", t.Host, "port", t.Port, "algorithm", t.Algorithm, "fingerprint", t.Fingerprint)
	}
	if len(a.Changes) > 0 || description != "" {
		ui.ScrollView().Key("card").Style(style.MaxHeight(160), style.Shrink(0), style.Radius(p.Radius), style.Background(p.Foreground.Alpha(0.05)), style.Padding(12)).Children(func() {
			switch {
			case len(a.Changes) > 0:
				changes(c, a.Changes)
			case a.Code && a.Trust == nil:
				ui.Text(description).Style(style.Font("monospace"), style.FontSize(kit.RowFont)).Selectable()
			default:
				ui.Text(description).Style(style.FontSize(kit.RowFont)).Selectable()
			}
		})
	}
	for _, n := range a.Notices {
		ui.Text(n).Style(style.FontSize(kit.RowFont), style.MaxLines(3), style.TextColor(p.MutedForeground))
	}
	retry := i18n.T(c, "chat_retry")
	switch {
	case a.Failed:
		ui.Row().Key("details").Children(func() {
			outlined(c, retry).Disabled(a.Reload == nil).OnClick(func() { a.Reload() })
		})
	case a.Loading:
		ui.Row().Key("details").Style(style.Height(28), style.Align(style.Center)).Children(func() { kit.Busy(c) })
	}
	if a.Receipt || a.Again != nil {
		ui.Row().Key("decision").Style(style.Gap(8), style.Padding(4, 0, 0, 0), style.Justify(style.End), style.Align(style.Center)).Children(func() {
			kit.Primary(c, retry, a.Again == nil || a.Busy).Style(style.Height(28), style.Radius(14), style.MinWidth(48)).Children(func() { busyLabel(c, retry, a.Busy) }).OnClick(func() { a.Again() })
		})
		return
	}
	locked := a.Disabled || a.Busy
	ui.Row().Key("decision").Style(style.Gap(8), style.Padding(4, 0, 0, 0), style.Justify(style.End), style.Align(style.Center)).Children(func() {
		if a.Busy {
			kit.Busy(c)
		}
		deny := i18n.T(c, "approval_reject")
		// The decision's buttons are one family: pills 28 tall, Deny and the
		// options outlined, Allow filled.
		kit.Ghost(c, deny, false).Style(style.Height(28), style.PaddingX(12), style.MinWidth(48), style.Radius(14), style.BorderWidth(1), style.BorderColor(theme.Of(c).Border)).Disabled(locked).Children(func() { ui.Text(deny).Style(style.FontSize(kit.RowFont)) }).OnClick(func() { actions.Decide(a.ID, Deny, "") })
		ui.Row().Key("allow-group").Style(style.Gap(4), style.Align(style.Center)).Children(func() {
			allow := i18n.T(c, "approval_allow_once")
			b := kit.Primary(c, allow, locked || a.Loading || a.Failed).Style(style.Height(28), style.Radius(14))
			if a.Unrestricted {
				kit.Tooltip(c, b, i18n.T(c, "approval_unrestricted"))
			}
			b.Style(style.MinWidth(48)).Children(func() { ui.Text(allow).Style(style.FontSize(kit.RowFont)) }).OnClick(func() { actions.Decide(a.ID, Allow, "") })
			if a.Remember {
				kit.MenuButton(c, "allow-"+a.ID, func(b ui.Element) {
					kit.IconLook(c, b, icons.ChevronDown, i18n.T(c, "approval_allow_session"), "", 28, false).Style(style.Radius(14), style.BorderWidth(1), style.BorderColor(theme.Of(c).Border)).Disabled(locked || a.Loading || a.Failed)
				}, func(m *kit.Menu) {
					if m.Item(i18n.T(c, "approval_allow_session")).Chosen() {
						actions.Decide(a.ID, AllowSession, "")
					}
					if a.Prefix != "" && m.Item(i18n.T(c, "approval_allow_prefix", "prefix", a.Prefix)).Chosen() {
						actions.Decide(a.ID, AllowPrefix, "")
					}
				})
			}
		})
	})
}

// outlined is a popover's secondary button.
func outlined(c *ui.Context, label string) ui.Element {
	p := theme.Of(c)
	return kit.Ghost(c, label, false).Style(style.Height(28), style.PaddingX(12), style.MinWidth(48), style.Radius(14), style.BorderWidth(1), style.BorderColor(p.Border)).Children(func() { ui.Text(label).Style(style.FontSize(kit.RowFont)) })
}

// busyLabel is a button's label, behind a spinner while its action runs.
func busyLabel(c *ui.Context, label string, busy bool) {
	if busy {
		kit.Busy(c)
	}
	ui.Text(label).Style(style.FontSize(kit.RowFont))
}

// changesShown is how many of a change set's files the approval lists.
const changesShown = 5

// changes is a change set's files, a path a line: the first changesShown,
// then an ellipsis for the rest. What each change does and its counts are
// the diff's to show.
func changes(c *ui.Context, list []Change) {
	p := theme.Of(c)
	ui.Column().Style(style.Gap(6)).Children(func() {
		for _, f := range list[:min(len(list), changesShown)] {
			path := f.Path
			if f.Destination != "" {
				path += " → " + f.Destination
			}
			ui.Text(path).Style(style.Font("monospace"), style.FontSize(kit.RowFont), style.SingleLine(true)).TruncateMiddle().Style(style.Width(style.Fill), style.MinWidth(0))
		}
		if len(list) > changesShown {
			ui.Text("…").Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
		}
	})
}

// ask is the pending question's capsule and its popover: the prompt, the
// inputs of its kind, and Decline, Cancel and Submit. A plan review offers
// Continue and Start; a link opens its page. An answer on its way locks the
// inputs and shows a spinner; an unknown answer can be checked separately.
func (s *State) ask(c *ui.Context, q *Ask, actions Actions) {
	p := theme.Of(c)
	in := &s.in
	if in.asked != q.ID || in.draft == nil { // a new question: a new draft
		in.asked, in.text = q.ID, ""
		in.chosen, in.other, in.draft = ui.NewSignal(-1), ui.NewSignal(false), ui.NewSignal("")
		in.choices = map[int]*ui.Signal[bool]{}
		in.fields = make([]fieldDraft, len(q.Fields))
		for i, f := range q.Fields {
			in.fields[i] = fieldDraft{include: ui.NewSignal(f.Required), text: ui.NewSignal(""), chosen: ui.NewSignal(-1), choices: map[int]*ui.Signal[bool]{}}
		}
	}
	locked := q.Disabled || q.Busy || q.Retry || q.Check != nil
	label := i18n.T(c, "question_reply")
	at := q.AutoAtMs
	if locked {
		at = 0
	}
	trigger := toned(c, pendingCapsule(c, label, in.question, at, "question_auto_choice"), in.question, p.Info)
	interactionPanel(c, trigger, &in.question, 16, func() {
		maxH := func() float32 { return max(min(c.Size().Get().Height/2, 420), 160) }
		ui.ScrollView().Style(style.Gap(16), style.MaxHeight(maxH), style.Shrink(1)).Children(func() {
			prompt := q.Prompt
			if q.Kind == AskPlan {
				prompt = i18n.T(c, "plan_execute_confirm")
			}
			ui.Text(prompt).Style(style.FontSize(kit.RowFont))
			// MyGo fills an unchecked box or radio with the theme's
			// Background, the window's darkest color; on the panel they
			// take the panel's surface instead.
			t := *c.Theme()
			t.Background = style.Transparent
			switch q.Kind {
			case AskPlan:
			case AskLink:
				ui.Text(q.URL).Style(style.FontSize(kit.RowFont), style.MaxLines(2), style.TextColor(p.MutedForeground)).Selectable()
			case AskForm:
				ui.Themed(&t).Style(style.Background(style.Transparent)).Children(func() {
					ui.Column().Key("fields").Style(style.Gap(16)).Children(func() {
						for i := range q.Fields {
							ui.Column().Key(i).Style(style.Gap(8)).Children(func() { field(c, q.Fields[i], &in.fields[i], locked) })
						}
					})
				})
			default:
				other := len(q.Options) // the index of Other
				ui.Themed(&t).Style(style.Background(style.Transparent)).Children(func() {
					if q.Multi {
						ui.Column().Style(style.Gap(12)).Children(func() {
							for i, o := range q.Options {
								b, ok := in.choices[i]
								if !ok {
									b = ui.NewSignal(false)
									in.choices[i] = b
								}
								ui.Checkbox(b, o).Disabled(locked)
							}
							if q.Other {
								ui.Checkbox(in.other, i18n.T(c, "question_other")).Disabled(locked)
							}
						})
					} else if len(q.Options) > 0 {
						ui.RadioGroup(func() {
							for i, o := range q.Options {
								ui.Radio(in.chosen, i, o).Disabled(locked)
							}
							if q.Other {
								ui.Radio(in.chosen, other, i18n.T(c, "question_other")).Disabled(locked)
							}
						}).Style(style.Gap(12)).Label(q.Prompt)
					}
				})
				if q.Other || len(q.Options) == 0 {
					input := i18n.T(c, "interaction_input")
					ui.TextAreaBase(in.draft).Placeholder(input).Lines(1, 4).OnChange(func() { in.text = in.draft.Peek() }).Label(input).
						Style(style.PlaceholderColor(p.HeadingInk()), style.FontSize(14), style.Padding(8), style.Radius(p.Radius), style.BorderWidth(1), style.BorderColor(p.Border)).
						Disabled(func() bool { return locked || len(q.Options) > 0 && !in.otherSelected(q) })
				}
			}
		})

		ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
			held := q.Disabled || q.Busy
			cannotRespond := held || q.Check != nil
			if q.Declinable {
				outlined(c, i18n.T(c, "question_decline")).Disabled(cannotRespond).OnClick(func() { actions.DeclineQuestion(q.ID) })
			}
			if q.Kind == AskPlan {
				outlined(c, i18n.T(c, "interaction_continue")).Disabled(cannotRespond).OnClick(func() { actions.Answer(q.ID, Answer{}) })
			} else {
				outlined(c, i18n.T(c, "interaction_cancel")).Disabled(cannotRespond).OnClick(func() { actions.CancelQuestion(q.ID) })
			}
			submit := i18n.T(c, "interaction_submit")
			switch {
			case q.Check != nil:
				submit = i18n.T(c, "host_check_status")
			case q.Retry:
				submit = i18n.T(c, "chat_retry")
			case q.Kind == AskPlan:
				submit = i18n.T(c, "interaction_start")
			case q.Kind == AskLink:
				submit = i18n.T(c, "question_open_url")
			}
			kit.Primary(c, submit, held).Disabled(func() bool { return held || q.Check == nil && s.answer(q) == nil }).Style(style.Height(28), style.Radius(14)).Children(func() { busyLabel(c, submit, q.Busy) }).OnClick(func() {
				if q.Check != nil {
					q.Check()
					return
				}
				if a := s.answer(q); a != nil {
					actions.Answer(q.ID, *a)
				}
			})
		})
	})
}

// field is one form field: its title, marked when required and a checkbox
// that includes it when optional, its description, and the input of its
// kind.
func field(c *ui.Context, f Field, d *fieldDraft, locked bool) {
	p := theme.Of(c)
	if f.Required {
		ui.Text(f.Title + " *").Style(style.FontSize(kit.RowFont))
	} else {
		ui.Checkbox(d.include, i18n.T(c, "question_optional", "field", f.Title)).Disabled(locked)
	}
	if f.Description != "" {
		ui.Text(f.Description).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
	}
	off := func() bool { return locked || !d.include.Get() }
	switch f.Kind {
	case FieldText, FieldNumber:
		if f.Kind == FieldText && f.Multiline {
			ui.TextAreaBase(d.text).Lines(1, 4).Label(f.Title).Style(style.FontSize(14), style.Padding(8), style.Radius(p.Radius), style.BorderWidth(1), style.BorderColor(p.Border)).Disabled(off)
		} else {
			ui.TextInput(d.text).Label(f.Title).Style(style.Width(style.Fill)).Disabled(off)
		}
	case FieldBoolean:
		ui.RadioGroup(func() {
			ui.Radio(d.chosen, 0, i18n.T(c, "question_yes")).Disabled(off)
			ui.Radio(d.chosen, 1, i18n.T(c, "question_no")).Disabled(off)
		}).Style(style.Gap(12)).Label(f.Title)
	case FieldChoice:
		if f.Multi {
			ui.Column().Style(style.Gap(12)).Children(func() {
				for i, o := range f.Options {
					b, ok := d.choices[i]
					if !ok {
						b = ui.NewSignal(false)
						d.choices[i] = b
					}
					ui.Checkbox(b, o).Disabled(off)
				}
			})
		} else {
			ui.RadioGroup(func() {
				for i, o := range f.Options {
					ui.Radio(d.chosen, i, o).Disabled(off)
				}
			}).Style(style.Gap(12)).Label(f.Title)
		}
	}
}

func (in *interaction) otherSelected(q *Ask) bool {
	if q.Multi {
		return in.other.Get()
	}
	return q.Other && in.chosen.Get() == len(q.Options)
}

// value is the field's answer, false while what was entered does not fit
// the field.
func (f Field) value(d *fieldDraft) (any, bool) {
	within := func(n int, low, high *uint64) bool {
		return (low == nil || uint64(n) >= *low) && (high == nil || uint64(n) <= *high)
	}
	switch f.Kind {
	case FieldText:
		text := d.text.Get()
		return text, within(utf8.RuneCountInString(text), f.MinLength, f.MaxLength)
	case FieldNumber:
		n, err := strconv.ParseFloat(strings.TrimSpace(d.text.Get()), 64)
		ok := err == nil && !math.IsInf(n, 0) && !math.IsNaN(n) && (!f.Integer || n == math.Trunc(n)) &&
			(f.Minimum == nil || n >= *f.Minimum) && (f.Maximum == nil || n <= *f.Maximum)
		return n, ok
	case FieldBoolean:
		choice := d.chosen.Get()
		return choice == 0, choice == 0 || choice == 1
	}
	if !f.Multi {
		choice := d.chosen.Get()
		return choice, choice >= 0 && choice < len(f.Options)
	}
	chosen := []int{}
	for i := range f.Options {
		if b := d.choices[i]; b != nil && b.Get() {
			chosen = append(chosen, i)
		}
	}
	return chosen, within(len(chosen), f.MinItems, f.MaxItems)
}

// answer is the draft's answer, nil while it answers nothing or a form
// field does not fit.
func (s *State) answer(q *Ask) *Answer {
	in := &s.in
	a := &Answer{}
	switch q.Kind {
	case AskPlan:
		a.Start = true
		return a
	case AskLink:
		a.Opened = true
		return a
	case AskForm:
		a.Values = map[string]any{}
		for i, f := range q.Fields {
			if i >= len(in.fields) {
				return nil
			}
			if !in.fields[i].include.Get() {
				continue
			}
			v, ok := f.value(&in.fields[i])
			if !ok {
				return nil
			}
			a.Values[f.Name] = v
		}
		return a
	}
	if q.Multi {
		for i := range q.Options {
			if b := in.choices[i]; b != nil && b.Get() {
				a.Choices = append(a.Choices, i)
			}
		}
	} else if choice := in.chosen.Get(); choice >= 0 && choice < len(q.Options) {
		a.Choices = []int{choice}
	}
	if len(q.Options) == 0 || in.otherSelected(q) {
		a.Text = strings.TrimSpace(in.draft.Get())
	}
	if len(a.Choices) == 0 && a.Text == "" {
		return nil
	}
	return a
}
