//go:build !mygo1

package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// MetaProps describes a record's title and the optional description below it.
type MetaProps struct {
	Title, Description string
	// Leading draws an image, avatar or mark beside both lines. BeforeTitle
	// and AfterTitle draw inline with the title, such as a kind or status tag.
	Leading, BeforeTitle, AfterTitle func()
	// A title fits on one line unless WrapTitle is set. DescriptionLines
	// limits the visible lines of the description. Zero lets it wrap in full.
	WrapTitle        bool
	DescriptionLines int
	// DescriptionColor defaults to the theme's muted foreground.
	DescriptionColor ui.Color
}

// Meta draws the identity of a record at the theme's body size. The title
// inherits its surface's text color. The containing row owns activation.
func Meta(c *ui.Context, o MetaProps) ui.Element { return renderMeta(c, o, nil) }

// A media record can supply a second line with its own tags or tooltip.
func renderMeta(c *ui.Context, o MetaProps, detail func()) ui.Element {
	texts := func() {
		title := func() {
			label := ui.Text(c.Key("title"), o.Title).FontSize(c.Theme().FontSize).Shrink(1).MinWidth(0)
			if !o.WrapTitle {
				label.SingleLine().Ellipsis("…")
			}
		}
		if o.BeforeTitle == nil && o.AfterTitle == nil {
			title()
		} else {
			ui.Row(c.Key("heading")).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
				if o.BeforeTitle != nil {
					o.BeforeTitle()
				}
				title()
				if o.AfterTitle != nil {
					o.AfterTitle()
				}
			})
		}
		if detail != nil {
			detail()
		} else if o.Description != "" {
			color := o.DescriptionColor
			if color == (ui.Color{}) {
				color = theme.Of(c).MutedForeground
			}
			desc := ui.Text(c.Key("description"), o.Description).FillWidth().MinWidth(0).FontSize(c.Theme().FontSize).TextColor(color)
			if o.DescriptionLines == 1 {
				desc.SingleLine().Ellipsis("…")
			} else if o.DescriptionLines > 1 {
				desc.MaxLines(o.DescriptionLines).Ellipsis("…")
			}
		}
	}
	column := func(c *ui.Context) ui.Element {
		return ui.Column(c).Shrink(1).MinWidth(0).Gap(TitleGap).Children(texts)
	}
	if o.Leading == nil {
		return column(c)
	}
	return ui.Row(c).Shrink(1).MinWidth(0).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Row(c.Key("leading")).Shrink(0).Children(o.Leading)
		column(c.Key("text")).Grow(1)
	})
}
