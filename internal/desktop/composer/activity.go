package composer

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// This file holds the composer's activity strip: one row over the composer of
// capsules, left to right the worktree's Git changes, the plugins' Status
// badges, the task progress, the background commands and their services, the
// running subagents, then, right-aligned, the approvals and the question
// (interactions.go). An empty strip still takes a row, so the composer never
// moves.

// Activity is what runs around the conversation, from the backend.
type Activity struct {
	// Changes is the worktree's Git changes, nil outside a repository.
	Changes *Changes
	// Badges are the plugins' Status-slot contributions, in their order.
	Badges        []StatusBadge
	ResourceBadge *StatusBadge
	// Progress is the running turn's task progress, nil for none.
	Progress []conversation.Step
	// Commands are the session's background commands.
	Commands []Command
	// Children are the session's running subagents.
	Children []conversation.Child
	// Connected keeps Host controls available while the transport is up.
	Connected bool
	// Unsynced pauses conversation animations without disabling Host actions.
	Unsynced bool
}

// Changes are the totals of the worktree's Git status and its files
// changed last.
type Changes struct {
	Added, Removed, Files int
	Recent                []ChangedFile // the files changed last, newest first, at most RecentChanges
}

// ActivityCallbacks adds labels for host-owned worktree identities.
type ActivityCallbacks struct {
	ChildElapsed func(string, time.Time) string
	// StopChild stops that subagent only; ChildBusy is true while the stop
	// is in flight. Without StopChild the rows carry no Stop.
	StopChild func(string)
	ChildBusy func(string) bool
	// StopChildren stops every running subagent of the conversation; Stop
	// calls it once the reply has ended.
	StopChildren    func()
	CommandState    func() (bool, bool)
	CommandError    func(string) bool
	CommandBusy     func(string) bool
	ServiceLabel    func(int) string
	ServiceBusy     func(int) bool
	WorktreeLabel   func(string) string
	Worktree        func(*ui.Context, string)
	WorktreeEnabled func() bool
}

// RecentChanges is how many changed files the Git badge lists.
const RecentChanges = 10

// ChangedFile is a file of the worktree's Git status.
type ChangedFile struct {
	Path           string
	Status         string // M, A, D
	Added, Removed int
}

// Text is a plugin's label: its English and its translations by locale.
type Text struct {
	Label   string
	Locales map[string]string
}

func (t Text) in(c *ui.Context) string {
	if s, ok := t.Locales[i18n.Match(c.Locale())]; ok {
		return s
	}
	return t.Label
}

// Segment is a part of a badge's label in a tone (plugin ui SegmentTone:
// Neutral is muted, Info the accent).
type Segment struct {
	Text Text
	Tone kit.Tone
}

// Detail is a line of a badge's tooltip, "label: value".
type Detail struct {
	Label Text
	Value string
}

// StatusBadge is a plugin's Status-slot control: a capsule of its icon and
// segments, or its label without them, the details as its tooltip. A popover
// badge opens its Panel.
type StatusBadge struct {
	ID       string // package/contribution
	Label    Text
	Icon     *ui.SVG // nil: Settings2
	Segment  []Segment
	Details  []Detail
	Panel    *Panel // nil for a button
	Activate func()
}

// Panel is a plugin's status popover in the StatusList form: its body, or
// Empty without one, and its buttons at the end.
type Panel struct {
	Body, Empty Text
	Buttons     []PanelButton
}

// PanelButton is a button of a plugin's panel; Ghost for the quiet one.
type PanelButton struct {
	ID    string
	Label Text
	Ghost bool
}

// Command is a background command (sailry_protocol process::Info).
type Command struct {
	ID, Command string
	Started     time.Time
	Status      CommandStatus
	Output      string // its last output, shown when the row opens
	Ports       []int  // the services it listens on
}

// activity is the State's part for the strip: which popovers are open.
type activity struct {
	progress, commands, services, children bool
	badges                                 map[string]*bool
	command                                string // the command row open
}

// activity builds the strip: min_h_7, px_4, gap_2, inset from the surface
// as the prompts above it are.
func (s *State) activity(c *ui.Context, ctx *Context, actions Actions) {
	ui.Row().Style(style.Width(style.Fill), style.MinHeight(28), style.Padding(0, 16, 0, 16), style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
		// Scroll activity in the space left by the pinned interaction controls.
		capsuleRow(c).Style(style.Grow(1), style.Basis(0), style.Height(28), style.Align(style.Center)).Children(func() {
			s.badges(c, ctx, actions)
			s.progress(c, ctx)
			s.commandActivity(c, ctx, actions)
			s.subagents(c, ctx, actions)
		})
		s.draftRecovery(c, ctx)
		s.interactions(c, ctx, actions)
	})
}

// tone is a segment's color.
func tone(p *theme.Palette, t kit.Tone) style.Color {
	switch t {
	case kit.Info:
		return p.Primary
	case kit.Positive:
		return p.Success
	case kit.Caution:
		return p.Warning
	case kit.Negative:
		return p.Danger
	}
	return p.MutedForeground
}

// Compare only the displayed values of each badge. An activation resolves
// its latest callback, including when a tool event arrives during a press.
func (s *State) badges(c *ui.Context, ctx *Context, actions Actions) {
	type key struct {
		id       string
		resource bool
	}
	order := ui.NewMemoFunc(func() []key {
		s.observe(ActivityPart)
		a := ctx.Activity
		var keys []key
		if a.ResourceBadge != nil {
			keys = append(keys, key{a.ResourceBadge.ID, true})
		}
		for _, b := range a.Badges {
			keys = append(keys, key{b.ID, false})
		}
		return keys
	}, slices.Equal[[]key])
	ui.For(order.Get, func(k key) key { return k }, func(k key) {
		current := func() *StatusBadge {
			a := &ctx.Activity
			if k.resource {
				if b := a.ResourceBadge; b != nil && b.ID == k.id {
					return b
				}
			} else {
				for i := range a.Badges {
					if a.Badges[i].ID == k.id {
						return &a.Badges[i]
					}
				}
			}
			return nil
		}
		type display struct {
			badge                    StatusBadge
			activate, open, disabled bool
		}
		value := ui.NewMemoFunc(func() display {
			s.observe(ActivityPart)
			b := current()
			if b == nil {
				return display{}
			}
			d := display{badge: *b, activate: b.Activate != nil}
			d.badge.Activate = nil
			if panel := b.Panel; panel != nil {
				cp := *panel
				cp.Body, cp.Empty = Text{Label: panel.Body.in(c)}, Text{Label: panel.Empty.in(c)}
				cp.Buttons = slices.Clone(panel.Buttons)
				for i, btn := range panel.Buttons {
					cp.Buttons[i].Label = Text{Label: btn.Label.in(c)}
				}
				d.badge.Panel = &cp
			}
			d.badge.Label = Text{Label: b.Label.in(c)}
			d.badge.Segment = slices.Clone(b.Segment)
			for i, sg := range b.Segment {
				d.badge.Segment[i].Text = Text{Label: sg.Text.in(c)}
			}
			d.badge.Details = slices.Clone(b.Details)
			for i, detail := range b.Details {
				d.badge.Details[i].Label = Text{Label: detail.Label.in(c)}
			}
			if callbacks := s.statusCallbacks; !d.activate && callbacks != nil {
				if callbacks.Open != nil {
					d.open = callbacks.Open(k.id)
				}
				if callbacks.Enabled != nil {
					d.disabled = !callbacks.Enabled(k.id)
				}
			}
			return d
		}, func(a, b display) bool {
			return a.badge.Icon == b.badge.Icon && reflect.DeepEqual(a, b)
		})
		ui.Dynamic(func() {
			d := value.Get()
			if current() == nil {
				return
			}
			b := d.badge
			if d.activate {
				b.Activate = func() {
					if next := current(); next != nil && next.Activate != nil {
						next.Activate()
					}
				}
			}
			s.badge(c, b, actions)
		})
	})
}

// badge is a plugin's Status capsule; a popover one opens its panel above
// it at its start (Anchor::BottomLeft, bottom_2).
func (s *State) badge(c *ui.Context, b StatusBadge, actions Actions) {
	p := theme.Of(c)
	if s.act.badges == nil {
		s.act.badges = map[string]*bool{}
	}
	open := s.act.badges[b.ID]
	if open == nil {
		open = new(bool)
		s.act.badges[b.ID] = open
	}
	if b.Activate == nil && s.statusCallbacks != nil && s.statusCallbacks.Open != nil {
		*open = s.statusCallbacks.Open(b.ID)
	}
	icon := b.Icon
	if icon == nil {
		icon = icons.Settings2
	}
	label := b.Label.in(c)
	trigger := chip(c, label, *open, func() {
		ui.Icon(icon).Style(style.FontSize(14))
		ui.Row().Style(style.Gap(8)).Children(func() {
			for _, sg := range b.Segment {
				chipText(c, sg.Text.in(c)).Style(style.TextColor(tone(p, sg.Tone)))
			}
			if len(b.Segment) == 0 {
				chipText(c, label)
			}
		})
	})
	if b.Activate == nil && s.statusCallbacks != nil && s.statusCallbacks.Enabled != nil {
		trigger.Disabled(!*open && !s.statusCallbacks.Enabled(b.ID))
	}
	var tip []string
	for _, d := range b.Details {
		line := d.Label.in(c)
		if d.Value != "" {
			line += ": " + d.Value
		}
		tip = append(tip, line)
	}
	kit.Tooltip(c, trigger, strings.Join(tip, "\n"))
	if b.Panel == nil {
		if b.Activate != nil {
			trigger.OnClick(b.Activate)
			return
		}
		trigger.OnClick(func() { actions.Badge(b.ID, "") })
		return
	}
	shown := ui.NewSignal(*open)
	trigger.HasPopup(ui.PopupDialog).Expanded(shown).OnClick(func() {
		next := !shown.Peek()
		if s.statusCallbacks == nil || s.statusCallbacks.SetOpen == nil || s.statusCallbacks.SetOpen(b.ID, next) {
			*open = next
			shown.Set(next)
		}
	})
	ui.Watch(shown.Get, func(on, _ bool) {
		if *open != on && s.statusCallbacks != nil && s.statusCallbacks.SetOpen != nil {
			s.statusCallbacks.SetOpen(b.ID, on)
		}
		*open = on
	})
	pn := b.Panel
	activityPanel(c, trigger, shown, 320, 12, func() {
		if s.statusCallbacks != nil && s.statusCallbacks.Render != nil && s.statusCallbacks.Render(c, b.ID) {
			return
		}
		if body := pn.Body.in(c); body != "" {
			ui.Text(body).Style(style.FontSize(kit.RowFont), style.TextColor(p.Foreground)).Selectable()
		} else {
			ui.Text(pn.Empty.in(c)).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
		}
		if len(pn.Buttons) > 0 {
			ui.Row().Style(style.Gap(8), style.Padding(8, 0, 0, 0), style.Justify(style.End)).Children(func() {
				for _, x := range pn.Buttons {
					text := x.Label.in(c)
					var bt ui.Element
					if x.Ghost {
						bt = kit.Ghost(c, text, false).Style(style.Padding(0, 8)).Children(func() { ui.Text(text).Style(style.FontSize(kit.RowFont)) })
					} else {
						bt = kit.Secondary(c, text)
					}
					bt.Style(style.Height(24)).OnClick(func() { actions.Badge(b.ID, x.ID) })
				}
			})
		}
	})
}

// progress is the running turn's task capsule, while steps remain: its
// done/total and a popover of the steps.
func (s *State) progress(c *ui.Context, ctx *Context) {
	type tally struct{ done, total int }
	counts := ui.NewMemo(func() tally {
		s.observe(ActivityPart)
		steps := ctx.Activity.Progress
		done := 0
		for _, st := range steps {
			if st.State == conversation.StepCompleted || st.State == conversation.StepSkipped {
				done++
			}
		}
		return tally{done, len(steps)}
	})
	// A progress update can land mid-press. Keep the trigger and popover
	// mounted while any tasks remain, and observe details only while open.
	visible := ui.NewMemo(func() bool { v := counts.Get(); return v.done < v.total })
	ui.Dynamic(func() {
		if !visible.Get() {
			s.act.progress = false
			return
		}
		trigger := chip(c, i18n.T(c, "task_progress"), s.act.progress, func() {
			ui.Icon(icons.Tasks).Style(style.FontSize(14))
			ui.Dynamic(func() {
				v := counts.Get()
				chipText(c, i18n.T(c, "composer_todo_count", "completed", v.done, "total", v.total))
			})
		}).HasPopup(ui.PopupDialog)
		open := activityToggle(trigger, &s.act.progress)
		activityPanel(c, trigger, open, 320, 12, func() {
			ui.ScrollView().Style(style.MaxHeight(320), style.PaddingStart(8)).Children(func() {
				type row struct {
					index    int
					step     conversation.Step
					animated bool
				}
				rows := ui.NewMemoFunc(func() []row {
					s.observe(ActivityPart)
					a := ctx.Activity
					items := make([]row, len(a.Progress))
					for i, step := range a.Progress {
						items[i] = row{i, step, step.State == conversation.StepInProgress && a.Connected && !a.Unsynced}
					}
					return items
				}, slices.Equal)
				ui.For(rows.Get, func(r row) int { return r.index }, func(r row) {
					conversation.Steps(c, []conversation.Step{r.step}, r.animated)
				})
			})
		})
	})
}

// working is a capsule whose icon is the loader (kit.Loader), the icon's
// size and in the chip's muted color, while the session is connected.
func working(c *ui.Context, icon *ui.SVG, label string, running, open bool) ui.Element {
	name := label
	if running {
		name += ": " + i18n.T(c, "chat_running")
	}
	return chip(c, name, open, func() {
		if running {
			kit.Loader(c, chipIcon)
		} else {
			ui.Icon(icon).Style(style.FontSize(chipIcon))
		}
		chipText(c, label)
	}).HasPopup(ui.PopupDialog)
}

// chipIcon is the size of a chip's icon, and of the busy mark in its place.
const chipIcon = 14

// count is one item has its own key.
func count(c *ui.Context, one, many string, n int) string {
	if n == 1 {
		return i18n.T(c, one)
	}
	return i18n.T(c, many, "count", n)
}

// Keep the busy mark mounted while output or other activity changes. The
// popover observes the full publication separately from its trigger.
type workChip struct {
	count   int
	running bool
}

func (s *State) commandActivity(c *ui.Context, ctx *Context, actions Actions) {
	type commands struct {
		running                []Command
		connected, unavailable bool
	}
	current := ui.NewMemo(func() *commands {
		s.observe(ActivityPart)
		a := commands{connected: ctx.Activity.Connected}
		if s.ActivityCallbacks != nil && s.ActivityCallbacks.CommandState != nil {
			a.connected, a.unavailable = s.ActivityCallbacks.CommandState()
		}
		for _, cmd := range ctx.Activity.Commands {
			if cmd.Status == CommandRunning || cmd.Status == CommandStopping {
				a.running = append(a.running, cmd)
			}
		}
		return &a
	})
	visibleChip := ui.NewMemo(func() workChip {
		a := current.Get()
		return workChip{len(a.running), len(a.running) > 0 && a.connected}
	})
	ui.Dynamic(func() {
		chip := visibleChip.Get()
		if chip.count == 0 {
			s.act.commands = false
			return
		}
		label := count(c, "background_one", "background_count", chip.count)
		trigger := working(c, icons.Terminal, label, chip.running, s.act.commands)
		open := activityToggle(trigger, &s.act.commands)
		activityPanel(c, trigger, open, 400, 8, func() {
			ui.Show(func() bool { return current.Get().unavailable }, func() {
				ui.Text(func() string { return i18n.T(c, "background_unavailable") }).Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).MutedForeground }))
			})
			ui.ScrollView().Style(style.MaxHeight(320), style.Gap(4)).Children(func() {
				expanded := ui.NewSignal(s.act.command)
				// The chip owns the number of rows. Each row owns its press
				// and clock while the output below it streams independently.
				for i := range chip.count {
					item := func() Command {
						if a := current.Get(); i < len(a.running) {
							return a.running[i]
						}
						return Command{}
					}
					head := ui.NewMemo(func() commandHeader {
						cmd := item()
						return commandHeader{cmd.ID, cmd.Command, cmd.Started, cmd.Status}
					})
					ui.Dynamic(func() {
						s.commandRow(c, head.Get(), chip.running, actions, expanded, func() string { return item().Output })
					})
				}
			})
		})
	})
	type ports struct {
		connected bool
		list      []service
	}
	visible := ui.NewMemoFunc(func() ports {
		a := current.Get()
		list := s.serviceList(a.running)
		return ports{len(list) > 0 && a.connected, list}
	}, func(a, b ports) bool { return a.connected == b.connected && slices.Equal(a.list, b.list) })
	ui.Dynamic(func() {
		p := visible.Get()
		s.serviceChips(c, p.list, p.connected, actions)
	})
}

// service is a port a running command listens on.
type service struct {
	port           int
	command, label string
	busy           bool
}

// serviceList is the ports the running commands listen on, each once, in
// the commands' order, with the first command serving it on one line.
func (s *State) serviceList(running []Command) []service {
	var list []service
	seen := map[int]bool{}
	for _, cmd := range running {
		for _, port := range cmd.Ports {
			if !seen[port] {
				seen[port] = true
				label, busy := s.serviceState(port)
				list = append(list, service{port, strings.Join(strings.Fields(cmd.Command), " "), label, busy})
			}
		}
	}
	return list
}

// serviceState is a port's shown label (with its local listener once
// forwarded) and whether its forward is being opened.
func (s *State) serviceState(port int) (string, bool) {
	label, busy := strconv.Itoa(port), false
	if s.ActivityCallbacks != nil {
		if s.ActivityCallbacks.ServiceLabel != nil {
			label = s.ActivityCallbacks.ServiceLabel(port)
		}
		if s.ActivityCallbacks.ServiceBusy != nil {
			busy = s.ActivityCallbacks.ServiceBusy(port)
		}
	}
	return label, busy
}

// A single port opens directly. Multiple ports share one activity chip
// and the same anchored, scrollable list layout as background commands.
func (s *State) services(c *ui.Context, running []Command, connected bool, actions Actions) {
	s.serviceChips(c, s.serviceList(running), connected, actions)
}

func (s *State) serviceChips(c *ui.Context, list []service, connected bool, actions Actions) {
	if len(list) < 2 {
		s.act.services = false
		if len(list) == 1 {
			s.serviceButton(c, list[0], connected, actions, nil)
		}
		return
	}
	label := i18n.T(c, "port_count", "count", len(list))
	trigger := working(c, icons.Globe, label, false, s.act.services)
	open := activityToggle(trigger, &s.act.services)
	activityPanel(c, trigger, open, 208, 8, func() {
		ui.ScrollView().Style(style.MaxHeight(320), style.Gap(4)).Children(func() {
			for _, item := range list {
				s.serviceButton(c, item, connected, actions, open)
			}
		})
	})
}

// serviceKey names one of this composer's port elements.
func (s *State) serviceKey(name string) string {
	return fmt.Sprintf("composer-%p-%s", s, name)
}

// serviceButton keeps the direct chip and each list row on the same
// forward, busy state and accessible command description.
func (s *State) serviceButton(c *ui.Context, item service, connected bool, actions Actions, open *ui.Signal[bool]) {
	label, busy := item.label, item.busy
	name := func() string { return i18n.T(c, "port_mappings") + ": " + strconv.Itoa(item.port) }
	key := s.serviceKey("service-" + strconv.Itoa(item.port))
	content := func() {
		if busy {
			kit.Loader(c, chipIcon)
		} else {
			ui.Icon(icons.Globe).Style(style.FontSize(chipIcon))
		}
		chipText(c, label)
	}
	var button ui.Element
	if open != nil {
		button = kit.GhostLook(c, ui.ButtonBase().Label(name), false).Key(key).Style(style.Width(style.Fill)).Style(style.Height(26), style.Padding(0, 8), style.Gap(8), style.Justify(style.Start)).Children(content)
	} else {
		button = chipLook(c, ui.ButtonBase().Key(key).Label(name), false, content).Style(style.Padding(0, 7))
	}
	button.Disabled(!connected || busy).Description(item.command).OnClick(func() {
		if open != nil {
			open.Set(false)
		}
		actions.OpenService(item.port)
	})
}

type commandHeader struct {
	ID, Command string
	Started     time.Time
	Status      CommandStatus
}

// commandRow is the status icon, the command (a click shows its output), the
// time it has run and Stop, a chevron until the row is hovered.
func (s *State) commandRow(c *ui.Context, cmd commandHeader, connected bool, actions Actions, expanded *ui.Signal[string], output func() string) {
	p := theme.Of(c)
	open := func() bool { return expanded.Get() == cmd.ID }
	status := i18n.T(c, "chat_running")
	if cmd.Status == CommandStopping {
		status = i18n.T(c, "chat_stopping")
	}
	ui.Column().Children(func() {
		row := ui.Row().Style(style.Height(24), style.Gap(8), style.Align(style.Center))
		hovered := ui.NewSignal(false)
		row.OnHover(hovered.Set)
		row.Children(func() {
			kit.Tooltip(c, ui.Icon(icons.Terminal).Style(style.FontSize(14), style.NoShrink(true), style.TextColor(p.MutedForeground)), status)
			text := strings.Join(strings.Fields(cmd.Command), " ")
			ui.ButtonBase().Label(text).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(24), style.Justify(style.Start), style.Cursor(style.CursorPointer)).Children(func() {
				ui.Text(text).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(p.MutedForeground))
			}).OnClick(func() {
				if expanded.Peek() == cmd.ID {
					s.act.command = ""
				} else {
					s.act.command = cmd.ID
				}
				expanded.Set(s.act.command)
			})
			clock := activityClock(c)
			ui.Text(func() string { return conversation.Elapsed(clock.Get().Sub(cmd.Started)) }).Style(style.FontSize(kit.CaptionFont), style.NoShrink(true), style.TextColor(p.MutedForeground))
			// Keep the pointer target alive when entering the row changes its glyph.
			label := i18n.T(c, "background_end")
			stop := kit.Ghost(c, label, false).Style(style.Size(24)).
				Disabled(func() bool {
					s.observe(ActivityPart)
					cb := s.ActivityCallbacks
					return !connected || cmd.Status == CommandStopping || cb != nil && cb.CommandBusy != nil && cb.CommandBusy(cmd.ID)
				}).OnClick(func() { actions.StopCommand(cmd.ID) })
			kit.Tooltip(c, stop, label)
			stop.Children(func() {
				ui.Dynamic(func() {
					icon := icons.ChevronRight
					switch {
					case hovered.Get():
						icon = icons.Square
					case open():
						icon = icons.ChevronDown
					}
					ui.Icon(icon).Style(style.FontSize(kit.IconFont))
				})
			})
		})
		ui.Show(open, func() {
			failed := func() bool {
				s.observe(ActivityPart)
				cb := s.ActivityCallbacks
				return cb != nil && cb.CommandError != nil && cb.CommandError(cmd.ID)
			}
			ui.Show(failed, func() {
				ui.Text(func() string { return i18n.T(c, "background_unavailable") }).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
			}, func() {
				ui.Show(func() bool { return output() != "" }, func() {
					ui.ScrollView().Style(style.MaxHeight(160), style.Margin(6, 0, 4, 0), style.Padding(8, 12), style.Radius(p.Radius), style.Background(p.Background)).Children(func() {
						ui.Text(output).Style(style.Font("monospace"), style.FontSize(kit.CaptionFont), style.LineHeight(18.0/12), style.TextColor(p.MutedForeground)).Selectable()
					})
				})
			})
		})
	})
}

// subagents is the running subagents' capsule and its picker, a row each
// opening its session.
func (s *State) subagents(c *ui.Context, ctx *Context, actions Actions) {
	visibleChip := ui.NewMemo(func() workChip {
		s.observe(ActivityPart)
		if ctx.Readonly {
			return workChip{}
		}
		a := ctx.Activity
		running := false
		for _, child := range a.Children {
			running = running || !child.Unsynced && child.Status.Active()
		}
		return workChip{len(a.Children), a.Connected && !a.Unsynced && running}
	})
	ui.Dynamic(func() {
		chip := visibleChip.Get()
		if chip.count == 0 {
			s.act.children = false
			return
		}
		label := count(c, "composer_subagent_one", "composer_subagent_count", chip.count)
		trigger := working(c, icons.Bot, label, chip.running, s.act.children)
		open := activityToggle(trigger, &s.act.children)
		activityPanel(c, trigger, open, 360, 8, func() {
			s.subagentRows(c, ctx, chip.count, actions, open)
		})
	})
}

func (s *State) subagentRows(c *ui.Context, ctx *Context, count int, actions Actions, open *ui.Signal[bool]) {
	type item struct {
		child      conversation.Child
		live, stop bool
	}
	ui.ScrollView().Style(style.MaxHeight(6*28), style.Gap(2)).Children(func() {
		for i := range count {
			current := ui.NewMemo(func() item {
				s.observe(ActivityPart)
				a := ctx.Activity
				if i >= len(a.Children) {
					return item{}
				}
				k := a.Children[i]
				stop := s.ActivityCallbacks != nil && s.ActivityCallbacks.StopChild != nil && (k.Status == conversation.ChildRunning || k.Status == conversation.ChildStopping)
				return item{k, a.Connected && !a.Unsynced, stop}
			})
			ui.Dynamic(func() {
				v := current.Get()
				k := v.child
				name := k.Title
				if name == "" {
					name = i18n.T(c, "chat_child")
				}
				if !v.stop {
					s.subagentRow(c, k, name, v.live, actions, open).Style(style.Width(style.Fill))
					return
				}
				ui.Row().Style(style.Gap(2), style.Align(style.Center)).Children(func() {
					s.subagentRow(c, k, name, v.live, actions, open).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0))
					kit.IconButton(c, icons.Square, i18n.T(c, "subagent_stop"), 24, false).
						Disabled(func() bool {
							s.observe(ActivityPart)
							cb := s.ActivityCallbacks
							return !ctx.Activity.Connected || k.Status == conversation.ChildStopping || cb == nil || cb.StopChild == nil || cb.ChildBusy != nil && cb.ChildBusy(k.ID)
						}).OnClick(func() {
						if cb := s.ActivityCallbacks; cb != nil && cb.StopChild != nil {
							cb.StopChild(k.ID)
						}
					})
				})
			})
		}
	})
}

// subagentRow is a subagent's identicon, title and running time; a click opens
// its session.
func (s *State) subagentRow(c *ui.Context, k conversation.Child, name string, live bool, actions Actions, open *ui.Signal[bool]) ui.Element {
	row := kit.Ghost(c, name, false).Style(style.Height(26), style.Padding(0, 8), style.Gap(8), style.Justify(style.Start)).
		Children(func() {
			kit.ChildAvatarState(c, k.ID, k.Avatar, 16, live && !k.Unsynced && k.Status.Active())
			muted := func() style.Color { return theme.Of(c).MutedForeground }
			ui.Text(name).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.TextColor(muted))
			ui.Show(func() bool {
				s.observe(ActivityPart)
				return live && !k.Unsynced && s.ActivityCallbacks != nil && s.ActivityCallbacks.ChildElapsed != nil
			}, func() {
				clock := activityClock(c)
				elapsed := ui.NewMemo(func() string {
					s.observe(ActivityPart)
					if cb := s.ActivityCallbacks; cb != nil && cb.ChildElapsed != nil {
						return cb.ChildElapsed(k.ID, clock.Get())
					}
					return ""
				})
				ui.Show(func() bool { return elapsed.Get() != "" }, func() {
					ui.Text(elapsed).Style(style.FontSize(kit.CaptionFont), style.NoShrink(true), style.TextColor(muted))
				})
			})
		}).OnClick(func() {
		open.Set(false)
		actions.OpenChild(k.ID)
	})
	status := "chat_running"
	if k.Status == conversation.ChildQueued {
		status = "turn_queued"
	} else if k.Status == conversation.ChildStopping {
		status = "chat_stopping"
	}
	kit.Tooltip(c, row, i18n.T(c, status))
	return row
}

// A mounted panel owns the timer, never the window or the draft.
func activityClock(c *ui.Context) *ui.Signal[time.Time] {
	now := ui.NewSignal(c.Now())
	var tick func()
	var cancel func()
	tick = func() { now.Set(c.Now()); cancel = c.After(time.Second, tick) }
	cancel = c.After(time.Second, tick)
	ui.OnCleanup(func() { cancel() })
	return now
}

func activityToggle(trigger ui.Element, state *bool) *ui.Signal[bool] {
	open := ui.NewSignal(*state)
	trigger.Expanded(open).OnClick(func() { open.Set(!open.Peek()) })
	ui.Watch(open.Get, func(on, _ bool) { *state = on })
	return open
}

func activityPanel(c *ui.Context, trigger ui.Element, open *ui.Signal[bool], width, pad float32, body func()) {
	kit.Popover(c, trigger, open, func(panel ui.Element) {
		panel.Style(style.Width(width+2*pad), style.Padding(pad), style.Gap(0)).Children(body)
	}, ui.Placement{Side: ui.SideTop, Align: style.Start, Offset: 8})
}
