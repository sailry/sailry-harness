// Menu's motion and Select's chevron are adapted from Lobe MyGo's
// overlay.DropdownMenu and field.Select (github.com/lobehub/lobe-mygo
// pkg/overlay/dropdown.go and pkg/field/select.go at 5b3ecde):
//
// MIT License
//
// Copyright (c) 2026 LobeHub
//
// Permission is hereby granted, free of charge, to any person obtaining a
// copy of this software and associated documentation files (the
// "Software"), to deal in the Software without restriction, including
// without limitation the rights to use, copy, modify, merge, publish,
// distribute, sublicense, and/or sell copies of the Software, and to
// permit persons to whom the Software is furnished to do so, subject to
// the following conditions:
//
// The above copyright notice and this permission notice shall be included
// in all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS
// OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF
// MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT.
// IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY
// CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT,
// TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE
// SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.
//
// Changes: Kit's rows, panel and trigger as below, kept from before the
// port; from the source, the panel's popup motion from its attached
// origin, the rows' color transition and the chevron turning while the
// select is open, with the ease inlined.

package kit

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Menu describes Kit rows in a native MenuBase. The menu is populated when
// opened. A selection dispatches its index through the same builder so that
// Chosen works at the point where the caller defined the action.
type Menu struct {
	collect bool
	items   []*Item
	n       *int // the items counted, shared with the submenus
	chosen  int
	tail    func(*Menu)
}

// Item is a row of a Menu, set up by its methods before Chosen.
type Item struct {
	menuItemLook
	m    *Menu
	mark func()
	act  func()
	sub  *Menu
}

type menuItemLook struct {
	index                     int
	label, trailing, shortcut string
	description               string
	badge                     string
	badgeTone                 Tone
	icon                      *ui.SVG
	image                     bool
	tint                      [2]s.Color
	checked, danger, disabled bool
	warning                   bool
	separator                 bool
	action                    string
}

// Chosen replays the current builder on activation. Keep plain rows and
// keyboard focus across publications with identical presentation. Custom
// callbacks can capture new state even when their labels are identical.
func sameMenu(a, b *Menu) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.tail != nil || b.tail != nil || len(a.items) != len(b.items) {
		return false
	}
	for i, x := range a.items {
		y := b.items[i]
		if x.menuItemLook != y.menuItemLook || x.act != nil || y.act != nil || x.mark != nil || y.mark != nil || !sameMenu(x.sub, y.sub) {
			return false
		}
	}
	return true
}

// MenuOptions place a Menu and set its look. At and Self attach the menu's
// point Self to the trigger's point At (below, lined up with its start,
// when both are zero), 4 apart; MaxHeight scrolls longer menus; Match
// makes the menu as wide as its trigger, as a select's dropdown. Checked
// items always show the selected fill (Palette.Selected), never a check.
type MenuOptions struct {
	At, Self  s.Anchor
	MaxHeight float32
	Match     bool
	// CheckRight and Fill are kept for callers written before checked
	// items lost their check mark; both are ignored now that every checked
	// item shows the selected fill.
	CheckRight  bool
	Fill        bool
	modelPicker func(*ui.Context, string, *ui.Signal[bool]) bool
}

// A mounted trigger owns its open signal. Programmatic opens can precede
// mounting the trigger; SweepMenus forgets those that never mounted.
type menuEntry struct {
	open    *ui.Signal[bool]
	mounted int
	used    bool
}

var windowMenus = make(map[*ui.Context]map[string]*menuEntry)

func menuState(c *ui.Context, id string) *menuEntry {
	entries := windowMenus[c]
	if entries == nil {
		entries = make(map[string]*menuEntry)
		windowMenus[c] = entries
	}
	entry := entries[id]
	if entry == nil {
		entry = &menuEntry{open: ui.NewSignal(false)}
		entries[id] = entry
	}
	entry.used = true
	return entry
}

func OpenMenu(c *ui.Context, id string, open bool) {
	if open || windowMenus[c][id] != nil {
		menuState(c, id).open.Set(open)
	}
}

// MenuOpen follows a mounted trigger's open signal in a binding.
func MenuOpen(c *ui.Context, id string) bool {
	entry := windowMenus[c][id]
	return entry != nil && entry.open.Get()
}

// SweepMenus drops orphan programmatic requests without disturbing mounted triggers.
func SweepMenus(c *ui.Context) {
	entries := windowMenus[c]
	for id, entry := range entries {
		if entry.mounted == 0 && !entry.used {
			delete(entries, id)
		}
		entry.used = false
	}
	if len(entries) == 0 {
		delete(windowMenus, c)
	}
}

// MenuButton mounts the trigger once. Native MenuParts manage pointer, keys,
// disabled items, focus return, submenus and dismissal.
func MenuButton(c *ui.Context, id string, look func(ui.Element), build func(*Menu), options ...MenuOptions) ui.Element {
	var o MenuOptions
	if len(options) > 0 {
		o = options[0]
	}
	entry := menuState(c, id)
	entry.mounted++
	ui.OnCleanup(func() {
		entry.mounted--
		if entry.mounted == 0 {
			delete(windowMenus[c], id)
			if len(windowMenus[c]) == 0 {
				delete(windowMenus, c)
			}
		}
	})
	parts := ui.MenuBase(entry.open)
	look(parts.Trigger)
	// MenuParts stores placement by value. Keep the trigger and open signal
	// mounted, replacing only the popup subscription if its placement changes.
	popup := func(place ui.Placement) {
		parts.Popup(func(panel ui.Element) {
			layer(c, func() {
				menuPanel(c, panel, o.MaxHeight).Style(popupMotion(place.Side))
				if o.modelPicker != nil && o.modelPicker(c, id, entry.open) {
					return
				}
				items := ui.NewMemoFunc(func() *Menu {
					m := &Menu{collect: true}
					build(m)
					return m
				}, sameMenu)
				ui.Dynamic(func() {
					m := items.Get()
					m.rows(c, parts, parts, o, func(index int) { build(&Menu{chosen: index}) })
					if m.tail != nil {
						ui.Dynamic(func() {
							tail := &Menu{collect: true}
							m.tail(tail)
							tail.rows(c, parts, parts, o, func(index int) { m.tail(&Menu{chosen: index}) })
						})
					}
				})
			})
		}, place)
	}
	if o.At == 0 && o.Self == 0 {
		popup(menuPlacement(ui.LeftToRight, o))
	} else {
		// Dispose the previous layer before reusing the same MenuParts.
		ui.Watch(func() ui.Placement { return menuPlacement(c.Direction(), o) }, func(place, _ ui.Placement) { popup(place) })
	}
	return parts.Trigger
}

func menuPlacement(direction ui.Direction, o MenuOptions) ui.Placement {
	p := ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 4, MatchWidth: o.Match}
	at, self := o.At, o.Self
	if at == 0 && self == 0 {
		return p
	}
	switch {
	case top(at) && bottom(self):
		p.Side = ui.SideTop
	case bottom(at) && top(self):
		p.Side = ui.SideBottom
	default:
		p.Side = ui.SideLeft
		if end(at) && !end(self) {
			p.Side = ui.SideRight
		}
		if (at == s.AnchorEnd || at == s.AnchorStart || at == s.AnchorTopEnd || at == s.AnchorTopStart || at == s.AnchorBottomEnd || at == s.AnchorBottomStart) && direction == ui.RightToLeft {
			if p.Side == ui.SideLeft {
				p.Side = ui.SideRight
			} else {
				p.Side = ui.SideLeft
			}
		}
		if bottom(self) {
			p.Align = s.End
		} else if !top(self) {
			p.Align = s.Center
		}
		return p
	}
	switch self {
	case s.AnchorTop, s.AnchorBottom:
		p.Align = s.Center
	case s.AnchorTopEnd, s.AnchorBottomEnd:
		p.Align = s.End
	case s.AnchorTopLeft, s.AnchorBottomLeft:
		if direction == ui.RightToLeft {
			p.Align = s.End
		}
	case s.AnchorTopRight, s.AnchorBottomRight:
		if direction != ui.RightToLeft {
			p.Align = s.End
		}
	}
	return p
}

func menuPanel(c *ui.Context, panel ui.Element, maxH float32) ui.Element {
	size := c.Size()
	return Floating(c, panel).Style(s.Padding(4), s.Gap(2), s.MinWidth(128), s.MaxWidth(500), s.Overflow(s.Scroll), s.MaxHeight(func() float32 {
		h := max(0, size.Get().Height-16)
		if maxH > 0 {
			return min(h, maxH)
		}
		return h
	}))
}

var menuRow = &ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: EaseOut}, Colors: true}
var chevronTurn = &ui.Transition{Animation: menuRow.Animation, Pose: true}

// next counts an item of the menu or of one of its submenus.
func (m *Menu) next() int {
	if m.n == nil {
		m.n = new(int)
	}
	*m.n++
	return *m.n
}

// DynamicTail appends a reactive group to a MenuButton. Its indices are
// local so asynchronous choices cannot shift the fixed rows or dismiss them.
func (m *Menu) DynamicTail(build func(*Menu)) {
	if m.collect {
		m.tail = build
	}
}

// Item adds an item labeled label.
func (m *Menu) Item(label string) *Item {
	it := &Item{m: m, menuItemLook: menuItemLook{index: m.next(), label: label}}
	if m.collect {
		m.items = append(m.items, it)
	}
	return it
}

// Submenu adds an item labeled label opening a submenu that build fills,
// as Kit's PopupMenu submenus: it opens as the pointer moves onto it or
// clicks it, and for Right; its items are chosen as the menu's.
func (m *Menu) Submenu(label string, build func(m *Menu)) *Item {
	it := m.Item(label)
	sub := &Menu{collect: m.collect, n: m.n, chosen: m.chosen}
	build(sub)
	it.sub = sub
	return it
}

// Separator adds a line between groups of items.
func (m *Menu) Separator() {
	m.next()
	if m.collect {
		m.items = append(m.items, &Item{menuItemLook: menuItemLook{separator: true}})
	}
}

// Icon shows icon in the item's left slot.
func (it *Item) Icon(icon *ui.SVG) *Item { it.icon = icon; return it }

// Mark draws the item's left slot itself, centered in MenuMark DIP: a
// mark no single SVG holds, as a team's or role's avatar.
func (it *Item) Mark(draw func()) *Item { it.mark = draw; return it }

// MenuMark is the side of the left slot an item's Mark draws in.
const MenuMark = 16

// Image shows mark in the item's left slot in its own colors, as a brand
// mark (icons.BrandColor); a nil mark leaves the slot empty.
func (it *Item) Image(mark *ui.SVG) *Item { it.icon, it.image = mark, mark != nil; return it }

// Checked marks the item chosen with the selected fill (Palette.Selected),
// never a check mark: rows keep one width and the trailing slot stays for
// the item's own text.
func (it *Item) Checked(on bool) *Item { it.checked = on; return it }

// Description shows a muted line under the label: the item is drawn as a
// ChoiceRow, its icon in a tile and, when checked, in the selected fill.
func (it *Item) Description(text string) *Item { it.description = text; return it }

// Tint colors the tile of an item with a description, as
// Choice.Tint; without one they are neutral.
func (it *Item) Tint(tint [2]s.Color) *Item { it.tint = tint; return it }

// Warning draws the description of an item in the warning color, for a
// choice with a risk the user should read before taking it.
func (it *Item) Warning() *Item { it.warning = true; return it }

// Trailing shows muted text after the label.
func (it *Item) Trailing(text string) *Item { it.trailing = text; return it }

// Badge shows a small pill tag at the trailing end of the item row.
func (it *Item) Badge(text string, tone Tone) *Item {
	it.badge, it.badgeTone = text, tone
	return it
}

// Shortcut shows the keys that do the same, muted, at the end.
func (it *Item) Shortcut(text string) *Item { it.shortcut = text; return it }

// Danger colors the item as a destructive action.
func (it *Item) Danger() *Item { it.danger = true; return it }

// Disabled keeps the item from being chosen.
func (it *Item) Disabled(off bool) *Item { it.disabled = off; return it }

// Action adds an extra-small ghost button labeled label after the label,
// as the host Update button; pressing it runs fn and closes the menu
// without choosing the item.
func (it *Item) Action(label string, fn func()) *Item {
	it.action, it.act = label, fn
	return it
}

// Chosen reports whether the item was chosen; it closes the menu.
func (it *Item) Chosen() bool { return !it.m.collect && it.index == it.m.chosen }

func (m *Menu) rows(c *ui.Context, parts, root *ui.MenuParts, o MenuOptions, choose func(int)) {
	slot := false
	for _, it := range m.items {
		slot = slot || it.icon != nil || it.mark != nil
	}
	for i, it := range m.items {
		if it.separator {
			if i > 0 && i < len(m.items)-1 {
				parts.Separator().Style(s.Height(1), s.Margin(4, -4), s.Background(func() s.Color { return theme.Of(c).Separator() }), s.Shrink(0))
			}
			continue
		}
		var row ui.Element
		var child *ui.MenuParts
		switch {
		case it.sub != nil:
			child = parts.Submenu()
			row = child.Trigger
		case it.checked:
			row = parts.CheckItem(ui.NewSignal(true))
		default:
			row = parts.Item()
		}
		row.Label(it.label).Disabled(it.disabled).FocusRing(false).Style(s.PaddingX(8), s.Gap(4), s.Align(s.Center), s.Shrink(0), ui.Animate(menuRow), s.Dynamic(func() s.Attr {
			p := theme.Of(c)
			ink := p.PopoverForeground
			if it.danger {
				ink = p.Danger
			}
			if it.disabled {
				ink = p.MutedForeground
			}
			base := s.Of(s.Radius(min(p.Radius, 8)), s.TextColor(ink))
			if it.checked {
				return s.Of(base, s.Background(p.SelectionAccent()))
			}
			if it.disabled {
				return base
			}
			if !it.danger {
				ink = p.HoverForeground
			}
			return s.Of(base, s.Focused(s.Background(p.Hover), s.TextColor(ink)))
		}))
		if it.description != "" {
			row.Style(s.Padding(6, 8), s.Gap(10))
			if o.Match {
				row.Style(s.Width(s.Fill))
			} else {
				row.Style(s.MaxWidth(400))
			}
			row.Children(func() {
				choiceContent(c, Choice{Label: it.label, Description: it.description, Badge: it.badge, BadgeTone: it.badgeTone, Icon: it.icon, Tint: it.tint, Checked: it.checked, Warning: it.warning, Disabled: it.disabled})
			})
		} else {
			row.Style(s.Height(30)).Children(func() { it.content(c, root, slot) })
		}
		if child != nil {
			child.Popup(func(panel ui.Element) { menuPanel(c, panel, 0); it.sub.rows(c, child, root, o, choose) })
		} else {
			row.OnClick(func() { choose(it.index) })
		}
	}
}

func (it *Item) content(c *ui.Context, root *ui.MenuParts, slot bool) {
	if slot {
		box := ui.Box().Style(s.Size(12), s.Shrink(0))
		switch {
		case it.mark != nil:
			box.Style(s.Size(MenuMark), s.Align(s.Center), s.Justify(s.Center)).Children(it.mark)
		case it.image:
			box.Style(s.Size(14)).Children(func() { ui.Image(it.icon).Style(s.Size(14)) })
		case it.icon != nil:
			box.Children(func() { ui.Icon(it.icon).Style(s.FontSize(12)) })
		}
	}
	muted := s.TextColor(func() s.Color { return theme.Of(c).MutedForeground })
	ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(12), s.Align(s.Center)).Children(func() {
		Level(c, ui.Text(it.label).Style(s.FontSize(RowFont), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0)), RowFont, it.label)
		if it.badge != "" {
			Badge(c, it.badge, it.badgeTone).Style(s.Shrink(0))
		}
		if it.trailing != "" {
			ui.Text(it.trailing).Style(s.FontSize(RowFont), s.SingleLine(true), s.Shrink(0), muted)
		}
		if it.action != "" {
			GhostLook(c, ui.ButtonBase().Label(it.action), false).Style(s.Height(20), s.PaddingX(6), s.Shrink(0)).Children(func() { ui.Text(it.action).Style(s.FontSize(RowFont)) }).OnClick(func() {
				root.Close()
				if it.act != nil {
					it.act()
				}
			})
		}
		if it.shortcut != "" {
			ui.Text(it.shortcut).Style(s.FontSize(RowFont), s.SingleLine(true), s.Shrink(0), muted)
		}
		if it.sub != nil {
			ui.Icon(icons.ChevronRight).Style(s.FontSize(12), s.Shrink(0), muted)
		}
	})
}

// Choice is what a ChoiceRow shows.
type Choice struct {
	Label, Description string
	Badge              string
	BadgeTone          Tone
	// Icon shows in a tile before the texts; a row without one has no tile.
	Icon *ui.SVG
	// Tint is the tile's color, one of theme.Tints or Tint's; the zero
	// value is the neutral gray tile.
	Tint [2]s.Color
	// Checked marks the choice taken: the selected fill (Palette.Selected)
	// and a stronger tile, never a check.
	Checked bool
	// Warning draws the description in the warning color.
	Warning bool
	// Disabled mutes the label.
	Disabled bool
	// Highlighted fills the row: the pointer is over it or the keys are on
	// it.
	Highlighted bool
}

const (
	// choiceTile is the side of a ChoiceRow's tile, choiceIcon its icon's.
	choiceTile = 28
	choiceIcon = 16
	// choiceTint is how strongly the tint fills the tile, choiceTintChecked
	// on the choice taken.
	choiceTint        = 0.14
	choiceTintChecked = 0.3
)

// ChoiceRow uses the same tile and two-line layout as described menu rows.
func ChoiceRow(c *ui.Context, row ui.Element, o Choice) ui.Element {
	return row.Style(s.Padding(6, 8), s.Gap(10), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer), ui.Animate(menuRow), s.Dynamic(func() s.Attr {
		p := theme.Of(c)
		ink := p.PopoverForeground
		if o.Disabled {
			ink = p.MutedForeground
		}
		base := s.Of(s.TextColor(ink), s.Radius(min(p.Radius, 8)))
		if o.Checked {
			return s.Of(base, s.Background(p.SelectionAccent()))
		}
		if o.Highlighted && !o.Disabled {
			return s.Of(base, s.Background(p.Hover))
		}
		return base
	})).Children(func() { choiceContent(c, o) })
}

func choiceContent(c *ui.Context, o Choice) {
	if o.Icon != nil {
		tint := o.Tint
		if tint == ([2]s.Color{}) {
			tint = theme.Tints[len(theme.Tints)-1]
		}
		strength := float32(choiceTint)
		if o.Checked {
			strength = choiceTintChecked
		}
		ui.Row().Style(s.Size(choiceTile), s.Shrink(0), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Dynamic(func() s.Attr {
			accent := tint[1]
			if theme.Of(c).Dark {
				accent = tint[0]
			}
			return s.Of(s.Background(accent.Alpha(strength)), s.TextColor(accent))
		})).Children(func() { ui.Icon(o.Icon).Style(s.FontSize(choiceIcon)) })
	}
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(1)).Children(func() {
		ui.Text(o.Label).Style(s.FontSize(RowFont), s.LineHeight(1.3), s.SingleLine(true), s.Width(s.Fill), s.MinWidth(0))
		if o.Description != "" {
			ui.Text(o.Description).Style(s.FontSize(RowFont), s.LineHeight(1.3), s.TextColor(func() s.Color {
				if o.Warning && !o.Disabled {
					return theme.Of(c).Warning
				}
				return theme.Of(c).MutedForeground
			}))
		}
	})
	if o.Badge != "" {
		Badge(c, o.Badge, o.BadgeTone).Style(s.Shrink(0))
	}
}

func top(a s.Anchor) bool {
	return a == s.AnchorTopLeft || a == s.AnchorTop || a == s.AnchorTopRight || a == s.AnchorTopStart || a == s.AnchorTopEnd
}

func bottom(a s.Anchor) bool {
	return a == s.AnchorBottomLeft || a == s.AnchorBottom || a == s.AnchorBottomRight || a == s.AnchorBottomStart || a == s.AnchorBottomEnd
}

func end(a s.Anchor) bool {
	return a == s.AnchorRight || a == s.AnchorEnd || a == s.AnchorTopEnd || a == s.AnchorBottomEnd || a == s.AnchorTopRight || a == s.AnchorBottomRight
}

// Select binds the chosen value. A choice writes the signal only when it changes.
func Select(c *ui.Context, id, label string, chosen *ui.Signal[string], options []string, disabled bool, values ...[]string) ui.Element {
	choices := make([]SelectOption, len(options))
	for i, option := range options {
		choices[i] = SelectOption{Value: option, Label: option}
		if len(values) > 0 {
			choices[i].Value = values[0][i]
		}
	}
	return SelectField(c, id, chosen, SelectProps{Label: label, Options: choices, Disabled: disabled})
}

// SelectOption is one choice of a SelectField: the value chosen and the
// label shown for it.
type SelectOption struct {
	Value, Label string
	// Image, when an option has one, shows before the labels in the menu
	// in its own colors, as a brand's mark.
	Image *ui.SVG
	// Disabled keeps the option from being chosen.
	Disabled bool
}

// SelectProps is what a SelectField shows.
type SelectProps struct {
	// Label names the trigger for assistive technology.
	Label string
	// Placeholder shows, muted, while chosen is none of the options;
	// without one the trigger shows chosen itself.
	Placeholder string
	Options     []SelectOption
	Disabled    bool
	// Footer appends extra menu actions (such as a refresh item) inside the
	// select dropdown after Options.
	Footer func(*Menu)
}

// SelectTrigger binds its label, placeholder color and chevron to live values.
func SelectTrigger(c *ui.Context, b ui.Element, shown func() string, placeholder, open func() bool) ui.Element {
	return selectFrame(c, b).Children(func() {
		ui.Text(shown).Style(s.FontSize(RowFont), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.Dynamic(func() s.Attr {
			if placeholder() {
				return s.TextColor(theme.Of(c).MutedForeground)
			}
			return s.Attr{}
		}))
		selectChevron(c, open)
	})
}

func selectFrame(c *ui.Context, b ui.Element) ui.Element {
	return b.FocusRing(false).Style(
		s.Padding(6, 10), s.MinHeight(28), s.Gap(8), s.MinWidth(140), s.Radius(func() float32 { return c.Theme().Radius }),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface),
		s.Hover(s.BorderColor(s.Palette.BorderStrong)), s.Focused(s.BorderColor(s.Palette.Accent)),
		s.Disabled(s.Opacity(.5)), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Cursor(s.CursorPointer),
	)
}

func selectChevron(c *ui.Context, open func() bool) {
	ui.Icon(icons.ChevronDown).Style(s.FontSize(14), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }), s.Shrink(0), s.When(open, s.Rotate(180)), ui.Animate(chevronTurn))
}

// SelectField shows the current option, or the placeholder for an unmatched value.
func SelectField(c *ui.Context, id string, chosen *ui.Signal[string], o SelectProps) ui.Element {
	shown := func() (string, bool) {
		value := chosen.Get()
		for _, option := range o.Options {
			if option.Value == value {
				return option.Label, false
			}
		}
		if o.Placeholder != "" {
			return o.Placeholder, true
		}
		return value, false
	}
	return MenuButton(c, id, func(b ui.Element) {
		SelectTrigger(c, b.Label(o.Label).Disabled(o.Disabled), func() string { v, _ := shown(); return v }, func() bool { _, p := shown(); return p }, func() bool { return MenuOpen(c, id) })
	}, func(m *Menu) {
		for _, option := range o.Options {
			if m.Item(option.Label).Image(option.Image).Checked(option.Value == chosen.Peek()).Disabled(option.Disabled).Chosen() && option.Value != chosen.Peek() {
				chosen.Set(option.Value)
			}
		}
		if o.Footer != nil {
			o.Footer(m)
		}
	}, MenuOptions{MaxHeight: 320, Match: true})
}
