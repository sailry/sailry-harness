package kit

import (
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// PanelHeaderHeight aligns the workspace title, page actions and details tabs.
const PanelHeaderHeight = 52

// SidebarPane lays out the navigation column's standard scaffold: an optional
// fixed header slot (typically NewSessionButton and optional secondary
// controls) over a scrolling body of groups and lists, with an optional footer.
type SidebarPane struct {
	Key    any
	Header func()
	Footer func()
}

func (p SidebarPane) Draw(c *ui.Context, body func()) {
	p.frame(c, func() {
		scrollKey := p.Key
		if scrollKey == nil {
			scrollKey = "sidebar-scroll"
		}
		ui.ScrollView().Key(scrollKey).Style(s.Grow(1), s.Width(s.Fill), s.Padding(8, 12), s.Gap(14)).Children(body)
	})
}

// DrawGrouped keeps the frame fixed while each group scrolls its own rows.
func (p SidebarPane) DrawGrouped(c *ui.Context, body func()) {
	p.frame(c, func() {
		ui.Column().Key(p.Key).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.PaddingY(8), s.Gap(14), s.Overflow(s.Clip)).Children(body)
	})
}

func (p SidebarPane) frame(c *ui.Context, body func()) {
	if p.Header != nil {
		ui.Column().Key("header").Style(s.Width(s.Fill), s.Shrink(0), s.Height(PanelHeaderHeight), s.Justify(s.Center), s.PaddingX(12)).Children(p.Header)
	}
	body()
	if p.Footer != nil {
		p.Footer()
	}
}

// SidebarGroup is the conversation navigation's disclosure header and action
// strip. A nil Open keeps state on the keyed group.
type SidebarGroup struct {
	Key, Title, Art string
	TitleKey        string // Optional translation key in place of a fixed Title.
	Count           int
	Open            *ui.Signal[bool]
	Actions         func(color s.Color)
	// AddProject supplies the native folder-plus action in the header.
	AddProject func()
}

func (g SidebarGroup) Draw(c *ui.Context, children func()) {
	group := ui.Column().Key(g.Key)
	group.Children(func() {
		parts := g.header(c, ui.Row())
		sidebarPanel(parts, func() { ui.Column().Style(s.PaddingTop(SidebarRowGap)).Children(children) })
	})
}

// FadeScrollEdges softens only the edges that hide more rows. Limit the
// fade on short groups to keep most of a single visible row fully readable.
func FadeScrollEdges(rows ui.Element) {
	state := ui.NewScrollState()
	rows.TrackScroll(state)
	size := rows.Size()
	ui.Effect(func() {
		height := size.Get().Height
		if height <= 0 || state.MaxY() <= .5 {
			rows.Mask()
			return
		}
		ScrollFadeMask(rows, state.Y(), state.MaxY(), 180, min(0.16, 16/height))
	})
}

var sidebarDisclosureMotion = &ui.Transition{Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut}}

func sidebarPanel(parts *ui.CollapsibleParts, children func()) {
	parts.Panel(func(panel ui.Element) {
		panel.Style(ui.Animate(sidebarDisclosureMotion), s.Enter(s.Collapse(true)), s.Exit(s.Collapse(true)))
		children()
	})
}

func sidebarChevron(c *ui.Context, open *ui.Signal[bool], size float32) ui.Element {
	return ui.Icon(icons.ChevronDown).Style(s.FontSize(size), s.Shrink(0), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }),
		ui.Animate(&ui.Transition{Animation: sidebarDisclosureMotion.Animation, Pose: true}), s.Rotate(-90), s.When(open, s.Rotate(0))).Label(func() string {
		if open.Get() {
			return i18n.T(c, "workspace_collapse")
		}
		return i18n.T(c, "workspace_expand")
	})
}

// DrawScrollable pins the disclosure and actions above a scrolling list.
// A group fits its rows up to the parent's limit, or fills the remaining
// height when fill is set.
func (g SidebarGroup) DrawScrollable(c *ui.Context, fill bool, children func()) {
	group := ui.Column().Key(g.Key).Style(s.Shrink(1), s.MinHeight(32))
	if fill {
		group.Style(s.Grow(1))
	}
	group.Children(func() {
		parts := g.header(c, ui.Row().Style(s.MarginX(12)))
		// A long sibling must not shrink a short list down to just its header.
		group.Style(s.When(g.Open, s.MinHeight(32+SidebarChildHeight+SidebarRowGap)))
		rows := ui.ScrollView().Key("rows").Style(s.Shrink(1), s.MinHeight(0), s.PaddingX(12))
		FadeScrollEdges(rows)
		if fill {
			rows.Style(s.Grow(1))
		}
		rows.Children(func() {
			sidebarPanel(parts, func() { ui.Column().Style(s.PaddingTop(SidebarRowGap)).Children(children) })
		})
	})
}

func (g *SidebarGroup) header(c *ui.Context, row ui.Element) *ui.CollapsibleParts {
	if g.Open == nil {
		g.Open = ui.NewSignal(true)
	}
	muted := func() s.Color { return theme.Of(c).MutedForeground }
	var parts *ui.CollapsibleParts
	row.Style(s.Height(32), s.Shrink(0), s.Align(s.Center)).Children(func() {
		parts = ui.CollapsibleBase(g.Open)
		title := func() string {
			if g.TitleKey != "" {
				return i18n.T(c, g.TitleKey)
			}
			return g.Title
		}
		parts.Trigger.Label(func() string {
			if g.Count > 0 {
				return title() + " " + strconv.Itoa(g.Count)
			}
			return title()
		}).Style(s.Dynamic(func() s.Attr {
			p := theme.Of(c)
			return s.Of(s.TextColor(p.HeadingInk()), s.Hover(s.TextColor(p.BodyInk())), s.FocusVisible(s.TextColor(p.BodyInk())), s.Radius(p.Radius))
		}))
		parts.Trigger.Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(32), s.PaddingX(8), s.Gap(6), s.Cursor(s.CursorPointer)).Children(func() {
			sidebarChevron(c, g.Open, 12)
			if g.Art != "" {
				ui.Dynamic(func() {
					if HasArtIcon(c, g.Art) {
						ArtIcon(c, g.Art, nil, 14, s.Color{})
					}
				})
			}
			label := ui.Text(title).Style(s.FontSize(RowFont), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.Ellipsis("…"))
			levelLine(c, label, RowFont, 0, func() *ui.TextLayout { return c.ShapeText(title(), s.FontSize(RowFont), 0) })
			if g.Count > 0 {
				Tag(c, strconv.Itoa(g.Count)).Key("count").Style(s.Background(func() s.Color { return theme.Of(c).Muted }), s.TextColor(muted), s.Shrink(0))
			}
		})
		if g.Actions != nil || g.AddProject != nil {
			// A 20 DIP action centers a 14 DIP glyph, 3 DIP in from its
			// edge; the strip gives that back so the last glyph ends 8 DIP
			// from the side, in line with the rows' trailing marks.
			ui.Row().Style(s.Gap(8), s.PaddingEnd(8-3), s.Align(s.Center)).Children(func() {
				if g.Actions != nil {
					ui.DynamicOn(muted, g.Actions)
				}
				if g.AddProject != nil {
					localizedButton(c, IconButton(c, icons.Plus, "", 20, false), "project_add").Key("add").Style(s.TextColor(muted)).OnClick(g.AddProject)
				}
			})
		}
	})
	return parts
}

const sidebarTreeGuideCenter = 17

// SidebarTreeInset aligns child rows and paging controls in both sidebars.
const SidebarTreeInset = sidebarTreeGuideCenter + 6

// SidebarTreeRows provides the shared indentation and spacing without a guide.
func SidebarTreeRows(c *ui.Context) ui.Element {
	return ui.Column().Key("session-tree").Style(s.Margin(SidebarRowGap, 0, 4, 0), s.Gap(SidebarRowGap), s.PaddingStart(SidebarTreeInset))
}

// SidebarTree keeps the navigation guide under the parent glyph.
func SidebarTree(c *ui.Context, children func()) {
	SidebarTreeRows(c).Children(func() {
		SidebarTreeGuide(c, sidebarTreeGuideCenter)
		children()
	})
}

// SidebarTreeGuide marks a child group below its parent's icon.
func SidebarTreeGuide(c *ui.Context, center float32) {
	ui.Box().Key("guide").Style(s.Position(s.Absolute), s.InsetStart(center), s.Top(0), s.Bottom(0), s.Width(1), s.Background(func() s.Color { return theme.Of(c).WorkspaceBorder() })).PassThrough(true)
}

// SidebarFolderRow is a generic collapsible folder row in the sidebar: a
// folder glyph (or custom Icon), 14px title, optional hover/persistent
// trailing actions, hover-revealed chevron (swapping with Badge), native
// context menu, and indented children.
type SidebarFolderRow struct {
	Key      any
	Title    string
	Icon     *ui.SVG
	Open     *ui.Signal[bool]
	Selected bool
	Select   func()
	Menu     func(*ui.Menu)
	Badge    func() string
	Trailing func(hovered bool)
}

// Both kinds of parent row select on their first activation and toggle
// the native disclosure on later activations.
func sidebarParent(c *ui.Context, title string, open *ui.Signal[bool], selected, project, expandable bool, selectRow func(), menu func(*ui.Menu)) (ui.Element, *ui.CollapsibleParts, *ui.Signal[bool]) {
	var parts *ui.CollapsibleParts
	var b ui.Element
	if expandable {
		parts = ui.CollapsibleBase(open)
		b = parts.Trigger
	} else {
		b = ui.ButtonBase().Key("trigger")
	}
	hovered := ui.NewSignal(false)
	b.OnHover(hovered.Set)
	if selectRow != nil && !selected {
		b.OnClick(func() {
			if expandable {
				open.Set(true)
			}
			selectRow()
		})
	}
	b.Label(title).Style(s.Height(SidebarParentHeight), s.PaddingX(8), s.Gap(10), s.Cursor(s.CursorPointer), s.Dynamic(func() s.Attr {
		p := theme.Of(c)
		ink := p.SidebarForeground
		if project {
			ink = p.BodyInk()
		}
		if selected {
			ink = p.SidebarAccentForeground
		}
		return s.Of(s.Radius(p.Radius), s.Background(p.SidebarItem(selected, false)), s.Hover(s.Background(p.SidebarItem(selected, true))), s.TextColor(ink))
	}))
	if selected {
		b.AccessSelected(true)
	}
	if menu != nil {
		b.ContextMenu(menu)
	}
	return b, parts, hovered
}

func (r SidebarFolderRow) Draw(c *ui.Context, children func()) {
	group := ui.Column().Key(r.Key)
	if r.Open == nil {
		r.Open = ui.NewSignal(true)
	}
	group.Children(func() {
		b, parts, hovered := sidebarParent(c, r.Title, r.Open, r.Selected, false, children != nil, r.Select, r.Menu)
		b.Children(func() {
			glyph := r.Icon
			if glyph == nil {
				glyph = icons.Project("folder")
			}
			ui.Icon(glyph).Style(s.FontSize(18), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }), s.Shrink(0))
			Level(c, ui.Text(r.Title).Style(s.FontSize(RowFont), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0)), RowFont, r.Title)
			if r.Trailing != nil {
				ui.DynamicOn(hovered.Get, r.Trailing)
			}
			ui.Box().Key("end").Style(s.Size(14), s.Shrink(0)).Children(func() {
				var chevron ui.Element
				if children != nil {
					chevron = sidebarChevron(c, r.Open, 14)
				} else {
					chevron = ui.Icon(icons.ChevronDown).Style(s.FontSize(14), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground.Alpha(0.32) }), s.Rotate(-90))
				}
				chevron.Style(s.Opacity(0), s.When(hovered, s.Opacity(1)))
				if r.Badge != nil {
					badge := ui.Row().Key("badge").Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Height(14), s.Align(s.Center)).PassThrough(true)
					badge.Style(s.When(hovered, s.Opacity(0)))
					badge.Children(func() {
						if description := r.Badge(); description != "" {
							b.Description(description)
						}
					})
				}
			})
		})
		if children != nil {
			sidebarPanel(parts, func() { SidebarTree(c, children) })
		}
	})
}

// SidebarListRow is a selectable flat or nested sidebar row with optional
// leading mark, optional detail (stacked below the title by default, or
// trailing inline on one line when InlineDetail is true), hover-aware trailing
// slot, and native context menu.
type SidebarListRow struct {
	Key           any
	Title         string
	Detail        string
	InlineDetail  bool
	Selected      bool
	Active        bool
	Nested        bool
	Leading       func()
	Trailing      func(hovered bool)
	Menu          func(*ui.Menu)
	OnClick       func()
	OnDoubleClick func()
}

func (r SidebarListRow) Draw(c *ui.Context) ui.Element {
	inset := float32(8)
	if r.Nested {
		inset = 30
	}
	stackedDetail := r.Detail != "" && !r.InlineDetail
	row := ui.ButtonBase().Key(r.Key).Label(r.Title).Style(s.Cursor(s.CursorPointer))
	if r.Detail != "" {
		row.Description(r.Detail)
	}
	hovered := ui.NewSignal(false)
	row.OnHover(hovered.Set)
	SidebarRowLook(c, row, r.Selected, r.Active || stackedDetail, false, inset)
	if r.Menu != nil {
		row.ContextMenu(r.Menu)
	}
	if stackedDetail {
		row.Style(s.Height(SidebarDetailRowHeight), s.Gap(10), s.Align(s.Center))
	}
	row.Children(func() {
		if r.Leading != nil {
			r.Leading()
		}
		if stackedDetail {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text(r.Title).Style(s.FontSize(RowFont), s.SingleLine(true), s.Ellipsis("…"))
				ui.Text(r.Detail).Style(s.FontSize(RowFont), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
			})
		} else if r.InlineDetail && r.Detail != "" {
			ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Align(s.Center), s.Gap(6)).Children(func() {
				Level(c, ui.Text(r.Title).Style(s.FontSize(RowFont), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0)), RowFont, r.Title)
				Level(c, ui.Text(r.Detail).Style(s.FontSize(RowFont), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(4), s.MinWidth(0), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground.Alpha(0.72) })), RowFont, r.Detail)
			})
		} else {
			Level(c, ui.Text(r.Title).Style(s.FontSize(RowFont), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Shrink(1), s.MinWidth(0)), RowFont, r.Title)
		}
		if r.Trailing != nil {
			ui.Dynamic(func() { r.Trailing(hovered.Get()) })
		}
	})
	if r.OnClick != nil {
		row.OnClick(r.OnClick)
	}
	if r.OnDoubleClick != nil {
		row.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 {
				r.OnDoubleClick()
			}
		})
	}
	return row
}

const (
	SidebarRowGap      = 2
	SidebarChildHeight = 32
	SidebarChildInset  = 12
)

// SidebarSearch keeps the close action inside the field. Clear the query
// first so another search can start without reopening the field.
func SidebarSearch(c *ui.Context, query *ui.Signal[string], open *ui.Signal[bool], label, placeholder, closeLabel string) {
	bar := ui.Box().Style(s.Width(s.Fill), s.Margin(2, 0, 6, 0))
	bar.OnShortcut(0, ui.KeyEscape, func() {
		query.Set("")
		open.Set(false)
	})
	bar.Children(func() {
		input := ui.TextInput(query).Placeholder(placeholder).Element.Key("input").Label(label).Style(s.PaddingEnd(32), s.Width(s.Fill))
		IconButton(c, icons.Close, closeLabel, 20, false).Key("clear").Style(s.TextColor(func() s.Color { return theme.Of(c).MutedForeground })).KeepFocus().Controls(input).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.InsetEnd(6), s.MarginY(s.AutoMargin)).
			OnClick(func() {
				if query.Peek() != "" {
					query.Set("")
				} else {
					open.Set(false)
				}
			})
	})
}

// SidebarEmptyRow aligns a quiet, non-interactive hint with the child labels.
func SidebarEmptyRow(c *ui.Context, text string) {
	ui.Column().Style(s.Width(s.Fill), s.MinHeight(SidebarChildHeight), s.PaddingStart(SidebarChildInset), s.Justify(s.Center)).Children(func() {
		ui.Text(text).Style(s.FontSize(RowFont), s.TextColor(func() s.Color { return theme.Of(c).SecondaryInk() }))
	})
}

// DrawConnection renders a single-line profile under a tree guide. Active
// controls the trailing status dot independently of selection and hover.
func (r SidebarListRow) DrawConnection(c *ui.Context) ui.Element {
	r.InlineDetail = true
	actions := r.Trailing
	r.Trailing = func(hovered bool) {
		if actions != nil {
			actions(hovered)
		}
		if r.Active {
			StatusDot(c, Positive, i18n.T(c, "connector_connected")).Style(s.Size(6))
		} else {
			StatusDot(c, Neutral, i18n.T(c, "connector_not_connected")).Style(s.Size(6), s.Opacity(0.45))
		}
	}
	return r.Draw(c).Style(s.Height(SidebarChildHeight), s.PaddingStart(SidebarChildInset))
}

// SidebarParentHeight keeps the disclosure under the pointer when toggled.
const SidebarParentHeight = 37

// SidebarProjectRow uses the Shell's project glyph, disclosure, actions and
// native context menu. Pages can select a project on the first activation and
// provide their own children. Later activations toggle its shared Open flag.
type SidebarProjectRow struct {
	Key, Title, Icon, Color string
	Open                    *ui.Signal[bool]
	Selected                bool
	Select                  func()
	Menu                    func(*ui.Menu)
	Badge                   func() string // draws a mark and supplies the default accessible description
	Description             func() string // optional live description, also while the badge is hidden under the pointer
	Trailing                func(hovered bool)
}

func (r SidebarProjectRow) Draw(c *ui.Context, children func()) {
	group := ui.Column().Key(r.Key)
	if r.Open == nil {
		r.Open = ui.NewSignal(true)
	}
	group.Children(func() {
		b, parts, hovered := sidebarParent(c, r.Title, r.Open, r.Selected, true, children != nil, r.Select, r.Menu)
		b.Children(func() {
			icon := r.Icon
			if icon == "" {
				icon = "folder"
			}
			ProjectGlyph(c, r.Icon, r.Color, 18).Label(func() string { return i18n.T(c, "project_icon_"+icon) })
			Level(c, ui.Text(r.Title).Style(s.FontSize(RowFont), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Shrink(1), s.MinWidth(0)), RowFont, r.Title)
			if r.Trailing != nil {
				ui.DynamicOn(hovered.Get, r.Trailing)
			}
			if r.Description != nil {
				b.Description(r.Description)
			}
			if r.Badge != nil {
				ui.Show(func() bool { return !hovered.Get() }, func() {
					if description := r.Badge(); r.Description == nil && description != "" {
						b.Description(description)
					}
				})
			}
			if children != nil {
				sidebarChevron(c, r.Open, 14)
			} else {
				ui.Show(hovered, func() {
					ui.Icon(icons.ChevronDown).Style(s.FontSize(14), s.Shrink(0), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground.Alpha(.32) }), s.Rotate(-90))
				})
			}
		})
		if children != nil {
			sidebarPanel(parts, func() { ui.Column().Style(s.Gap(2)).Children(children) })
		}
	})
}

// SidebarRowLook applies the session row geometry and the theme's hover and
// selection colors to a native button (or an inline editor). The row follows
// theme changes; the return value is its initial text color.
func SidebarRowLook(c *ui.Context, row ui.Element, selected, active, editing bool, inset float32) s.Color {
	ink := ui.NewMemo(func() s.Color { return sidebarInk(c, selected, active) })
	row.Style(s.Height(28), s.PaddingStart(inset), s.PaddingEnd(8), s.Gap(8), s.TextColor(ink), ui.Animate(&controlHover), s.Dynamic(func() s.Attr {
		p := theme.Of(c)
		hover := s.Background(p.SidebarItem(selected, true))
		if !selected && !editing {
			hover = s.Of(hover, s.TextColor(p.SidebarForeground))
		}
		return s.Of(s.Radius(p.Radius), s.Background(p.SidebarItem(selected, false)), s.Hover(hover))
	}))
	if editing {
		row.Style(s.CaretColor(ink))
	} else if selected {
		row.AccessSelected(true)
	}
	return ink.Peek()
}

func sidebarInk(c *ui.Context, selected, active bool) s.Color {
	p := theme.Of(c)
	if selected {
		return p.SidebarAccentForeground
	}
	if active {
		return p.SidebarForeground
	}
	return p.MutedForeground
}

// SidebarEntry is a selectable page or project child with the session row's look.
func SidebarEntry(c *ui.Context, key, title string, selected, nested bool, activate func()) {
	SidebarIconEntry(c, key, title, selected, nested, nil, activate)
}

// SidebarIconEntry is SidebarEntry with an optional leading mark that the
// row's geometry and colors leave alone: leading builds it before the title,
// in its own colors when it is an image, in every state. A nil leading is
// SidebarEntry.
func SidebarIconEntry(c *ui.Context, key, title string, selected, nested bool, leading func(), activate func()) {
	SidebarIconEntryTrailing(c, key, title, selected, nested, leading, nil, activate)
}

// SidebarIconEntryTrailing is SidebarIconEntry with an optional trailing slot
// after the title (for example a count badge or health indicator). A nil
// trailing draws SidebarIconEntry.
func SidebarIconEntryTrailing(c *ui.Context, key, title string, selected, nested bool, leading, trailing func(), activate func()) ui.Element {
	inset := float32(8)
	if nested {
		inset = 30
	}
	row := ui.ButtonBase().Key(key).Label(title)
	SidebarRowLook(c, row, selected, false, false, inset)
	return row.Children(func() {
		if leading != nil {
			leading()
		}
		Level(c, ui.Text(title).Style(s.FontSize(RowFont), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0)), RowFont, title)
		if trailing != nil {
			trailing()
		}
	}).OnClick(activate)
}

// SidebarDetailRowHeight is a SidebarDetailEntry's height: a 14 DIP title
// over a 14 DIP detail line.
const SidebarDetailRowHeight = 46

// SidebarDetailEntry is SidebarIconEntry with a short detail under the
// title, the whole row one button. The title reads in the sidebar's
// foreground (the accent one when selected), the detail in the muted one;
// hover and selection change neither size nor weight, and each line ends in
// an ellipsis where the row is too narrow. leading, at the left, is centred
// on both lines. An empty detail is SidebarIconEntry.
func SidebarDetailEntry(c *ui.Context, key, title, detail string, selected, nested bool, leading func(), activate func()) {
	if detail == "" {
		SidebarIconEntry(c, key, title, selected, nested, leading, activate)
		return
	}
	inset := float32(8)
	if nested {
		inset = 30
	}
	row := ui.ButtonBase().Key(key).Label(title).Description(detail)
	SidebarRowLook(c, row, selected, true, false, inset)
	row.Style(s.Height(SidebarDetailRowHeight), s.Gap(10), s.Align(s.Center)).Children(func() {
		if leading != nil {
			leading()
		}
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text(title).Style(s.FontSize(RowFont), s.SingleLine(true))
			ui.Text(detail).Style(s.FontSize(RowFont), s.SingleLine(true), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
		})
	}).OnClick(activate)
}

// SidebarDetailEntryTrailing is SidebarDetailEntry with an optional trailing
// slot on the title line and returns the row element so callers can attach a
// context menu.
func SidebarDetailEntryTrailing(c *ui.Context, key, title, detail string, selected, nested bool, leading, trailing func(), activate func()) ui.Element {
	if detail == "" {
		return SidebarIconEntryTrailing(c, key, title, selected, nested, leading, trailing, activate)
	}
	inset := float32(8)
	if nested {
		inset = 30
	}
	row := ui.ButtonBase().Key(key).Label(title).Description(detail)
	SidebarRowLook(c, row, selected, true, false, inset)
	return row.Style(s.Height(SidebarDetailRowHeight), s.Gap(8), s.Align(s.Center)).Children(func() {
		if leading != nil {
			leading()
		}
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				Level(c, ui.Text(title).Style(s.FontSize(RowFont), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Shrink(1), s.MinWidth(0)), RowFont, title)
				if trailing != nil {
					trailing()
				}
			})
			ui.Text(detail).Style(s.FontSize(RowFont), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(func() s.Color { return theme.Of(c).MutedForeground }))
		})
	}).OnClick(activate)
}
