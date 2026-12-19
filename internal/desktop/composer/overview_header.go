//go:build !mygo1

package composer

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// OverviewInset aligns the header, group rules and fixed footer in both panels.
const OverviewInset = 21

func compactOverview(c *ui.Context) bool {
	_, height := c.Size()
	return height < 930
}

// OverviewSection keeps host and contributed sections on the same grid.
func OverviewSection(c *ui.Context, group kit.SidebarGroup, rows func()) {
	overviewSection(c, group, false, nil, rows)
}

// OverviewExtraSection groups adjacent secondary actions under one shared rule.
func OverviewExtraSection(c *ui.Context, group kit.SidebarGroup, rows func()) {
	overviewSection(c, group, true, nil, rows)
}

func overviewSection(c *ui.Context, group kit.SidebarGroup, extra bool, badge func(ui.Element), rows func()) {
	pal := theme.Of(c)
	box := ui.Column(c.Key(group.Key)).FillWidth().MinWidth(0).Gap(9)
	compact := compactOverview(c)
	if extra {
		box.PaddingY(7)
		if compact {
			box.PaddingY(5)
		}
	} else {
		box.BorderWidth(1, 0, 0, 0).BorderColor(pal.Separator()).Padding(17, 0, 19, 0)
		if compact {
			box.Padding(13, 0, 14, 0)
		}
	}
	open := group.Open
	if open == nil {
		open = ui.Local(box, "open", func() bool { return true })
	}
	if state := *overviewScope(c); state != nil {
		if state.foldCommand != nil {
			*open = *state.foldCommand
		}
		state.hasGroups = true
		state.anyOpen = state.anyOpen || *open
	}
	box.Children(func() {
		ui.Row(c.Key("heading")).FillWidth().MinHeight(30).AlignItems(ui.Center).Children(func() {
			label := group.Title
			if group.Count > 0 {
				label += " " + strconv.Itoa(group.Count)
			}
			button := ui.ButtonBase(c.Key("title")).Role(ui.RoleDisclosure).Label(label).Expanded(*open).Grow(1).Shrink(1).MinWidth(0).Height(30).
				Gap(9).Justify(ui.Start).AlignItems(ui.Center).Cursor(ui.CursorPointer)
			button.TextColor(pal.Foreground.Mix(pal.MutedForeground, 0.22))
			if button.Hovered() || button.FocusVisible() {
				button.TextColor(pal.Foreground)
			}
			button.OnClick(func() { *open = !*open }).Children(func() {
				ui.Box(c.Key("arrow")).Size(14, 14).Shrink(0).TextColor(pal.MutedForeground).Children(func() { kit.InspectorChevron(c, *open) })
				ui.Text(c, group.Title).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
				if group.Count > 0 {
					kit.Tag(c.Key("count"), strconv.Itoa(group.Count)).Padding(1, 6).Radius(5).Background(pal.Muted).TextColor(pal.MutedForeground).Shrink(0)
				}
				if badge != nil {
					badge(button)
				}
			})
			if group.Actions != nil {
				group.Actions(pal.MutedForeground)
			}
		})
		if *open {
			ui.Column(c.Key("rows")).FillWidth().MinWidth(0).Gap(2).Children(rows)
		}
	})
}

// OverviewKind selects the identity shown in a context panel.
type OverviewKind uint8

const (
	OverviewProject OverviewKind = iota
	OverviewBot
	OverviewGroup
)

// OverviewHeader keeps the identity and its actions together. Contacts show a
// kind caption above the name, projects show the session title below the name.
func OverviewHeader(c *ui.Context, title, description string, kind OverviewKind, avatar, meta, actions func()) {
	pal := theme.Of(c)
	header := ui.Column(c.Key("identity")).FillWidth().MinWidth(0).Padding(23, 0, 21, 0).Gap(17)
	if compactOverview(c) {
		header.PaddingY(17).Gap(12)
	}
	header.Children(func() {
		ui.Row(c.Key("title")).FillWidth().MinWidth(0).Gap(14).AlignItems(ui.Center).Children(func() {
			if avatar != nil {
				avatar()
			}
			ui.Column(c.Key("labels")).Grow(1).Basis(0).Shrink(1).MinWidth(0).Gap(3).Children(func() {
				if kind != OverviewProject {
					key := "chat_assets_bot"
					if kind == OverviewGroup {
						key = "chat_assets_group"
					}
					ui.Text(c.Key("context"), i18n.T(c, key)).FontSize(kit.RowFont).SingleLine().Ellipsis("…").TextColor(pal.MutedForeground)
				}
				name := ui.Text(c.Key("name"), title).FontSize(18).LineHeight(1.45).SingleLine().Ellipsis("…").TextColor(pal.Foreground)
				if kind == OverviewProject {
					kit.Tooltip(c, name, title)
					if description != "" && description != title {
						desc := ui.Text(c.Key("description"), description).FontSize(kit.RowFont).LineHeight(1.55).MaxLines(2).Ellipsis("…").TextColor(pal.MutedForeground)
						kit.Tooltip(c, desc, description)
					}
				} else {
					kit.Tooltip(c, name, description)
				}
			})
			if actions != nil {
				actions()
			}
		})
		if meta != nil {
			meta()
		}
	})
}
