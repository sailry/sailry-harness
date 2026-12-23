package kit

import (
	s "github.com/egoist/mygo/style"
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
	DescriptionColor s.Color
}

// Meta draws the identity of a record at the theme's body size. The title
// inherits its surface's text color. The containing row owns activation.
func Meta(c *ui.Context, o MetaProps) ui.Element { return renderMeta(c, o, nil, nil) }

// A media record can supply a second line with its own tags or tooltip.
func renderMeta(c *ui.Context, o MetaProps, detail func(), ink func() s.Color) ui.Element {
	body := s.FontSize(func() float32 { return c.Theme().FontSize })
	texts := func() {
		title := func() {
			label := ui.Text(o.Title).Key("title").Style(body, s.Shrink(1), s.MinWidth(0))
			if !o.WrapTitle {
				label.Style(s.SingleLine(true), s.Ellipsis("…"))
			}
		}
		if o.BeforeTitle == nil && o.AfterTitle == nil {
			title()
		} else {
			ui.Row().Key("heading").Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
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
			desc := ui.Text(o.Description).Key("description").Style(s.Width(s.Fill), s.MinWidth(0), body, s.TextColor(func() s.Color {
				if ink != nil {
					return ink()
				}
				if o.DescriptionColor != (s.Color{}) {
					return o.DescriptionColor
				}
				return theme.Of(c).MutedForeground
			}))
			if o.DescriptionLines == 1 {
				desc.Style(s.SingleLine(true), s.Ellipsis("…"))
			} else if o.DescriptionLines > 1 {
				desc.Style(s.MaxLines(o.DescriptionLines), s.Ellipsis("…"))
			}
		}
	}
	column := func() ui.Element {
		return ui.Column().Style(s.Shrink(1), s.MinWidth(0), s.Gap(TitleGap)).Children(texts)
	}
	if o.Leading == nil {
		return column()
	}
	return ui.Row().Style(s.Shrink(1), s.MinWidth(0), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Row().Key("leading").Style(s.Shrink(0)).Children(o.Leading)
		column().Key("text").Style(s.Grow(1))
	})
}
