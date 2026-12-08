package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// SidebarPane lays out the navigation column's standard scaffold: an optional
// fixed header slot (typically NewSessionButton and optional secondary
// controls) over a scrolling body of groups and lists, with an optional footer.
type SidebarPane struct {
	Key    any
	Header func()
	Footer func()
}

func (p SidebarPane) Draw(c *ui.Context, body func()) {
	if p.Header != nil {
		ui.Column(c.Key("header")).FillWidth().Shrink(0).Padding(16, 12, 8, 12).Gap(8).Children(p.Header)
	}
	scrollKey := p.Key
	if scrollKey == nil {
		scrollKey = "sidebar-scroll"
	}
	ui.Scroll(c.Key(scrollKey)).Grow(1).FillWidth().Padding(8, 12).Gap(4).Children(body)
	if p.Footer != nil {
		p.Footer()
	}
}

// SidebarGroup is the conversation navigation's disclosure header and action
// strip. A nil Open keeps state on the keyed group.
type SidebarGroup struct {
	Key, Title, Art string
	Open            *bool
	Actions         func(color ui.Color)
	// AddProject supplies the native folder-plus action in the header.
	AddProject func()
}

func (g SidebarGroup) Draw(c *ui.Context, children func()) {
	p := theme.Of(c)
	group := ui.Column(c.Key(g.Key))
	if g.Open == nil {
		g.Open = ui.Local(group, "open", func() bool { return true })
	}
	group.Children(func() {
		muted := p.HeadingInk()
		var parts ui.CollapsibleParts
		ui.Row(c).Height(26).AlignItems(ui.Center).Children(func() {
			parts = ui.CollapsibleBase(c, g.Open)
			hovered := parts.Trigger.Hovered()
			parts.Trigger.Grow(1).Shrink(1).MinWidth(0).Height(26).PaddingX(8).Gap(4).Radius(p.Radius).Cursor(ui.CursorPointer).TextColor(muted).Children(func() {
				if g.Art != "" && HasArtIcon(c, g.Art) {
					ArtIcon(c, g.Art, nil, 14, ui.Color{}).Margin(0, 4, 0, 0)
				}
				Level(c, ui.Text(c, g.Title).FontSize(CaptionFont).SingleLine(), 12, g.Title)
				chevron := ui.Icon(c, icons.ChevronDown).FontSize(12).Rotate(-90 * (1 - parts.Progress()))
				if !hovered {
					if *g.Open {
						chevron.Opacity(0)
					} else {
						chevron.Opacity(0.55)
					}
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
						IconButton(c.Key("add"), icons.FolderPlus, i18n.T(c, "project_add"), 20, false).TextColor(muted).OnClick(g.AddProject)
					}
				})
			}
		})
		parts.Panel(children)
	})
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
	group := ui.Column(c.Key(r.Key)).Gap(2)
	if r.Open == nil {
		r.Open = ui.Local(group, "open", func() bool { return true })
	}
	group.Children(func() {
		parts := ui.CollapsibleBase(c, r.Open)
		b := parts.Trigger
		hovered := b.Hovered()
		if r.Select != nil && !r.Selected {
			b.OnClick(func() {
				*r.Open = true
				r.Select()
			})
		}
		b.Label(r.Title).Height(28).PaddingX(8).Gap(8).Radius(p.Radius).Cursor(ui.CursorPointer).Background(p.SidebarItem(r.Selected, hovered)).TextColor(p.SidebarForeground)
		if r.Selected {
			b.AccessSelected(true).TextColor(p.SidebarAccentForeground)
		}
		if r.Menu != nil {
			b.ContextMenu(r.Menu)
		}
		b.Children(func() {
			glyph := r.Icon
			if glyph == nil {
				glyph = icons.Folder
			}
			ui.Icon(c, glyph).FontSize(14).TextColor(p.MutedForeground).Shrink(0)
			Level(c, ui.Text(c, r.Title).FontSize(RowFont).SingleLine().Grow(1).Shrink(1).MinWidth(0), 14, r.Title)
			if r.Trailing != nil {
				r.Trailing(hovered)
			}
			label := "workspace_expand"
			if *r.Open {
				label = "workspace_collapse"
			}
			ui.Box(c.Key("end")).Size(14, 14).Shrink(0).Children(func() {
				chevron := ui.Icon(c, icons.ChevronDown).FontSize(14).TextColor(p.MutedForeground).Label(i18n.T(c, label)).Rotate(-90 * (1 - parts.Progress()))
				hasBadge := false
				if r.Badge != nil {
					badge := ui.Row(c.Key("badge")).Absolute().Top(0).Right(0).Height(14).AlignItems(ui.Center).PassThrough()
					if hovered {
						badge.Opacity(0)
					}
					badge.Children(func() {
						if description := r.Badge(); description != "" {
							hasBadge = true
							b.Description(description)
						}
					})
				}
				if !hovered {
					if *r.Open || hasBadge {
						chevron.Opacity(0)
					} else {
						chevron.Opacity(0.55)
					}
				}
			})
		})
		parts.Panel(func() { ui.Column(c).Gap(2).Children(children) })
	})
}

// SidebarListRow is a selectable flat or nested sidebar row with optional
// leading mark, optional 12px detail (stacked below the title by default, or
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
				ui.Text(c, r.Detail).FontSize(CaptionFont).SingleLine().Ellipsis("…").TextColor(p.MutedForeground)
			})
		} else if r.InlineDetail && r.Detail != "" {
			ui.Row(c).Grow(1).Shrink(1).MinWidth(0).AlignItems(ui.Center).Gap(6).Children(func() {
				Level(c, ui.Text(c, r.Title).FontSize(RowFont).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0), 14, r.Title)
				Level(c, ui.Text(c, r.Detail).FontSize(CaptionFont).SingleLine().Ellipsis("…").Shrink(4).MinWidth(0).TextColor(p.MutedForeground.Alpha(0.72)), CaptionFont, r.Detail)
			})
		} else {
			Level(c, ui.Text(c, r.Title).FontSize(RowFont).SingleLine().Ellipsis("…").Grow(1).Shrink(1).MinWidth(0), 14, r.Title)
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
	group := ui.Column(c.Key(r.Key)).Gap(2)
	if r.Open == nil {
		r.Open = ui.Local(group, "open", func() bool { return true })
	}
	group.Children(func() {
		parts := ui.CollapsibleBase(c, r.Open)
		b := parts.Trigger
		hovered := b.Hovered()
		if r.Select != nil && !r.Selected {
			b.OnClick(func() {
				*r.Open = true
				r.Select()
			})
		}
		b.Label(r.Title).Height(28).PaddingX(8).Gap(8).Radius(p.Radius).Cursor(ui.CursorPointer).Background(p.SidebarItem(r.Selected, hovered)).TextColor(p.SidebarForeground)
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
			ProjectGlyph(c, r.Icon, r.Color, 14).Label(i18n.T(c, "project_icon_"+icon))
			Level(c, ui.Text(c, r.Title).FontSize(RowFont).SingleLine().Grow(1).Shrink(1), 14, r.Title)
			if r.Trailing != nil {
				r.Trailing(hovered)
			}
			label := "workspace_expand"
			if *r.Open {
				label = "workspace_collapse"
			}
			// The row's end holds the chevron under the pointer and the badge
			// otherwise, which ends where other rows' marks do.
			ui.Box(c.Key("end")).Size(14, 14).Shrink(0).Children(func() {
				chevron := ui.Icon(c, icons.ChevronDown).FontSize(14).TextColor(p.MutedForeground).Label(i18n.T(c, label)).Rotate(-90 * (1 - parts.Progress()))
				hasBadge := false
				if r.Badge != nil {
					badge := ui.Row(c.Key("badge")).Absolute().Top(0).Right(0).Height(14).AlignItems(ui.Center).PassThrough()
					if hovered {
						badge.Opacity(0)
					}
					badge.Children(func() {
						if description := r.Badge(); description != "" {
							hasBadge = true
							b.Description(description)
						}
					})
				}
				if !hovered {
					if *r.Open || hasBadge {
						chevron.Opacity(0)
					} else {
						chevron.Opacity(0.55)
					}
				}
			})
		})
		parts.Panel(func() { ui.Column(c).Gap(2).Children(children) })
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
		Level(c, ui.Text(c, title).FontSize(RowFont).SingleLine().Grow(1).Shrink(1).MinWidth(0), 14, title)
		if trailing != nil {
			trailing()
		}
	}).OnClick(activate)
}

// SidebarDetailRowHeight is a SidebarDetailEntry's height: a 14 DIP title
// over a 12 DIP detail line.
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
			ui.Text(c, detail).FontSize(CaptionFont).SingleLine().TextColor(p.MutedForeground)
		})
	}).OnClick(activate)
}
