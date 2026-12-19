package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Settings building blocks: a page frame, groups with a header over a card of
// rows, and rows of a title, a description and one control.

// PageWidth is a settings page's maximum width.
const PageWidth = 800

// Page is a scrolling column with a compact heading and optional trailing actions.
func Page(c *ui.Context, key any, title, description string, body func(), actions ...func()) ui.Element {
	return pageFrame(c, key, PageWidth, PageTitleFont, 0, 8, title, description, body, actions...)
}

// SettingsPage adds vertical space around the heading without changing group spacing.
func SettingsPage(c *ui.Context, key any, maxWidth float32, title, description string, body func(), actions ...func()) ui.Element {
	return pageFrame(c, key, maxWidth, settingsTitleFont, 8, 12, title, description, body, actions...)
}

func pageFrame(c *ui.Context, key any, maxWidth, titleFont, headingInset, titleGap float32, title, description string, body func(), actions ...func()) ui.Element {
	if maxWidth <= 0 {
		maxWidth = PageWidth
	}
	p := theme.Of(c)
	return ui.Scroll(c.Key(key)).Fill().Children(func() {
		ui.Column(c).FillWidth().MaxWidth(maxWidth).Margin(0, ui.Auto).Padding(24).Gap(24).Children(func() {
			if title != "" || description != "" || len(actions) > 0 && actions[0] != nil {
				ui.Row(c.Key("heading")).PaddingY(headingInset).Gap(16).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(titleGap).Children(func() {
						ui.Text(c, title).FontSize(titleFont).TextColor(p.Foreground)
						if description != "" {
							ui.Text(c, description).FontSize(RowFont).TextColor(p.MutedForeground)
						}
					})
					if len(actions) > 0 && actions[0] != nil {
						ui.Row(c.Key("actions")).Shrink(0).MaxWidthPercent(50).Gap(8).Children(actions[0])
					}
				})
			}
			body()
		})
	})
}

// Group is a section of a page: a header of a 14 DIP semibold title, an
// optional muted description and trailing actions, over its body 12 below.
// actions may be nil.
func Group(c *ui.Context, key any, title, description string, actions, body func()) {
	p := theme.Of(c)
	ui.Column(c.Key(key)).Gap(12).Children(func() {
		if title != "" || actions != nil {
			ui.Row(c).MinHeight(32).Gap(8).Children(func() {
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(TitleGap).Children(func() {
					if title != "" {
						ui.Text(c, title).FontSize(RowFont).TextColor(p.SurfaceTitle)
					}
					if description != "" {
						ui.Text(c, description).FontSize(RowFont).TextColor(p.MutedForeground)
					}
				})
				if actions != nil {
					ui.Row(c).Shrink(0).Gap(8).Children(actions)
				}
			})
		}
		body()
	})
}

// Card is a group's box of rows (Kit's GroupBox): the group_box fill, a 1
// DIP border, the large radius, 16 across, rows apart by separators. The
// separators run between the rows' own edges, 16 short of the border on
// both sides, and a row's fill that reaches the border is cut to the
// card's corners: they are the inner column's, as MyGo draws an element's
// dividers across all of it inside its border, whatever its padding.
func Card(c *ui.Context, rows func()) ui.Element {
	p := theme.Of(c)
	return CardSurface(c, ui.Column(c).Border(1, p.Border.Alpha(0.65)).Radius(p.RadiusLg).PaddingX(16).Clip()).
		TextColor(p.SurfaceForeground).Children(func() {
		ui.Column(c).FillWidth().Dividers(1, p.Separator()).Children(rows)
	})
}

// Bleed is a Card's row whose fill reaches the card's border, as one that
// opens something and fills on hover: row builds it with a side margin of
// -16. The box around it keeps the card's separators short of the border,
// as dividers reach as far as the children they lie between.
func Bleed(c *ui.Context, key any, row func()) {
	ui.Column(c.Key(key)).Children(row)
}

// Row is a setting: a title and a muted description on the left, its
// control on the right, at the row metrics. control may be nil.
func Row(c *ui.Context, key any, title, description string, control func()) ui.Element {
	return LeadRow(c, key, nil, title, description, control)
}

// LeadRow is a Row with a leading icon slot: lead draws into a centered
// RowIcon square, RowIconGap before the text. A nil lead leaves no slot;
// one that draws nothing keeps the text aligned with its neighbours'.
func LeadRow(c *ui.Context, key any, lead func(), title, description string, control func()) ui.Element {
	return ui.Row(c.Key(key)).Padding(RowPad, 0).Gap(16).MinHeight(RowMinHeight).Children(func() {
		ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(RowIconGap).Children(func() {
			if lead != nil {
				ui.Row(c.Key("lead")).Size(RowIcon, RowIcon).Shrink(0).Center().Children(lead)
			}
			RowText(c, title, description).Grow(1).Shrink(1)
		})
		if control != nil {
			ui.Row(c).Shrink(0).Gap(8).Children(control)
		}
	})
}

// LeadTagRow is LeadRow with Tags after the title: short facts, such as a
// price, that read apart from the description instead of joined to it.
func LeadTagRow(c *ui.Context, key any, lead func(), title string, tags []string, description string, control func()) ui.Element {
	return ui.Row(c.Key(key)).Padding(RowPad, 0).Gap(16).MinHeight(RowMinHeight).Children(func() {
		ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(RowIconGap).Children(func() {
			if lead != nil {
				ui.Row(c.Key("lead")).Size(RowIcon, RowIcon).Shrink(0).Center().Children(lead)
			}
			RowText(c, title, description, tags...).Grow(1).Shrink(1)
		})
		if control != nil {
			ui.Row(c).Shrink(0).Gap(8).Children(control)
		}
	})
}

// RowText is a list row's text at the row metrics: the title in the body
// size and regular weight, with any tags after it, over its description in
// the same size, muted, TitleGap below. description may be "".
func RowText(c *ui.Context, title, description string, tags ...string) ui.Element {
	p := theme.Of(c)
	o := MetaProps{Title: title, Description: description, WrapTitle: len(tags) == 0, DescriptionColor: p.Description()}
	if len(tags) > 0 {
		o.AfterTitle = func() { Tags(c, tags...).Shrink(0).MaxWidthPercent(50).ClipX() }
	}
	return Meta(c, o).TextColor(p.SurfaceForeground)
}

// SwitchRow is a setting turned on and off.
func SwitchRow(c *ui.Context, key any, title, description string, on *bool) bool {
	changed := false
	Row(c, key, title, description, func() {
		changed = ui.Switch(c.Key("switch"), on).Label(title).Changed()
	})
	return changed
}

// FormSwitch is a compact, rounded-bordered toggle field for forms and dialogs,
// visually aligned with TextInput and SelectField controls.
func FormSwitch(c *ui.Context, key any, title, description string, on *bool, disabled bool) bool {
	p := theme.Of(c)
	padY := float32(8)
	if description != "" {
		padY = 10
	}
	titleColor := p.Foreground
	if disabled {
		titleColor = p.MutedForeground
	}
	changed := false
	row := ui.Row(c.Key(key)).FillWidth().MinHeight(40).Padding(padY, 12).Gap(12).AlignItems(ui.Center).
		Radius(p.Radius).Border(1, p.Input).Background(p.Foreground.Alpha(0.02))
	if !disabled && row.Hovered() {
		row.Background(p.Foreground.Alpha(0.04))
	}
	row.Children(func() {
		ui.Column(c.Key("text")).Grow(1).Shrink(1).MinWidth(0).Gap(TitleGap).Children(func() {
			ui.Text(c.Key("title"), title).FontSize(RowFont).TextColor(titleColor)
			if description != "" {
				ui.Text(c.Key("desc"), description).FontSize(CaptionFont).TextColor(p.Description())
			}
		})
		changed = ui.Switch(c.Key("switch"), on).Label(title).Disabled(disabled).Changed()
	})
	return changed
}

// SegmentedRow is a choice among a few labels, side by side.
func SegmentedRow(c *ui.Context, key any, title, description string, chosen *int, labels ...string) bool {
	changed := false
	Row(c, key, title, description, func() {
		changed = Segmented(c, "segments", chosen, labels, SegmentedProps{}).Label(title).Changed()
	})
	return changed
}

// WideRow is a Row whose control takes 256 DIPs and wraps under the title
// when the page is narrow: selects, inputs and sliders.
func WideRow(c *ui.Context, key any, title, description string, control func()) ui.Element {
	return ui.Row(c.Key(key)).Padding(RowPad, 0).Gap(16).MinHeight(RowMinHeight).Wrap().Children(func() {
		RowText(c, title, description).Grow(1).Shrink(1).MinWidth(160)
		ui.Row(c).Width(256).MaxWidthPercent(100).Margin(0, 0, 0, ui.Auto).Gap(8).Justify(ui.End).Children(control)
	})
}

// Entry is a record in a group's card: its content, then an optional control
// and small ghost actions, at the row metrics. control and actions may be
// nil.
func Entry(c *ui.Context, key any, content, control, actions func()) ui.Element {
	return ui.Row(c.Key(key)).Padding(RowPad, 0).Gap(12).MinHeight(RowMinHeight).Children(func() {
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(content)
		if control != nil {
			ui.Row(c).Shrink(0).Children(control)
		}
		if actions != nil {
			ui.Row(c).Shrink(0).Gap(8).Children(actions)
		}
	})
}

// Record is an entry's content: a medium title over a muted detail,
// TitleGap below, each on one line; detail may be "".
func Record(c *ui.Context, title, detail string) {
	Meta(c, MetaProps{Title: title, Description: detail, DescriptionLines: 1}).TextColor(theme.Of(c).SurfaceForeground)
}

// TagRecord is Record with its facts as Tags under the title in place of
// a detail line.
func TagRecord(c *ui.Context, title string, tags ...string) {
	p := theme.Of(c)
	ui.Column(c).MinWidth(0).Gap(TitleGap).Children(func() {
		ui.Text(c, title).FontSize(RowFont).SingleLine().TextColor(p.SurfaceForeground)
		if len(tags) > 0 {
			Tags(c, tags...)
		}
	})
}

// Action is an entry's small ghost icon button, named by label for its
// tooltip and assistive technology.
func Action(c *ui.Context, icon *ui.SVG, label string, disabled bool) ui.Element {
	b := IconButton(c, icon, label, 28, false).Disabled(disabled)
	if disabled {
		b.Opacity(0.5)
	}
	return b
}

// TextAction is an entry's small ghost button with a label.
func TextAction(c *ui.Context, label string, disabled bool) ui.Element {
	b := GhostLook(c, ui.ButtonBase(c).Label(label).Disabled(disabled), false).Height(28).PaddingX(8).
		Children(func() { ui.Text(c, label).FontSize(RowFont).SingleLine() })
	if disabled {
		b.Opacity(0.5)
	}
	return b
}

// TextActionBusy is TextAction, and while the operation it started runs the
// busy mark (Busy) before its label and no press.
func TextActionBusy(c *ui.Context, label string, disabled, busy bool) ui.Element {
	b := GhostLook(c, ui.ButtonBase(c).Label(label).Disabled(disabled || busy).Busy(busy), false).Height(28).PaddingX(8).Gap(6).
		Children(func() {
			if busy {
				Busy(c)
			}
			ui.Text(c, label).FontSize(RowFont).SingleLine()
		})
	if disabled && !busy {
		b.Opacity(0.5)
	}
	return b
}

// The row metrics: one vertical rhythm for every list row with a title and
// a description, the application's settings rows and records and a
// package's settings and card rows alike.
const (
	// RowPad is the space above and below a row's content.
	RowPad = 12
	// RowMinHeight is the height of a row with a title alone.
	RowMinHeight = 56
	// PageTitleFont is the size of a page's main heading.
	PageTitleFont     = 18
	settingsTitleFont = 20
	// DialogTitleFont is the size of a modal dialog's title.
	DialogTitleFont = 16
	// RowFont is the minimum size for regular text, including group headings.
	RowFont = 14
	// IconFont is the standard glyph size for inline and icon-button icons.
	IconFont = 14
	// CaptionFont keeps secondary text readable. Use color for hierarchy.
	CaptionFont = RowFont
	// BadgeFont is reserved for compact tags and badges.
	BadgeFont = 12
	// CountFont is for numeric badges, including capped counts.
	CountFont = 10
	// TitleGap is the space between a row's title and its description
	// (settings rows, records, media rows).
	TitleGap = 5
	// FormLabelGap separates a stacked label from its control.
	FormLabelGap = 8
	// FormFieldGap separates consecutive form fields.
	FormFieldGap = 18
	// RowIcon is a row's leading icon slot; RowIconGap follows it.
	RowIcon    = 24
	RowIconGap = 12
)
