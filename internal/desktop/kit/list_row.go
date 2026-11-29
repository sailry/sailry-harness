package kit

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Inspector sections and list rows: the record lists (an inbox, issues,
// reports) and the detail panes beside them.

// InspectorSpace is the space between a pane's InspectorSections.
const InspectorSpace = 24

// InspectorSection is a section of an inspector pane: its title in the
// body size, muted, with the count as a Tag after it when count > 0, over
// body. Sections are apart by InspectorSpace, never by rules: a pane lays
// them out in a column with that gap, or InspectorSections does. key keeps
// the section's state apart from its neighbours'.
func InspectorSection(c *ui.Context, key, title string, count int, body func()) ui.Element {
	p := theme.Of(c)
	return ui.Column(c.Key(key)).FillWidth().MinWidth(0).Gap(8).Children(func() {
		if title != "" {
			ui.Row(c.Key("title")).MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(14).SingleLine().Shrink(1).MinWidth(0).TextColor(p.MutedForeground)
				if count > 0 {
					Tags(c, strconv.Itoa(count)).Shrink(0)
				}
			})
		}
		if body != nil {
			ui.Column(c.Key("body")).FillWidth().MinWidth(0).Children(body)
		}
	})
}

// InspectorSections lays a pane's InspectorSections out InspectorSpace
// apart.
func InspectorSections(c *ui.Context, sections func()) ui.Element {
	return ui.Column(c).FillWidth().MinWidth(0).Gap(InspectorSpace).Children(sections)
}

// ListRowAction is a trailing icon button of a ListRow, named by Label for
// its tooltip and assistive technology.
type ListRowAction struct {
	Icon     *ui.SVG
	Label    string
	Run      func()
	Disabled bool
}

// ListRowProps is what a ListRow shows.
type ListRowProps struct {
	// Leading draws before the texts, as an avatar or a status mark; it
	// takes no pointer, so a click on it opens the row.
	Leading func()
	// Title is the row's first line and its accessible name; Tags follow
	// it, Meta (a time) sits right-aligned and muted on the same line.
	Title string
	Tags  []string
	Meta  string
	// Description is the muted line under the title, TitleGap below, at
	// most two lines.
	Description string
	// Below draws under the texts, as a question's option buttons; its
	// buttons are its own, apart from the row's.
	Below func()
	// Actions are trailing icon buttons, 28 across with a tooltip. They show
	// while the pointer is over the row or the keyboard focus is in it, and
	// keep their room while hidden, so the row never shifts.
	Actions []ListRowAction
	// Selected fills the row with the selected fill.
	Selected bool
	// Open runs when the row is clicked or activated by the keyboard.
	Open func()
}

// The ListRow metrics.
const (
	ListRowPadX = 16
	ListRowPadY = 14
	ListRowGap  = 12
)

// ListRow is a record of a list: one button opening the record (Open),
// named by the title and holding the texts, filled with the hover token
// under the pointer or while the keyboard focus is in the row, and with the
// selected fill when Selected. A click anywhere else on the row (its
// padding, the leading mark) opens it too. The trailing actions and what
// Below draws are buttons of their own beside it, each reachable by the
// pointer and, in order, by Tab. Rows go in a ListGroup.
func ListRow(c *ui.Context, key any, o ListRowProps) ui.Element {
	p := theme.Of(c)
	row := ui.Row(c.Key(key)).FillWidth().MinWidth(0).Padding(ListRowPadY, ListRowPadX).Gap(ListRowGap).
		AlignItems(ui.Start).Transition(menuRow)
	if o.Open != nil {
		// The row's own surface opens it as its button does; it takes no
		// focus, the button is the one the keyboard reaches.
		row.Cursor(ui.CursorPointer).OnClick(o.Open)
	}
	shown := row.Hovered()
	row.Children(func() {
		if o.Leading != nil {
			ui.Row(c.Key("leading")).Shrink(0).IgnoreInput(true).Children(o.Leading)
		}
		ui.Column(c.Key("main")).Grow(1).Shrink(1).MinWidth(0).Gap(8).Children(func() {
			open := ui.ButtonBase(c.Key("open")).Label(o.Title).FillWidth().MinWidth(0).Justify(ui.Start).FocusRing(false)
			if o.Open != nil {
				open.Cursor(ui.CursorPointer).OnClick(o.Open)
			}
			open.Children(func() { listRowText(c, p, o) })
			// The keyboard's focus in the row shows it as the pointer does,
			// and the focus on its own buttons keeps it shown, so Tab walks
			// from the row to its actions; a click's focus left on the
			// row's button does not keep its actions out.
			shown = shown || open.FocusVisible() || (row.FocusWithin() && !open.Focused())
			if o.Below != nil {
				ui.Row(c.Key("below")).MinWidth(0).Gap(8).Children(o.Below)
			}
		})
		if len(o.Actions) > 0 {
			actions := ui.Row(c.Key("actions")).Shrink(0).Gap(4).AlignItems(ui.Center)
			if !shown {
				// Hidden actions keep their room: the meta and the texts
				// stay where they are as the row is hovered.
				actions.Invisible()
			}
			actions.Children(func() {
				for i, a := range o.Actions {
					b := Action(c.Key(i), a.Icon, a.Label, a.Disabled)
					if a.Run != nil && !a.Disabled {
						b.OnClick(a.Run)
					}
				}
			})
		}
	})
	switch {
	case o.Selected:
		row.Background(p.Selected())
	case shown:
		row.Background(p.Hover)
	}
	return row
}

// listRowText is a ListRow's texts: the title, its tags and the meta over
// the description, in the row's button.
func listRowText(c *ui.Context, p *theme.Palette, o ListRowProps) {
	ui.Column(c.Key("text")).PassThrough().FillWidth().MinWidth(0).Gap(TitleGap).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, o.Title).FontSize(RowFont).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).TextColor(p.SurfaceForeground)
			if len(o.Tags) > 0 {
				Tags(c, o.Tags...).Shrink(0)
			}
			ui.Box(c).Grow(1)
			if o.Meta != "" {
				ui.Text(c, o.Meta).FontSize(RowFont).SingleLine().Shrink(0).TextColor(p.MutedForeground)
			}
		})
		if o.Description != "" {
			ui.Text(c, o.Description).FontSize(RowFont).MaxLines(2).TextColor(p.MutedForeground)
		}
	})
}

// ListGroup is the card a list's rows sit in: one bordered box in the
// card's fill and large radius, its rows edge to edge with separators
// between them, their fills cut to its corners.
func ListGroup(c *ui.Context, key any, rows func()) ui.Element {
	p := theme.Of(c)
	return Frost(c, ui.Column(c.Key(key)).FillWidth().MinWidth(0).Border(1, p.Border).Radius(p.RadiusLg).Clip(), p.Surface, CardTint).
		TextColor(p.SurfaceForeground).Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Dividers(1, p.Separator()).Children(rows)
	})
}

// ListHeading is the heading over a ListGroup, as a day of an inbox: the
// body size, muted, 8 above the group.
func ListHeading(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).FontSize(14).SingleLine().TextColor(theme.Of(c).MutedForeground).Padding(0, 0, 8, 0)
}
