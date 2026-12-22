package kit

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Command mounts a searchable dialog. The caller filters items by reading
// query in items. Only the rows change as the query or folder changes; the
// input retains its focus, selection and composition.
func Command(c *ui.Context, key any, open *ui.Signal[bool], query *ui.Signal[string], sel *ui.Signal[int], items func() []CommandItem, props CommandProps, choose func(i int)) {
	width := props.Width
	if width == 0 {
		width = 480
	}
	size := c.Size()
	Dialog(c, open, func(panel ui.Element) {
		panel.Key(key).Label(props.Placeholder).Style(s.Width(func() float32 { return max(0, min(width, size.Get().Width-40)) }),
			s.MaxHeight(s.Percent(60)), s.Padding(0), s.Gap(0), s.Overflow(s.Clip))
		// A source may publish identical results or reuse its backing array.
		// Keep an independent snapshot and leave pressed rows mounted.
		var snapshot *[]CommandItem
		matches := ui.NewMemo(func() *[]CommandItem {
			rows := items()
			if snapshot == nil || !slices.Equal(*snapshot, rows) {
				next := slices.Clone(rows)
				snapshot = &next
			}
			return snapshot
		})
		ui.Watch(func() bool {
			i := sel.Get()
			return i != 0 && (i < 0 || i >= len(*matches.Get()))
		}, func(invalid, _ bool) {
			if invalid {
				sel.Set(0)
			}
		})
		pick := func(i int) {
			rows := *matches.Peek()
			if i >= 0 && i < len(rows) && !rows[i].Disabled {
				choose(i)
			}
		}
		back := func() bool {
			if props.Back == nil || !props.Back() {
				return false
			}
			sel.Set(0)
			return true
		}
		muted := func() s.Color { return theme.Of(c).MutedForeground }
		separator := func() s.Color { return theme.Of(c).Separator() }
		ui.Row().Key("query").Style(s.Height(45), s.PaddingX(12), s.Gap(8), s.Shrink(0), s.Align(s.Center),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(separator)).Children(func() {
			ui.Icon(icons.Search).Style(s.FontSize(16), s.TextColor(muted))
			in := ui.TextInputBase(query).Placeholder(props.Placeholder).OnChange(func() { sel.Set(0) })
			in.Key("input").Label(props.Placeholder).AutoFocus().Style(s.Grow(1), s.FontSize(RowFont),
				s.TextColor(func() s.Color { return theme.Of(c).PopoverForeground }))
			in.OnSubmit(func() { pick(sel.Peek()) })
			in.OnTextKey(func(k ui.TextKey) bool {
				if k.Mods != 0 {
					return false
				}
				switch k.Key {
				case ui.KeyDown, ui.KeyUp:
					n := len(*matches.Peek())
					if n == 0 {
						return false
					}
					delta := 1
					if k.Key == ui.KeyUp {
						delta = -1
					}
					sel.Set((sel.Peek() + delta + n) % n)
				case ui.KeyEscape:
					if k.Text() != "" {
						k.SetText("")
						sel.Set(0)
					} else if !back() {
						open.Set(false)
					}
				case ui.KeyBackspace:
					return k.Text() == "" && back()
				default:
					return false
				}
				return true
			})
		})
		// Keep the vertical inset outside the scroll so revealing a row cannot
		// place it against the edge or clip the end of a short dialog.
		ui.Column().Key("rows-inset").Style(s.PaddingY(6), s.Shrink(1), s.MinHeight(0)).Children(func() {
			ui.ScrollView().Key("rows").Style(s.MaxHeight(344), s.PaddingX(6), s.Shrink(1), s.MinHeight(0)).Children(func() {
				ui.Show(func() bool { return len(*matches.Get()) == 0 }, func() {
					ui.Text(props.Empty).Style(s.FontSize(RowFont), s.Padding(12), s.TextColor(muted))
				})
				// The caller dispatches by position. Only retain a button when
				// its item, position and preceding group boundary all agree.
				type entry struct {
					item    CommandItem
					index   int
					heading bool
				}
				ui.For(func() []entry {
					rows := *matches.Get()
					out := make([]entry, len(rows))
					for i, it := range rows {
						out[i] = entry{it, i, i == 0 || it.Group != rows[i-1].Group}
					}
					return out
				}, func(e entry) int { return e.index }, func(e entry) {
					i, it := e.index, e.item
					if e.heading {
						if i > 0 {
							ui.Box().Key(fmt.Sprint("divider-", i)).Style(s.Width(s.Fill), s.Height(1), s.Shrink(0), s.MarginY(4), s.Background(separator))
						}
						if it.Group != "" {
							ui.Text(it.Group).Style(s.FontSize(CaptionFont), s.Height(26), s.PaddingX(8), s.Shrink(0),
								s.TextColor(func() s.Color { return theme.Of(c).HeadingInk() }))
						}
					}
					button := commandRow(c, i, it, sel).OnClick(func() { pick(i) })
					ui.Watch(func() bool { return sel.Get() == i }, func(selected, _ bool) {
						if selected {
							button.ScrollIntoView(ui.ScrollIntoViewOptions{})
						}
					})
				})
			})
		})
	})
}

func commandRow(c *ui.Context, i int, it CommandItem, sel *ui.Signal[int]) ui.Element {
	id := it.ID
	if id == "" {
		id = it.Label
	}
	row := ui.ButtonBase().Key(fmt.Sprint(i, "-", id)).Label(it.Label).Disabled(it.Disabled).DimDisabled(false)
	row.OnHover(func(in bool) {
		if in && !it.Disabled {
			sel.Set(i)
		}
	}).Style(s.Height(36), s.PaddingX(8), s.Gap(8), s.Align(s.Center), s.Shrink(0), s.Disabled(s.Opacity(.5)),
		s.Dynamic(func() s.Attr {
			p := theme.Of(c)
			return s.Of(s.Radius(max(p.RadiusLg-6, 4)), s.TextColor(p.PopoverForeground),
				s.When(sel.Get() == i, s.Background(p.Hover), s.TextColor(p.HoverForeground)))
		}))
	muted := func() s.Color { return theme.Of(c).MutedForeground }
	return row.Children(func() {
		if it.Icon != nil {
			ui.Icon(it.Icon).Style(s.FontSize(16), s.Shrink(0))
		}
		ui.Text(it.Label).Style(s.FontSize(RowFont), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		if it.Detail != "" {
			ui.Text(it.Detail).Style(s.FontSize(CaptionFont), s.SingleLine(true), s.Shrink(0), s.TextColor(muted))
		}
		switch {
		case it.Folder:
			ui.Icon(icons.ChevronRight).Style(s.FontSize(14), s.TextColor(muted))
		case it.Checked:
			ui.Icon(icons.Check).Style(s.FontSize(14))
		}
	})
}
