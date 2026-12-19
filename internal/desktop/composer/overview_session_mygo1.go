//go:build mygo1

package composer

import (
	"strings"

	"github.com/egoist/mygo/style"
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
			ui.Icon(icons.MessagesSquare).Style(style.FontSize(40), style.Shrink(0), style.TextColor(theme.Of(c).MutedForeground))
		} else {
			kit.ProjectOverviewGlyph(c, pr.Icon, pr.Color)
		}
	}, func() {
		p := theme.Of(c)
		ui.Row().Key("meta").Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8), style.Align(style.Center), style.TextColor(p.MutedForeground)).Children(func() {
			ui.Icon(icons.Cpu).Style(style.FontSize(15), style.Shrink(0))
			model := o.model
			if model == "" {
				model = i18n.T(c, "composer_no_model")
			}
			label := ui.Text(model).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
			kit.Tooltip(c, label, model)
			if o.permission != "" {
				ui.Box().Style(style.Width(1), style.Height(13), style.MarginX(6), style.Shrink(0), style.Background(p.Border))
				ui.Icon(icons.Shield).Style(style.FontSize(15), style.Shrink(0))
				permission := ui.Text(o.permission).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(1), style.MinWidth(0))
				kit.Tooltip(c, permission, o.permission)
			}
		})
	}, nil)
}
