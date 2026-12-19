//go:build mygo1

package kit

import (
	"strconv"

	s "github.com/egoist/mygo/style"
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
	return ui.Column().Key(key).Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8)).Children(func() {
		if title != "" {
			ui.Row().Key("title").Style(s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(title).Style(s.FontSize(RowFont), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
				if count > 0 {
					Tag(c, strconv.Itoa(count)).Style(s.Shrink(0))
				}
			})
		}
		if body != nil {
			ui.Column().Key("body").Style(s.Width(s.Fill), s.MinWidth(0)).Children(body)
		}
	})
}

// InspectorSections lays a pane's InspectorSections out InspectorSpace
// apart.
func InspectorSections(c *ui.Context, sections func()) ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(InspectorSpace)).Children(sections)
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
	row := ui.Row().Key(key).Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(ListRowPadY, ListRowPadX),
		s.Gap(ListRowGap), s.Align(s.Start), ui.Animate(menuRow))
	if o.Open != nil {
		// The row's own surface opens it as its button does; it takes no
		// focus, the button is the one the keyboard reaches.
		row.Style(s.Cursor(s.CursorPointer)).OnClick(o.Open)
	}
	hovered := ui.NewSignal(false)
	row.OnHover(hovered.Set)
	var open ui.Element
	shown := func() bool {
		return hovered.Get() || open.FocusVisible() || (row.FocusWithin() && !open.Focused())
	}
	row.Children(func() {
		if o.Leading != nil {
			ui.Row().Key("leading").Style(s.Shrink(0)).IgnoreInput(true).Children(o.Leading)
		}
		ui.Column().Key("main").Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(8)).Children(func() {
			open = ui.ButtonBase().Key("open").Label(o.Title).Style(s.Width(s.Fill), s.MinWidth(0), s.Justify(s.Start)).FocusRing(false)
			if o.Open != nil {
				open.Style(s.Cursor(s.CursorPointer)).OnClick(o.Open)
			}
			open.Children(func() { listRowText(c, o) })
			if o.Below != nil {
				ui.Row().Key("below").Style(s.MinWidth(0), s.Gap(8)).Children(o.Below)
			}
		})
		if len(o.Actions) > 0 {
			actions := ui.Row().Key("actions").Style(s.Shrink(0), s.Gap(4), s.Align(s.Center))
			// Keep the slot while hidden. Keyboard focus within the row, but
			// not a click's focus left on its open button, reveals the actions.
			actions.Style(s.Invisible(func() bool { return !shown() }))
			actions.Children(func() {
				for i, a := range o.Actions {
					b := Action(c, a.Icon, a.Label, a.Disabled).Key(i)
					if a.Run != nil && !a.Disabled {
						b.OnClick(a.Run)
					}
				}
			})
		}
	})
	if o.Selected {
		row.Style(s.Background(func() s.Color { return theme.Of(c).Selected() }))
	} else {
		row.Style(s.Background(func() s.Color {
			if shown() {
				return theme.Of(c).Hover
			}
			return s.Transparent
		}))
	}
	return row
}

// listRowText is a ListRow's texts: the title, its tags and the meta over
// the description, in the row's button.
func listRowText(c *ui.Context, o ListRowProps) {
	label := MetaProps{Title: o.Title, Description: o.Description, DescriptionLines: 2}
	if len(o.Tags) > 0 || o.Meta != "" {
		label.AfterTitle = func() {
			if len(o.Tags) > 0 {
				Tags(c, o.Tags...).Style(s.Shrink(0), s.MaxWidth(s.Percent(50)), s.Overflow(s.ClipX))
			}
			if o.Meta != "" {
				ui.Box().Style(s.Grow(1))
				ui.Text(o.Meta).Style(s.FontSize(RowFont), s.SingleLine(true), s.Shrink(0), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
			}
		}
	}
	Meta(c, label).Key("text").PassThrough(true).Style(s.Width(s.Fill), s.TextColor(func() s.Color { return theme.Of(c).SurfaceForeground }))
}

// ListGroup is the card a list's rows sit in: one bordered box in the
// card's fill and large radius, its rows edge to edge with separators
// between them, their fills cut to its corners.
func ListGroup(c *ui.Context, key any, rows func()) ui.Element {
	box := ui.Column().Key(key).Style(s.Width(s.Fill), s.MinWidth(0), s.BorderWidth(1), s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
		p := theme.Of(c)
		return s.Of(s.BorderColor(p.Border), s.Radius(p.RadiusLg), s.TextColor(p.SurfaceForeground))
	}))
	return CardSurface(c, box).Children(func() {
		body := ui.Column().Style(s.Width(s.Fill), s.MinWidth(0))
		ui.Effect(func() { body.Dividers(s.Rule{Width: 1, Color: theme.Of(c).Separator()}) })
		body.Children(rows)
	})
}

// ListHeading is the heading over a ListGroup, as a day of an inbox: the
// body size, muted, 8 above the group.
func ListHeading(c *ui.Context, text string) ui.Element {
	return ui.Text(text).Style(s.FontSize(RowFont), s.SingleLine(true), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }), s.Padding(0, 0, 8, 0))
}
