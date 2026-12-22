package composer

import (
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// OverviewInset aligns the header, group rules and fixed footer in both panels.
const OverviewInset = 21

func compactOverview(c *ui.Context) func() bool {
	size := c.Size()
	return func() bool { return size.Get().Height < 930 }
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
	bindOverviewSection(c, group, extra, func() string { return group.Title }, func() int { return group.Count }, badge, rows)
}

// OverviewSectionBinding keeps the disclosure and rows mounted while a
// contributed section updates its title or count.
func OverviewSectionBinding(c *ui.Context, group kit.SidebarGroup, extra bool, title func() string, count func() int, rows func()) {
	bindOverviewSection(c, group, extra, title, count, nil, rows)
}

func bindOverviewSection(c *ui.Context, group kit.SidebarGroup, extra bool, title func() string, count func() int, badge func(ui.Element), rows func()) {
	if group.Open == nil {
		group.Open = ui.NewSignal(true)
	}
	if scope := overviewScopes[c]; scope != nil {
		scope.owner.registerGroup(group.Open, func() bool { return true })
	}
	drawOverviewSection(c, group, extra, title, count, badge, rows)
}

func drawOverviewSection(c *ui.Context, group kit.SidebarGroup, extra bool, title func() string, count func() int, badge func(ui.Element), rows func()) {
	pal := theme.Of(c)
	box := ui.Column().Key(group.Key).Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(9))
	compact := compactOverview(c)
	if extra {
		box.Style(style.PaddingY(7), style.When(compact, style.PaddingY(5)))
	} else {
		box.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(pal.Separator()), style.Padding(17, 0, 19, 0), style.When(compact, style.Padding(13, 0, 14, 0)))
	}
	open := group.Open
	box.Children(func() {
		ui.Row().Key("heading").Style(style.Width(style.Fill), style.MinHeight(30), style.Align(style.Center)).Children(func() {
			label := func() string {
				if n := count(); n > 0 {
					return title() + " " + strconv.Itoa(n)
				}
				return title()
			}
			button := ui.ButtonBase().Key("title").Role(ui.RoleDisclosure).Label(label).Expanded(open).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(30), style.Gap(9), style.Justify(style.Start), style.Align(style.Center), style.Cursor(style.CursorPointer))
			button.Style(style.TextColor(pal.Foreground.Mix(pal.MutedForeground, 0.22)))
			button.Style(style.Hover(style.TextColor(pal.Foreground)), style.FocusVisible(style.TextColor(pal.Foreground)))
			button.OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
				ui.Box().Key("arrow").Style(style.Size(14), style.Shrink(0), style.TextColor(pal.MutedForeground)).Children(func() { kit.InspectorChevron(c, open) })
				ui.Text(title).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
				ui.Dynamic(func() {
					if n := count(); n > 0 {
						kit.Tag(c, strconv.Itoa(n)).Style(style.Padding(1, 6), style.Radius(5), style.Background(pal.Muted), style.TextColor(pal.MutedForeground), style.Shrink(0))
					}
				})
				if badge != nil {
					badge(button)
				}
			})
			if group.Actions != nil {
				ui.Dynamic(func() { group.Actions(pal.MutedForeground) })
			}
		})
		ui.Show(open, func() {
			ui.Column().Key("rows").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(2)).Children(rows)
		})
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
	header := ui.Column().Key("identity").Style(style.Width(style.Fill), style.MinWidth(0), style.Padding(23, 0, 21, 0), style.Gap(17))
	header.Style(style.When(compactOverview(c), style.PaddingY(17), style.Gap(12)))
	header.Children(func() {
		ui.Row().Key("title").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(14), style.Align(style.Center)).Children(func() {
			if avatar != nil {
				avatar()
			}
			ui.Column().Key("labels").Style(style.Grow(1), style.Basis(0), style.Shrink(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				if kind != OverviewProject {
					key := "chat_assets_bot"
					if kind == OverviewGroup {
						key = "chat_assets_group"
					}
					ui.Text(i18n.T(c, key)).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(pal.MutedForeground))
				}
				name := ui.Text(title).Style(style.FontSize(18), style.LineHeight(1.45), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(pal.Foreground))
				if kind == OverviewProject {
					kit.Tooltip(c, name, title)
					if description != "" && description != title {
						desc := ui.Text(description).Style(style.FontSize(kit.RowFont), style.LineHeight(1.55), style.MaxLines(2), style.Ellipsis("…"), style.TextColor(pal.MutedForeground))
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
