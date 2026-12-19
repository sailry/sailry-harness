//go:build !mygo1

package composer

import (
	"strings"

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
	title, description := o.sessionName, ""
	pr := o.project
	if pr != nil && pr.Name != "" {
		title, description = pr.Name, o.sessionName
		if suffix, ok := strings.CutPrefix(description, title); ok {
			suffix = strings.TrimSpace(suffix)
			if strings.HasPrefix(suffix, ":") || strings.HasPrefix(suffix, "\uFF1A") {
				description = strings.TrimSpace(strings.TrimLeft(suffix, ":\uFF1A"))
			}
		}
	}
	OverviewHeader(c, title, description, OverviewProject, func() {
		if pr == nil {
			ui.Icon(c, icons.MessagesSquare).FontSize(40).Shrink(0).TextColor(theme.Of(c).MutedForeground)
		} else {
			kit.ProjectOverviewGlyph(c, pr.Icon, pr.Color)
		}
	}, func() {
		p := theme.Of(c)
		ui.Row(c.Key("meta")).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).TextColor(p.MutedForeground).Children(func() {
			ui.Icon(c, icons.Cpu).FontSize(15).Shrink(0)
			model := o.model
			if model == "" {
				model = i18n.T(c, "composer_no_model")
			}
			label := ui.Text(c, model).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
			kit.Tooltip(c, label, model)
			if o.permission != "" {
				ui.Box(c).Width(1).Height(13).MarginX(6).Shrink(0).Background(p.Border)
				ui.Icon(c, icons.Shield).FontSize(15).Shrink(0)
				permission := ui.Text(c, o.permission).FontSize(kit.RowFont).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
				kit.Tooltip(c, permission, o.permission)
			}
		})
	}, nil)
}
