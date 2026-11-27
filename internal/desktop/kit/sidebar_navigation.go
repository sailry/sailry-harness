package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// SidebarGroup is the conversation navigation's disclosure header, optional
// section divider and action strip. A nil Open keeps state on the keyed group.
type SidebarGroup struct {
	Key, Title, Art string
	Open            *bool
	Divider         bool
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
		if g.Divider {
			ui.Box(c.Key("divider")).Height(1).FillWidth().Shrink(0).Background(p.Separator()).PassThrough()
		}
		muted := p.MutedForeground.Alpha(.7)
		var parts ui.CollapsibleParts
		ui.Row(c).Height(32).AlignItems(ui.Center).Children(func() {
			parts = ui.CollapsibleBase(c, g.Open)
			hovered := parts.Trigger.Hovered()
			parts.Trigger.Grow(1).Shrink(1).MinWidth(0).Height(32).PaddingX(8).Gap(4).Radius(p.Radius).Cursor(ui.CursorPointer).TextColor(muted).Children(func() {
				if g.Art != "" && HasArtIcon(c, g.Art) {
					ArtIcon(c, g.Art, nil, 16, ui.Color{}).Margin(0, 4, 0, 0)
				}
				Level(c, ui.Text(c, g.Title).FontSize(14).SingleLine(), 14, g.Title)
				chevron := ui.Icon(c, icons.ChevronDown).FontSize(12).Rotate(-90 * (1 - parts.Progress()))
				if !hovered {
					chevron.Opacity(0)
				}
			})
			if g.Actions != nil || g.AddProject != nil {
				ui.Row(c).Gap(8).PaddingEnd(8).AlignItems(ui.Center).Children(func() {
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

// SidebarProjectRow uses the Shell's project glyph, disclosure, actions and
// native context menu. Pages can select a project on the first activation and
// provide their own children. Later activations toggle its shared Open flag.
type SidebarProjectRow struct {
	Key, Title, Icon, Color string
	Open                    *bool
	Selected                bool
	Select                  func()
	Menu                    func(*ui.Menu)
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
			Level(c, ui.Text(c, r.Title).FontSize(14).SingleLine().Grow(1).Shrink(1), 14, r.Title)
			if r.Trailing != nil {
				r.Trailing(hovered)
			}
			label := "workspace_expand"
			if *r.Open {
				label = "workspace_collapse"
			}
			chevron := ui.Icon(c, icons.ChevronDown).FontSize(14).TextColor(p.MutedForeground).Label(i18n.T(c, label)).Rotate(-90 * (1 - parts.Progress()))
			if !hovered {
				chevron.Opacity(0)
			}
		})
		parts.Panel(func() { ui.Column(c).Gap(2).Children(children) })
	})
}

// SidebarRowLook applies the session row geometry and the theme's hover and
// selection colors to a native button (or an inline editor).
func SidebarRowLook(c *ui.Context, row ui.Element, selected, active, editing bool, inset float32) ui.Color {
	p := theme.Of(c)
	hovered := row.Hovered()
	row.Height(28).PaddingStart(inset).PaddingEnd(8).Gap(8).Radius(p.Radius).Background(p.SidebarItem(selected, hovered))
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
	inset := float32(8)
	if nested {
		inset = 30
	}
	row := ui.ButtonBase(c.Key(key)).Label(title)
	color := SidebarRowLook(c, row, selected, false, false, inset)
	row.TextColor(color).Children(func() { Level(c, ui.Text(c, title).FontSize(14).SingleLine().Grow(1).Shrink(1), 14, title) }).OnClick(activate)
}
