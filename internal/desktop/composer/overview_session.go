package composer

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// BindSession projects the current composer's resolved choices into its panel.
// A missing model must not inherit the first entry of an unrelated catalog.
func (o *Overview) BindSession(c *ui.Context, s *State, ctx *Context, title string) {
	o.sessionName, o.model, o.project, o.permission = title, "", s.project(ctx), ""
	if m := s.Chosen(ctx.Models); m.ID != "" && m.ID == s.Model {
		o.model = m.Name
	}
	if o.model == "" && o.Usage != nil {
		o.model = o.Usage.Model
	}
	if !ctx.Readonly && !ctx.HideDevelopment && !ctx.modeHidden() {
		o.permission = i18n.T(c, Permissions[s.effectivePermission()].label)
	}
}

func (o *Overview) sessionInfo(c *ui.Context) {
	p := theme.Of(c)
	pr := o.project
	ui.Row(c.Key("session")).FillWidth().MinWidth(0).PaddingX(6).Gap(kit.RowIconGap).AlignItems(ui.Center).Children(func() {
		if pr != nil {
			kit.ProjectGlyph(c, pr.Icon, pr.Color, 32)
		} else {
			ui.Icon(c, icons.MessagesSquare).FontSize(kit.RowIcon).Shrink(0).TextColor(p.MutedForeground)
		}
		ui.Column(c.Key("details")).Grow(1).Basis(0).MinWidth(0).Gap(kit.TitleGap).Children(func() {
			t := ui.Text(c, o.sessionName).FillWidth().FontSize(15).TextColor(p.Foreground).SingleLine().Ellipsis("…")
			kit.Tooltip(c, t, o.sessionName)
			if pr == nil || pr.Name == "" {
				return
			}
			ui.Row(c.Key("metadata")).FillWidth().MinWidth(0).Gap(5).AlignItems(ui.Center).TextColor(p.MutedForeground).Children(func() {
				project := ui.Text(c, pr.Name).Shrink(1).MinWidth(0).SingleLine().Ellipsis("…").FontSize(kit.RowFont)
				kit.Tooltip(c, project, pr.Name)
				ui.Icon(c, icons.MessagesSquare).FontSize(kit.IconFont).MarginStart(8).Shrink(0)
				ui.Text(c, i18n.T(c, "chat_assets_project")).Shrink(0).SingleLine().FontSize(kit.RowFont)
			})
		})
	})
	kit.InspectorDivider(c, "current")
	kit.InspectorRows(c, "current").Children(func() {
		kit.InspectorHeading(c).Children(func() {
			ui.Text(c, i18n.T(c, "chat_assets_current")).FontSize(kit.RowFont).TextColor(p.Foreground)
		})
		kit.InspectorValue(c, icons.Cpu, "meter_model", o.model, i18n.T(c, "composer_no_model"))
		kit.InspectorValue(c, icons.Shield, "settings_permissions", o.permission)
	})
}
