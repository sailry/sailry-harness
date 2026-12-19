//go:build !mygo1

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

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Menu is Kit's DropdownMenu, the one left-click menu of the app, built on
// MyGo's headless MenuBase: MyGo's drawn menus (PopoverMenuButton) paint the
// window's Background and highlight with the saturated Accent, and its Theme
// has no menu slot to set them once. The panel is a floating layer as the
// app's popovers (Palette.Floating, MyGo's popover radius, border and
// shadow); rows are Kit's: 30 high, 8 apart from the edges, the highlight in
// accent.background with accent.foreground, a left slot holding the icon,
// then the label, a muted trailing text or action, and the shortcut; the
// checked item is drawn in the selected fill, never with a check mark. An item with
// a description is a ChoiceRow. Keys, focus and roles are MenuBase's.
// Right-click menus stay the system's (ContextMenu).
//
// Build items in the order they show; an item draws once Chosen asks
// whether it was chosen, which is true in the pass after its click.
type Menu struct {
	collect bool
	items   []*Item
	n       *int // the items counted, shared with the submenus
	chosen  int
}

// Item is a row of a Menu, set up by its methods before Chosen.
type Item struct {
	m                         *Menu
	index                     int
	label, trailing, shortcut string
	description               string
	badge                     string
	badgeTone                 Tone
	icon                      *ui.SVG
	image                     bool
	mark                      func()
	tint                      [2]ui.Color
	checked, danger, disabled bool
	warning                   bool
	separator                 bool
	action                    string
	act                       func()
	sub                       *Menu
}

// MenuOptions place a Menu and set its look. At and Self attach the menu's
// point Self to the trigger's point At (below, lined up with its start,
// when both are zero), 4 apart; MaxHeight scrolls longer menus; Match
// makes the menu as wide as its trigger, as a select's dropdown. Checked
// items always show the selected fill (Palette.Selected), never a check.
type MenuOptions struct {
	At, Self  ui.Anchor
	MaxHeight float32
	Match     bool
	// CheckRight and Fill are kept for callers written before checked
	// items lost their check mark; both are ignored now that every checked
	// item shows the selected fill.
	CheckRight   bool
	Fill         bool
	modelKind    ModelKind
	currentModel string
	modelOptions func() ModelSelectProps
}

// SetModelSelection lets a product-specific menu share cancellation with
// regular model controls while retaining its own rows and pricing.
func (o *MenuOptions) SetModelSelection(kind ModelKind, current string) {
	o.modelKind, o.currentModel = kind, current
}

// SetModelPicker offers a product menu to the assembly renderer. Options
// are requested only while open and when a replacement is installed.
func (o *MenuOptions) SetModelPicker(kind ModelKind, current string, options func() ModelSelectProps) {
	o.SetModelSelection(kind, current)
	o.modelOptions = options
}

// menuOpen keys the open state of the menus, by their id, on the root.
type menuOpen struct{}

// menuEntry is a menu's state: whether it shows, and whether it was asked
// for since the last SweepMenus.
type menuEntry struct{ open, used bool }

// MenuButton makes a menu button whose trigger look styles, with a Menu
// that build fills while it shows. id names the menu among the window's,
// keeping whether it shows across frames.
func MenuButton(c *ui.Context, id string, look func(b ui.Element), build func(m *Menu), options ...MenuOptions) ui.Element {
	var o MenuOptions
	if len(options) > 0 {
		o = options[0]
	}
	open := menuState(c, id)
	var selection *ModelSelection
	if *open && o.modelKind != "" {
		selection = TrackModelSelection(c, open, ModelSelectionRequest{Owner: id, Placement: "menu", Model: o.currentModel, Kinds: []ModelKind{o.modelKind}})
	}
	parts := ui.MenuBase(c, open)
	b := parts.Trigger
	look(b)
	if !*open {
		return b
	}
	m := &Menu{collect: true}
	build(m)
	var ch choice
	parts.Popup(func(panel ui.Element) {
		layer(c, open, func() {
			placeMenu(c, panel, b, o)
			if selection != nil && o.modelOptions != nil && HasModelPicker(c) {
				props := o.modelOptions()
				props.Model, props.Kinds = o.currentModel, []ModelKind{o.modelKind}
				props.SelectionOwner, props.Placement = id, "menu"
				if RenderModelPicker(c, open, props) {
					return
				}
			}
			m.rows(c, parts, o, &ch)
		})
	})
	if ch.chosen != 0 && ch.act == nil {
		build(&Menu{chosen: ch.chosen})
	}
	if ch.act != nil {
		*open = false
		ch.act()
	}
	return b
}

// OpenMenu opens or closes the MenuButton named id from the app, as a row
// opening its submenu on hover.
func OpenMenu(c *ui.Context, id string, open bool) {
	*menuState(c, id) = open
}

// MenuOpen reports whether the MenuButton named id shows its menu, as a
// trigger turning its chevron while open.
func MenuOpen(c *ui.Context, id string) bool { return *menuState(c, id) }

// menuState is whether the menu named id shows.
func menuState(c *ui.Context, id string) *bool {
	states := ui.Local(c.Root(), menuOpen{}, func() map[string]*menuEntry { return map[string]*menuEntry{} })
	entry := (*states)[id]
	if entry == nil {
		entry = &menuEntry{}
		(*states)[id] = entry
	}
	entry.used = true
	return &entry.open
}

// SweepMenus forgets the menus that no frame asked for since the last call:
// a menu whose button is gone neither stays in the window's state nor comes
// back open with its button. The window calls it once a frame, before it
// builds; the menus of the frame before are kept, with the clicks they took.
func SweepMenus(c *ui.Context) {
	states := ui.Local(c.Root(), menuOpen{}, func() map[string]*menuEntry { return map[string]*menuEntry{} })
	for id, entry := range *states {
		if !entry.used {
			delete(*states, id)
		}
		entry.used = false
	}
}

var (
	// menuRow eases a row's highlight in and out (Lobe's menuItemTransition).
	menuRow = ui.ElementTransition{Duration: 150 * time.Millisecond, Ease: EaseOut, Colors: true}
	// chevronTurn turns a select's chevron as it opens and closes.
	chevronTurn = ui.Animation{Duration: 150 * time.Millisecond, Ease: EaseOut}
)

// next counts an item of the menu or of one of its submenus.
func (m *Menu) next() int {
	if m.n == nil {
		m.n = new(int)
	}
	*m.n++
	return *m.n
}

// Item adds an item labeled label.
func (m *Menu) Item(label string) *Item {
	it := &Item{m: m, index: m.next(), label: label}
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
		m.items = append(m.items, &Item{separator: true})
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
func (it *Item) Tint(tint [2]ui.Color) *Item { it.tint = tint; return it }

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

// choice is what a pass of a menu chose: the item clicked, by its index,
// or the action pressed. Submenus are built after their menu, as MyGo
// builds them once the menu's items are, so they fill it in place.
type choice struct {
	chosen int
	act    func()
}

func placeMenu(c *ui.Context, panel, trigger ui.Element, o MenuOptions) {
	_, h := c.Size()
	at, self := o.At, o.Self
	if at == 0 && self == 0 {
		at, self = ui.AnchorBottomStart, ui.AnchorTopStart
	}
	panel.AttachTo(trigger, at, self)
	panel.AttachedOrigin().Transition(toward(popup, menuGap(panel, at, self, 4)))
	maxH := h - 16
	if o.MaxHeight > 0 {
		maxH = min(maxH, o.MaxHeight)
	}
	Floating(c, panel.Padding(4).Gap(2).MinWidth(128).MaxWidth(500).MaxHeight(maxH))
	if w := trigger.LayoutBounds().W; o.Match && w > 0 {
		panel.Width(w).MinWidth(w).MaxWidth(w)
	}
}

// rows draws the menu's items in the panel being built, and its
// submenus' in theirs, noting in ch the item clicked or the action
// pressed.
func (m *Menu) rows(c *ui.Context, parts ui.MenuParts, o MenuOptions, ch *choice) {
	p := theme.Of(c)
	slot := false
	for _, it := range m.items {
		slot = slot || it.icon != nil || it.mark != nil
	}
	for i, it := range m.items {
		if it.separator {
			if i > 0 && i < len(m.items)-1 {
				// A hairline: at 2 DIP in the border color it reads as a bar.
				ui.Box(c).Height(1).Margin(4, -4).Background(p.Separator()).Shrink(0)
			}
			continue
		}
		var row ui.Element
		switch {
		case it.sub != nil:
			row = parts.SubmenuItem()
		case it.checked:
			row = parts.CheckItem(true)
		default:
			row = parts.Item()
		}
		row.Label(it.label).Disabled(it.disabled).PaddingX(8).Gap(4).Radius(min(p.Radius, 8)).
			AlignItems(ui.Center).Shrink(0).Transition(menuRow)
		described := Choice{Label: it.label, Description: it.description, Badge: it.badge, BadgeTone: it.badgeTone,
			Icon: it.icon, Tint: it.tint,
			Checked: it.checked, Warning: it.warning, Disabled: it.disabled, Highlighted: row.Highlighted()}
		if it.description != "" {
			if o.Match {
				row.FillWidth()
			} else {
				row.MaxWidth(400)
			}
			choiceLook(c, row, described)
		} else {
			row.Height(30)
		}
		color, muted := p.PopoverForeground, p.MutedForeground
		switch {
		case it.disabled:
			color = p.MutedForeground
		case it.checked:
			row.Background(p.SelectionAccent())
		case row.Highlighted():
			color = p.HoverForeground
			row.Background(p.Hover)
		}
		if it.danger && !it.disabled {
			color = p.Danger
		}
		row.TextColor(color)
		row.Children(func() {
			if it.description != "" {
				choiceContent(c, described)
				return
			}
			if slot {
				box := ui.Box(c).Size(12, 12).Shrink(0)
				switch {
				case it.mark != nil:
					box.Size(MenuMark, MenuMark).Center().Children(it.mark)
				case it.image:
					box.Size(14, 14).Children(func() { ui.Image(c, it.icon).Size(14, 14) })
				case it.icon != nil:
					box.Children(func() { ui.Icon(c, it.icon).FontSize(12) })
				}
			}
			ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(12).AlignItems(ui.Center).Children(func() {
				Level(c, ui.Text(c, it.label).FontSize(RowFont).SingleLine().Grow(1).Shrink(1).MinWidth(0), 14, it.label)
				if it.badge != "" {
					Badge(c, it.badge, it.badgeTone).Shrink(0)
				}
				if it.trailing != "" {
					ui.Text(c, it.trailing).FontSize(CaptionFont).SingleLine().Shrink(0).TextColor(muted)
				}
				if it.action != "" {
					fn := it.act
					// Clicked, not OnClick: the menu reads ch in this build.
					if GhostLook(c, ui.ButtonBase(c).Label(it.action), false).Height(20).PaddingX(6).Shrink(0).
						Children(func() { ui.Text(c, it.action).FontSize(CaptionFont) }).Clicked() {
						ch.act = fn
					}
				}
				if it.shortcut != "" {
					ui.Text(c, it.shortcut).FontSize(CaptionFont).SingleLine().Shrink(0).TextColor(muted)
				}
				if it.sub != nil {
					ui.Icon(c, icons.ChevronRight).FontSize(12).Shrink(0).TextColor(muted)
				}
			})
		})
		if it.sub != nil {
			sub := it.sub
			parts.Submenu(row, func(panel ui.Element) {
				Floating(c, panel.Padding(4).Gap(2).MinWidth(128).MaxWidth(500))
				sub.rows(c, parts, o, ch)
			})
			continue
		}
		if row.Clicked() {
			ch.chosen = it.index
		}
	}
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
	Tint [2]ui.Color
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

// ChoiceRow gives row, a button without a look, the look of a choice with a
// description, the one a Menu's described items have: the icon in a tinted
// tile 28 across, the label 13 medium over the description 12 muted, 6 by 8
// inside. The choice taken has the selected fill and a stronger tile. A panel that lists
// choices outside a Menu (the composer's settings popover) uses it for the
// same rows.
func ChoiceRow(c *ui.Context, row ui.Element, o Choice) ui.Element {
	p := theme.Of(c)
	color := p.PopoverForeground
	if o.Disabled {
		color = p.MutedForeground
	}
	row.Radius(min(p.Radius, 8)).Justify(ui.Start).TextColor(color).Cursor(ui.CursorPointer).Transition(menuRow)
	return choiceLook(c, row, o).Children(func() { choiceContent(c, o) })
}

// choiceLook is a ChoiceRow's box: its padding and the highlight's fill.
func choiceLook(c *ui.Context, row ui.Element, o Choice) ui.Element {
	row.Padding(6, 8).Gap(10).AlignItems(ui.Center)
	switch {
	case o.Checked:
		// The choice taken is marked by the selected fill, never a check.
		row.Background(theme.Of(c).SelectionAccent())
	case o.Highlighted && !o.Disabled:
		row.Background(theme.Of(c).Hover)
	}
	return row
}

// choiceContent draws a ChoiceRow's children in the row being built: the
// tile, the label, and the description. The label takes the
// row's text color.
func choiceContent(c *ui.Context, o Choice) {
	p := theme.Of(c)
	tint := o.Tint
	if tint == ([2]ui.Color{}) {
		tint = theme.Tints[len(theme.Tints)-1]
	}
	// The lighter stop reads on the dark surface, the darker on the light.
	accent := tint[1]
	if p.Dark {
		accent = tint[0]
	}
	if o.Icon != nil {
		fill := accent.Alpha(choiceTint)
		if o.Checked {
			fill = accent.Alpha(choiceTintChecked)
		}
		ui.Row(c).Size(choiceTile, choiceTile).Shrink(0).Radius(8).Center().Background(fill).Children(func() {
			ui.Icon(c, o.Icon).FontSize(choiceIcon).TextColor(accent)
		})
	}
	ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
		ui.Text(c, o.Label).FontSize(RowFont).LineHeight(1.3).SingleLine().FillWidth().MinWidth(0)
		if o.Description != "" {
			description := ui.Text(c, o.Description).FontSize(CaptionFont).LineHeight(1.3).TextColor(p.MutedForeground)
			if o.Warning && !o.Disabled {
				description.TextColor(p.Warning)
			}
		}
	})
	if o.Badge != "" {
		Badge(c, o.Badge, o.BadgeTone).Shrink(0)
	}
}

// menuGap keeps a menu gap apart from its trigger on the side it shows,
// which it returns.
func menuGap(panel ui.Element, at, self ui.Anchor, gap float32) Placement {
	switch {
	case top(self) && bottom(at):
		panel.Margin(gap, 0, 0, 0)
		return Bottom
	case bottom(self) && top(at):
		panel.Margin(0, 0, gap, 0)
		return Top
	case end(at) && !end(self):
		panel.MarginStart(gap)
		return Right
	default:
		panel.MarginEnd(gap)
		return Left
	}
}

func top(a ui.Anchor) bool {
	return a == ui.AnchorTopLeft || a == ui.AnchorTop || a == ui.AnchorTopRight || a == ui.AnchorTopStart || a == ui.AnchorTopEnd
}

func bottom(a ui.Anchor) bool {
	return a == ui.AnchorBottomLeft || a == ui.AnchorBottom || a == ui.AnchorBottomRight || a == ui.AnchorBottomStart || a == ui.AnchorBottomEnd
}

func end(a ui.Anchor) bool {
	return a == ui.AnchorRight || a == ui.AnchorEnd || a == ui.AnchorTopEnd || a == ui.AnchorBottomEnd || a == ui.AnchorTopRight || a == ui.AnchorBottomRight
}

// Select is Kit's Select: a trigger showing *chosen with a chevron that
// turns while it is open, the height and fill of a text input (MyGo's
// TextInput: the input border on the surface, its padding), opening a Menu of options as wide as it, in
// the popover color, the chosen one in the selected fill. It reports whether
// the user chose another option. id names it as MenuButton's; label
// names the trigger for assistive technology.
func Select(c *ui.Context, id, label string, chosen *string, options []string, disabled bool, values ...[]string) (ui.Element, bool) {
	choices := make([]SelectOption, len(options))
	for index, option := range options {
		choices[index] = SelectOption{Value: option, Label: option}
		if len(values) > 0 {
			choices[index].Value = values[0][index]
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
	// Placeholder shows, muted, while *chosen is none of the options;
	// without one the trigger shows *chosen itself.
	Placeholder string
	Options     []SelectOption
	Disabled    bool
	// Footer appends extra menu actions (such as a refresh item) inside the
	// select dropdown after Options.
	Footer func(*Menu)
}

// SelectTrigger gives a button base the Select's trigger: the input's frame
// around the shown choice (muted for a placeholder) and the chevron, turned
// while open. A select with a popup of its own (a searchable one) uses it
// for the same control.
func SelectTrigger(c *ui.Context, b ui.Element, shown string, placeholder, open bool) ui.Element {
	p := theme.Of(c)
	return selectFrame(c, b).Children(func() {
		value := ui.Text(c, shown).FontSize(RowFont).SingleLine().Shrink(1).MinWidth(0)
		if placeholder {
			value.TextColor(p.MutedForeground)
		}
		selectChevron(c, open)
	})
}

// selectFrame is the frame the select triggers share (SelectTrigger,
// ModelSelect): the input's border on the surface and its padding.
func selectFrame(c *ui.Context, b ui.Element) ui.Element {
	t := c.Theme()
	border := t.Border
	switch {
	case b.Focused():
		border = t.Accent
	case b.Hovered():
		border = t.Border.Mix(t.Text, 0.25)
	}
	b.Padding(t.Space(1.5), t.Space(2.5)).Gap(8).MinWidth(140).Radius(t.Radius).
		Border(1, border).FocusRing(false).Background(t.Surface).
		AlignItems(ui.Center).Justify(ui.SpaceBetween).Cursor(ui.CursorPointer)
	if b.IsDisabled() {
		b.Opacity(0.5)
	}
	return b
}

// selectChevron is a select trigger's chevron, turned while open.
func selectChevron(c *ui.Context, open bool) {
	turn := float32(0)
	if open {
		turn = 180
	}
	arrow := ui.Icon(c, icons.ChevronDown).FontSize(14).TextColor(theme.Of(c).MutedForeground).Shrink(0)
	arrow.Rotate(arrow.AnimateTo("turn", turn, chevronTurn))
}

// SelectField is Select over options with values, a placeholder and
// disabled options: the same trigger and dropdown.
func SelectField(c *ui.Context, id string, chosen *string, o SelectProps) (ui.Element, bool) {
	changed := false
	shown, placeholder := *chosen, false
	if o.Placeholder != "" {
		shown, placeholder = o.Placeholder, true
	}
	for _, option := range o.Options {
		if option.Value == *chosen {
			shown, placeholder = option.Label, false
			break
		}
	}
	b := MenuButton(c, id, func(b ui.Element) {
		SelectTrigger(c, b.Label(o.Label).Disabled(o.Disabled), shown, placeholder, MenuOpen(c, id))
	}, func(m *Menu) {
		for _, option := range o.Options {
			if m.Item(option.Label).Image(option.Image).Checked(option.Value == *chosen).Disabled(option.Disabled).Chosen() && option.Value != *chosen {
				*chosen, changed = option.Value, true
			}
		}
		if o.Footer != nil {
			o.Footer(m)
		}
	}, MenuOptions{MaxHeight: 320, Match: true})
	return b, changed
}
