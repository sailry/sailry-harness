//go:build !mygo1

package kit

import (
	"strconv"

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
		ui.Scroll(c.Key(scrollKey)).Grow(1).FillWidth().Padding(8, 12).Gap(14).Children(body)
	})
}

// DrawGrouped keeps the frame fixed while each group scrolls its own rows.
func (p SidebarPane) DrawGrouped(c *ui.Context, body func()) {
	p.frame(c, func() {
		ui.Column(c.Key(p.Key)).Grow(1).MinHeight(0).FillWidth().PaddingY(8).Gap(14).Clip().Children(body)
	})
}

func (p SidebarPane) frame(c *ui.Context, body func()) {
	if p.Header != nil {
		ui.Column(c.Key("header")).FillWidth().Shrink(0).Height(PanelHeaderHeight).Justify(ui.Center).PaddingX(12).Children(p.Header)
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
	Count           int
	Open            *bool
	Actions         func(color ui.Color)
	// AddProject supplies the native folder-plus action in the header.
	AddProject func()
}

func (g SidebarGroup) Draw(c *ui.Context, children func()) {
	group := ui.Column(c.Key(g.Key))
	group.Children(func() {
		parts := g.header(c, group, ui.Row(c))
		parts.Panel(func() { ui.Column(c).Padding(2, 0, 0, 0).Children(children) })
	})
}

// FadeScrollEdges softens only the edges that hide more rows. Limit the
// fade on short groups to keep most of a single visible row fully readable.
func FadeScrollEdges(rows ui.Element) {
	state := ui.Local(rows, "scroll-edges", func() ui.ScrollState { return ui.ScrollState{} })
	rows.TrackScroll(state)
	if height := rows.Bounds().H; height > 0 {
		ScrollFadeMask(rows, state.Y, state.MaxY, 180, min(0.16, 16/height))
	}
}

// DrawScrollable pins the disclosure and actions above a scrolling list.
// A group fits its rows up to the parent's limit, or fills the remaining
// height when fill is set.
func (g SidebarGroup) DrawScrollable(c *ui.Context, fill bool, children func()) {
	group := ui.Column(c.Key(g.Key)).Shrink(1).MinHeight(32)
	if fill {
		group.Grow(1)
	}
	group.Children(func() {
		parts := g.header(c, group, ui.Row(c).MarginX(12))
		// A long sibling must not shrink a short list down to just its header.
		group.MinHeight(32 + (SidebarChildHeight+2)*parts.Progress())
		rows := ui.Scroll(c.Key("rows")).Shrink(1).MinHeight(0).PaddingX(12)
		FadeScrollEdges(rows)
		if fill {
			rows.Grow(1)
		}
		rows.Children(func() {
			parts.Panel(func() { ui.Column(c).Padding(2, 0, 0, 0).Children(children) })
		})
	})
}

func (g SidebarGroup) header(c *ui.Context, group, row ui.Element) ui.CollapsibleParts {
	if g.Open == nil {
		g.Open = ui.Local(group, "open", func() bool { return true })
	}
	p := theme.Of(c)
	muted := p.MutedForeground
	var parts ui.CollapsibleParts
	row.Height(32).Shrink(0).AlignItems(ui.Center).Children(func() {
		parts = ui.CollapsibleBase(c, g.Open)
		ink := p.HeadingInk()
		if parts.Trigger.Hovered() || parts.Trigger.FocusVisible() {
			ink = p.BodyInk()
		}
		parts.Trigger.Grow(1).Shrink(1).MinWidth(0).Height(32).PaddingX(8).Gap(6).Radius(p.Radius).Cursor(ui.CursorPointer).TextColor(muted).Children(func() {
			ui.Icon(c, icons.ChevronDown).FontSize(12).Rotate(-90 * (1 - parts.Progress()))
			if g.Art != "" && HasArtIcon(c, g.Art) {
				ArtIcon(c, g.Art, nil, 14, ui.Color{})
			}
			Level(c, ui.Text(c, g.Title).TextColor(ink).FontSize(RowFont).SingleLine().Shrink(1).MinWidth(0).Ellipsis("…"), RowFont, g.Title)
			if g.Count > 0 {
				Tag(c.Key("count"), strconv.Itoa(g.Count)).Background(p.Muted).TextColor(muted).Shrink(0)
			}
		})
		if g.Actions != nil || g.AddProject != nil {
			// A 20 DIP action centers a 14 DIP glyph, 3 DIP in from its
			// edge; the strip gives that back so the last glyph ends 8 DIP
			// from the side, in line with the rows' trailing marks.
			ui.Row(c).Gap(8).PaddingEnd(8 - 3).AlignItems(ui.Center).Children(func() {
				if g.Actions != nil {
					g.Actions(muted)
				}
				if g.AddProject != nil {
					IconButton(c.Key("add"), icons.Plus, i18n.T(c, "project_add"), 20, false).TextColor(muted).OnClick(g.AddProject)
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
	return ui.Column(c.Key("session-tree")).Margin(SidebarRowGap, 0, 4, 0).Gap(SidebarRowGap).PaddingStart(SidebarTreeInset)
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
	ui.Box(c.Key("guide")).Absolute().Start(center).Top(0).Bottom(0).Width(1).Background(theme.Of(c).WorkspaceBorder()).PassThrough()
}

// SidebarFolderRow is a generic collapsible folder row in the sidebar: a
// folder glyph (or custom Icon), 14px title, optional hover/persistent
// trailing actions, hover-revealed chevron (swapping with Badge), native
// context menu, and indented children.
type SidebarFolderRow struct {
	Key      any
	Title    string
	Icon     *ui.SVG
	Open     *bool
	Selected bool
	Select   func()
	Menu     func(*ui.Menu)
	Badge    func() string
	Trailing func(hovered bool)
}

func (r SidebarFolderRow) Draw(c *ui.Context, children func()) {
	p := theme.Of(c)
	group := ui.Column(c.Key(r.Key))
	if r.Open == nil {
		r.Open = ui.Local(group, "open", func() bool { return true })
	}
	group.Children(func() {
		var parts ui.CollapsibleParts
		var b ui.Element
		if children != nil {
			parts = ui.CollapsibleBase(c, r.Open)
			b = parts.Trigger
		} else {
			b = ui.ButtonBase(c.Key("trigger"))
		}
		hovered := b.Hovered()
		if r.Select != nil && !r.Selected {
			b.OnClick(func() {
				if children != nil {
					*r.Open = true
				}
				r.Select()
			})
		}
		b.Label(r.Title).Height(SidebarParentHeight).PaddingX(8).Gap(10).Radius(p.Radius).Cursor(ui.CursorPointer).Background(p.SidebarItem(r.Selected, hovered)).TextColor(p.SidebarForeground)
		if r.Selected {
			b.AccessSelected(true).TextColor(p.SidebarAccentForeground)
		}
		if r.Menu != nil {
			b.ContextMenu(r.Menu)
		}
		b.Children(func() {
			glyph := r.Icon
			if glyph == nil {
				glyph = icons.Project("folder")
			}
			ui.Icon(c, glyph).FontSize(18).TextColor(p.MutedForeground).Shrink(0)
			Level(c, ui.Text(c, r.Title).FontSize(RowFont).SingleLine().Grow(1).Shrink(1).MinWidth(0), RowFont, r.Title)
			if r.Trailing != nil {
				r.Trailing(hovered)
			}
			label := "workspace_expand"
			if *r.Open {
				label = "workspace_collapse"
			}
			ui.Box(c.Key("end")).Size(14, 14).Shrink(0).Children(func() {
				var chevron ui.Element
				if children != nil {
					chevron = ui.Icon(c, icons.ChevronDown).FontSize(14).TextColor(p.MutedForeground).Label(i18n.T(c, label)).Rotate(-90 * (1 - parts.Progress()))
				} else {
					chevron = ui.Icon(c, icons.ChevronDown).FontSize(14).TextColor(p.MutedForeground.Alpha(0.32)).Rotate(-90)
				}
				if !hovered {
					chevron.Opacity(0)
				}
				if r.Badge != nil {
					badge := ui.Row(c.Key("badge")).Absolute().Top(0).Right(0).Height(14).AlignItems(ui.Center).PassThrough()
					if hovered {
						badge.Opacity(0)
					}
					badge.Children(func() {
						if description := r.Badge(); description != "" {
							b.Description(description)
						}
					})
				}
			})
		})
		if children != nil {
			parts.Panel(func() { SidebarTree(c, children) })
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
	p := theme.Of(c)
	inset := float32(8)
	if r.Nested {
		inset = 30
	}
	stackedDetail := r.Detail != "" && !r.InlineDetail
	row := ui.ButtonBase(c.Key(r.Key)).Label(r.Title).Cursor(ui.CursorPointer)
	if r.Detail != "" {
		row.Description(r.Detail)
	}
	hovered := row.Hovered()
	color := SidebarRowLook(c, row, r.Selected, r.Active, false, inset)
	if stackedDetail && !r.Selected {
		color = p.SidebarForeground
	}
	if r.Menu != nil {
		row.ContextMenu(r.Menu)
	}
	if stackedDetail {
		row.Height(SidebarDetailRowHeight).Gap(10).AlignItems(ui.Center)
	}
	row.TextColor(color).Children(func() {
		if r.Leading != nil {
			r.Leading()
		}
		if stackedDetail {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, r.Title).FontSize(RowFont).SingleLine().Ellipsis("…")
				ui.Text(c, r.Detail).FontSize(RowFont).SingleLine().Ellipsis("…").TextColor(p.MutedForeground)
			})
		} else if r.InlineDetail && r.Detail != "" {
			ui.Row(c).Grow(1).Shrink(1).MinWidth(0).AlignItems(ui.Center).Gap(6).Children(func() {
				Level(c, ui.Text(c, r.Title).FontSize(RowFont).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0), RowFont, r.Title)
				Level(c, ui.Text(c, r.Detail).FontSize(RowFont).SingleLine().Ellipsis("…").Shrink(4).MinWidth(0).TextColor(p.MutedForeground.Alpha(0.72)), RowFont, r.Detail)
			})
		} else {
			Level(c, ui.Text(c, r.Title).FontSize(RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0), RowFont, r.Title)
		}
		if r.Trailing != nil {
			r.Trailing(hovered)
		}
	})
	if r.OnClick != nil {
		row.OnClick(r.OnClick)
	}
	if r.OnDoubleClick != nil && row.DoubleClicked() {
		r.OnDoubleClick()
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
func SidebarSearch(c *ui.Context, query *string, open *bool, label, placeholder, closeLabel string) {
	bar := ui.Box(c).FillWidth().Margin(2, 0, 6, 0)
	bar.OnShortcut(0, ui.KeyEscape, func() {
		*query = ""
		*open = false
	})
	bar.Children(func() {
		input := ui.TextInput(c.Key("input"), query).Label(label).Placeholder(placeholder).PaddingEnd(32).FillWidth()
		IconButton(c.Key("clear"), icons.Close, closeLabel, 20, false).
			TextColor(theme.Of(c).MutedForeground).KeepFocus().Controls(input).
			Absolute().Top(0).Bottom(0).End(6).MarginY(ui.Auto).
			OnClick(func() {
				if *query != "" {
					*query = ""
				} else {
					*open = false
				}
			})
	})
}

// SidebarEmptyRow aligns a quiet, non-interactive hint with the child labels.
func SidebarEmptyRow(c *ui.Context, text string) {
	ui.Column(c).FillWidth().MinHeight(SidebarChildHeight).PaddingStart(SidebarChildInset).Justify(ui.Center).Children(func() {
		ui.Text(c, text).FontSize(RowFont).TextColor(theme.Of(c).SecondaryInk())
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
			StatusDot(c, Positive, i18n.T(c, "connector_connected")).Size(6, 6)
		} else {
			StatusDot(c, Neutral, i18n.T(c, "connector_not_connected")).Size(6, 6).Opacity(0.45)
		}
	}
	return r.Draw(c).Height(SidebarChildHeight).PaddingStart(SidebarChildInset)
}

// SidebarParentHeight keeps the disclosure under the pointer when toggled.
const SidebarParentHeight = 37

// SidebarProjectRow uses the Shell's project glyph, disclosure, actions and
// native context menu. Pages can select a project on the first activation and
// provide their own children. Later activations toggle its shared Open flag.
type SidebarProjectRow struct {
	Key, Title, Icon, Color string
	Open                    *bool
	Selected                bool
	Select                  func()
	Menu                    func(*ui.Menu)
	Badge                   func() string // draws a mark at the row's end, hidden under the pointer, and returns its accessible description
	Trailing                func(hovered bool)
}

func (r SidebarProjectRow) Draw(c *ui.Context, children func()) {
	p := theme.Of(c)
	group := ui.Column(c.Key(r.Key))
	if r.Open == nil {
		r.Open = ui.Local(group, "open", func() bool { return true })
	}
	group.Children(func() {
		var parts ui.CollapsibleParts
		var b ui.Element
		if children != nil {
			parts = ui.CollapsibleBase(c, r.Open)
			b = parts.Trigger
		} else {
			b = ui.ButtonBase(c.Key("trigger"))
		}
		hovered := b.Hovered()
		if r.Select != nil && !r.Selected {
			b.OnClick(func() {
				if children != nil {
					*r.Open = true
				}
				r.Select()
			})
		}
		b.Label(r.Title).Height(SidebarParentHeight).PaddingX(8).Gap(10).Radius(p.Radius).Cursor(ui.CursorPointer).Background(p.SidebarItem(r.Selected, hovered)).TextColor(p.BodyInk())
		if r.Selected {
			b.AccessSelected(true).TextColor(p.SidebarAccentForeground)
		}
		if r.Menu != nil {
			b.ContextMenu(r.Menu)
		}
		b.Children(func() {
			icon := r.Icon
			if icon == "" {
				icon = "folder"
			}
			ProjectGlyph(c, r.Icon, r.Color, 18).Label(i18n.T(c, "project_icon_"+icon))
			Level(c, ui.Text(c, r.Title).FontSize(RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0), RowFont, r.Title)
			if r.Trailing != nil {
				r.Trailing(hovered)
			}
			if !hovered && r.Badge != nil {
				if description := r.Badge(); description != "" {
					b.Description(description)
				}
			}
			if children != nil {
				label := "workspace_expand"
				if *r.Open {
					label = "workspace_collapse"
				}
				ui.Icon(c, icons.ChevronDown).FontSize(14).Shrink(0).TextColor(p.MutedForeground).Label(i18n.T(c, label)).Rotate(-90 * (1 - parts.Progress()))
			} else if hovered {
				ui.Icon(c, icons.ChevronDown).FontSize(14).Shrink(0).TextColor(p.MutedForeground.Alpha(0.32)).Rotate(-90)
			}
		})
		if children != nil {
			parts.Panel(func() { ui.Column(c).Gap(2).Children(children) })
		}
	})
}

// SidebarRowLook applies the session row geometry and the theme's hover and
// selection colors to a native button (or an inline editor).
func SidebarRowLook(c *ui.Context, row ui.Element, selected, active, editing bool, inset float32) ui.Color {
	p := theme.Of(c)
	hovered := row.Hovered()
	row.Height(28).PaddingStart(inset).PaddingEnd(8).Gap(8).Radius(p.Radius).Background(p.SidebarItem(selected, hovered)).Transition(controlHover)
	if selected {
		if !editing {
			row.AccessSelected(true)
		}
		return p.SidebarAccentForeground
	}
	if hovered || active {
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
	row := ui.ButtonBase(c.Key(key)).Label(title)
	color := SidebarRowLook(c, row, selected, false, false, inset)
	return row.TextColor(color).Children(func() {
		if leading != nil {
			leading()
		}
		Level(c, ui.Text(c, title).FontSize(RowFont).SingleLine().Grow(1).Shrink(1).MinWidth(0), RowFont, title)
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
	p := theme.Of(c)
	inset := float32(8)
	if nested {
		inset = 30
	}
	row := ui.ButtonBase(c.Key(key)).Label(title).Description(detail)
	color := SidebarRowLook(c, row, selected, false, false, inset)
	if !selected {
		color = p.SidebarForeground
	}
	row.Height(SidebarDetailRowHeight).Gap(10).AlignItems(ui.Center).TextColor(color).Children(func() {
		if leading != nil {
			leading()
		}
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, title).FontSize(RowFont).SingleLine()
			ui.Text(c, detail).FontSize(RowFont).SingleLine().TextColor(p.MutedForeground)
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
	p := theme.Of(c)
	inset := float32(8)
	if nested {
		inset = 30
	}
	row := ui.ButtonBase(c.Key(key)).Label(title).Description(detail)
	color := SidebarRowLook(c, row, selected, false, false, inset)
	if !selected {
		color = p.SidebarForeground
	}
	return row.Height(SidebarDetailRowHeight).Gap(8).AlignItems(ui.Center).TextColor(color).Children(func() {
		if leading != nil {
			leading()
		}
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				Level(c, ui.Text(c, title).FontSize(RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0), RowFont, title)
				if trailing != nil {
					trailing()
				}
			})
			ui.Text(c, detail).FontSize(RowFont).SingleLine().Ellipsis("…").TextColor(p.MutedForeground)
		})
	}).OnClick(activate)
}
