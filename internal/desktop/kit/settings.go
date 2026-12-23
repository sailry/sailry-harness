package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Page is a scrolling column with a compact heading and optional trailing actions.
func Page(c *ui.Context, key any, title, description string, body func(), actions ...func()) ui.Element {
	return pageFrame(c, key, PageWidth, PageTitleFont, 0, 8, title, description, body, actions...)
}

// SettingsPage adds vertical space around the heading without changing group spacing.
// A bound description updates the subtitle without replacing the scroll view.
func SettingsPage[V ui.StringValue](c *ui.Context, key any, maxWidth float32, title string, description V, body func(), actions ...func()) ui.Element {
	return pageFrame(c, key, maxWidth, settingsTitleFont, 8, 12, title, description, body, actions...)
}

func pageFrame[V ui.StringValue](c *ui.Context, key any, maxWidth, titleFont, headingInset, titleGap float32, title string, description V, body func(), actions ...func()) ui.Element {
	if maxWidth <= 0 {
		maxWidth = PageWidth
	}
	read, bound := textSource(description)
	hasDescription := bound || read() != ""
	return ui.ScrollView().Key(key).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(maxWidth), s.Margin(0, s.AutoMargin), s.Padding(24), s.Gap(24)).Children(func() {
			if title != "" || hasDescription || len(actions) > 0 && actions[0] != nil {
				ui.Row().Key("heading").Style(s.PaddingY(headingInset), s.Gap(16), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(titleGap)).Children(func() {
						ui.Text(title).Style(s.FontSize(titleFont), s.TextColor(func() s.Color { return theme.Of(c).Foreground }))
						if hasDescription {
							ui.Text(description).Style(s.FontSize(RowFont), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
						}
					})
					if len(actions) > 0 && actions[0] != nil {
						ui.Row().Key("actions").Style(s.Shrink(0), s.MaxWidth(s.Percent(50)), s.Gap(8)).Children(actions[0])
					}
				})
			}
			body()
		})
	})
}

// Group is a section of a page: a header of a 14 DIP title, an
// optional muted description and trailing actions, over its body 12 below.
// actions may be nil.
func Group(c *ui.Context, key any, title, description string, actions, body func()) {
	var text func() string
	if title != "" {
		text = func() string { return title }
	}
	GroupTitle(c, key, text, description, actions, body)
}

// GroupTitle binds the heading independently of the controls in the group.
func GroupTitle(c *ui.Context, key any, title func() string, description string, actions, body func()) {
	ui.Column().Key(key).Style(s.Gap(12)).Children(func() {
		if title != nil || actions != nil {
			ui.Row().Style(s.MinHeight(32), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(TitleGap)).Children(func() {
					if title != nil {
						ui.Text(title).Style(s.FontSize(RowFont), s.TextColor(func() s.Color { return theme.Of(c).SurfaceTitle }))
					}
					if description != "" {
						ui.Text(description).Style(s.FontSize(RowFont), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
					}
				})
				if actions != nil {
					ui.Row().Style(s.Shrink(0), s.Gap(8)).Children(actions)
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
	card := ui.Column().Style(s.BorderWidth(1), s.PaddingX(16), s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
		p := theme.Of(c)
		return s.Of(s.BorderColor(p.Border.Alpha(.65)), s.Radius(p.RadiusLg), s.TextColor(p.SurfaceForeground))
	}))
	return CardSurface(c, card).Children(func() {
		body := ui.Column().Style(s.Width(s.Fill))
		ui.Effect(func() { body.Dividers(s.Rule{Width: 1, Color: theme.Of(c).Separator()}) })
		body.Children(rows)
	})
}

// Bleed is a Card's row whose fill reaches the card's border, as one that
// opens something and fills on hover: row builds it with a side margin of
// -16. The box around it keeps the card's separators short of the border,
// as dividers reach as far as the children they lie between.
func Bleed(c *ui.Context, key any, row func()) {
	ui.Column().Key(key).Children(row)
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
	return ui.Row().Key(key).Style(s.Padding(RowPad, 0), s.Gap(16), s.MinHeight(RowMinHeight)).Children(func() {
		ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(RowIconGap)).Children(func() {
			if lead != nil {
				ui.Row().Key("lead").Style(s.Size(RowIcon, RowIcon), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center)).Children(lead)
			}
			RowText(c, title, description).Style(s.Grow(1), s.Shrink(1))
		})
		if control != nil {
			ui.Row().Style(s.Shrink(0), s.Gap(8)).Children(control)
		}
	})
}

// LeadTagRow is LeadRow with Tags after the title: short facts, such as a
// price, that read apart from the description instead of joined to it.
func LeadTagRow(c *ui.Context, key any, lead func(), title string, tags []string, description string, control func()) ui.Element {
	return ui.Row().Key(key).Style(s.Padding(RowPad, 0), s.Gap(16), s.MinHeight(RowMinHeight)).Children(func() {
		ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(RowIconGap)).Children(func() {
			if lead != nil {
				ui.Row().Key("lead").Style(s.Size(RowIcon, RowIcon), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center)).Children(lead)
			}
			RowText(c, title, description, tags...).Style(s.Grow(1), s.Shrink(1))
		})
		if control != nil {
			ui.Row().Style(s.Shrink(0), s.Gap(8)).Children(control)
		}
	})
}

// RowText is a list row's text at the row metrics: the title in the body
// size and regular weight, with any tags after it, over its description in
// the same size, muted, TitleGap below. description may be "".
func RowText(c *ui.Context, title, description string, tags ...string) ui.Element {
	o := MetaProps{Title: title, Description: description, WrapTitle: len(tags) == 0}

	if len(tags) > 0 {
		o.AfterTitle = func() { Tags(c, tags...).Style(s.Shrink(0), s.MaxWidth(s.Percent(50)), s.Overflow(s.ClipX)) }
	}
	return renderMeta(c, o, nil, func() s.Color { return theme.Of(c).Description() }).Style(s.TextColor(func() s.Color { return theme.Of(c).SurfaceForeground }))
}

// SwitchRow is a setting turned on and off.
func SwitchRow(c *ui.Context, key any, title, description string, on *ui.Signal[bool]) ui.Element {
	var control ui.Element
	Row(c, key, title, description, func() { control = ui.Switch(on, "").Key("switch").Label(title) })
	return control
}

// FormSwitch is a compact, rounded-bordered toggle field for forms and dialogs,
// visually aligned with TextInput and SelectField controls.
func FormSwitch(c *ui.Context, key any, title, description string, on *ui.Signal[bool], disabled bool) ui.Element {
	padY := float32(8)
	if description != "" {
		padY = 10
	}
	var control ui.Element
	row := ui.Row().Key(key).Style(s.Width(s.Fill), s.MinHeight(40), s.Padding(padY, 12), s.Gap(12), s.Align(s.Center), s.Dynamic(func() s.Attr {
		p := theme.Of(c)
		return s.Of(s.Radius(p.Radius), s.BorderWidth(1), s.BorderColor(p.Input), s.Background(p.Foreground.Alpha(.02)), s.When(!disabled, s.Hover(s.Background(p.Foreground.Alpha(.04)))))
	}))
	row.Children(func() {
		ui.Column().Key("text").Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(TitleGap)).Children(func() {
			ui.Text(title).Key("title").Style(s.FontSize(RowFont), s.TextColor(func() s.Color {
				if disabled {
					return theme.Of(c).MutedForeground
				}
				return theme.Of(c).Foreground
			}))
			if description != "" {
				ui.Text(description).Key("desc").Style(s.FontSize(CaptionFont), s.TextColor(func() s.Color { return theme.Of(c).Description() }))
			}
		})
		control = ui.Switch(on, "").Key("switch").Label(title).Disabled(disabled)
	})
	return control
}

// SegmentedRow is a choice among a few labels, side by side.
func SegmentedRow(c *ui.Context, key any, title, description string, chosen *ui.Signal[int], labels ...string) ui.Element {
	var control ui.Element
	Row(c, key, title, description, func() { control = Segmented(c, "segments", chosen, labels, SegmentedProps{}).Label(title) })
	return control
}

// WideRow is a Row whose control takes 256 DIPs and wraps under the title
// when the page is narrow: selects, inputs and sliders.
func WideRow(c *ui.Context, key any, title, description string, control func()) ui.Element {
	return ui.Row().Key(key).Style(s.Padding(RowPad, 0), s.Gap(16), s.MinHeight(RowMinHeight), s.Wrap(true)).Children(func() {
		RowText(c, title, description).Style(s.Grow(1), s.Shrink(1), s.MinWidth(160))
		ui.Row().Style(s.Width(256), s.MaxWidth(s.Percent(100)), s.Margin(0, 0, 0, s.AutoMargin), s.Gap(8), s.Justify(s.End)).Children(control)
	})
}

// Entry is a record in a group's card: its content, then an optional control
// and small ghost actions, at the row metrics. control and actions may be
// nil.
func Entry(c *ui.Context, key any, content, control, actions func()) ui.Element {
	return ui.Row().Key(key).Style(s.Padding(RowPad, 0), s.Gap(12), s.MinHeight(RowMinHeight)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(content)
		if control != nil {
			ui.Row().Style(s.Shrink(0)).Children(control)
		}
		if actions != nil {
			ui.Row().Style(s.Shrink(0), s.Gap(8)).Children(actions)
		}
	})
}

// Record is an entry's content: a medium title over a muted detail,
// TitleGap below, each on one line; detail may be "".
func Record(c *ui.Context, title, detail string) {
	Meta(c, MetaProps{Title: title, Description: detail, DescriptionLines: 1}).Style(s.TextColor(func() s.Color { return theme.Of(c).SurfaceForeground }))
}

// TagRecord is Record with its facts as Tags under the title in place of
// a detail line.
func TagRecord(c *ui.Context, title string, tags ...string) {
	ui.Column().Style(s.MinWidth(0), s.Gap(TitleGap)).Children(func() {
		ui.Text(title).Style(s.FontSize(RowFont), s.SingleLine(true), s.TextColor(func() s.Color { return theme.Of(c).SurfaceForeground }))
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
		b.Style(s.Opacity(0.5))
	}
	return b
}

// TextAction is an entry's small ghost button with a label.
func TextAction(c *ui.Context, label string, disabled bool) ui.Element {
	b := GhostLook(c, ui.ButtonBase().Label(label).Disabled(disabled), false).Style(s.Height(28), s.PaddingX(8)).Children(func() { ui.Text(label).Style(s.FontSize(RowFont), s.SingleLine(true)) })
	if disabled {
		b.Style(s.Opacity(0.5))
	}
	return b
}

// TextActionBusy is TextAction, and while the operation it started runs the
// busy mark (Busy) before its label and no press.
func TextActionBusy(c *ui.Context, label string, disabled, busy bool) ui.Element {
	b := GhostLook(c, ui.ButtonBase().Label(label).Disabled(disabled || busy).Busy(busy), false).Style(s.Height(28), s.PaddingX(8), s.Gap(6)).Children(func() {
		if busy {
			Busy(c)
		}
		ui.Text(label).Style(s.FontSize(RowFont), s.SingleLine(true))
	})
	if disabled && !busy {
		b.Style(s.Opacity(0.5))
	}
	return b
}
