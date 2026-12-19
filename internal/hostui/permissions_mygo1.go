//go:build mygo1

package hostui

import (
	"github.com/egoist/mygo/plugins/permissionflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
)

func (pc *PermissionController) view() *ui.Content {
	return ui.View(func() { pc.mount(ui.Current()) })
}

func (pc *PermissionController) mount(c *ui.Context) {
	bindWindow(c, &pc.updates, pc.snapshot, RenderPermissionGuide)
}

// RenderPermissionGuide mounts the live permission guide in the current window.
func RenderPermissionGuide(c *ui.Context, model *ui.Store[PermissionGuideModel]) {
	hostWindow(c, func(v hostView) {
		app := model.Select(func(m *PermissionGuideModel) string {
			if m.AppName == "" {
				return "Sailry Host"
			}
			return m.AppName
		})
		done := model.Select((*PermissionGuideModel).AllGranted)
		ui.ScrollView().Key("perm-scroll").Style(s.Grow(1), s.Width(s.Fill), s.Padding(18, 24)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				v.permissionHero(model, app, done)
				v.permissionSteps(app)
				ui.Column().Key("perm-cards").Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
					items := model.Field(func(m *PermissionGuideModel) *[]PermissionItem { return &m.Items })
					ui.ForStore(items, func(item PermissionItem) permissionflow.Permission { return item.Permission }, func(item *ui.Store[PermissionItem]) {
						v.permissionCard(item, model)
					})
				})
				ui.Show(func() bool { return !done.Get() }, func() {
					ui.Row().Key("finder-helper").Style(v.card(), s.Padding(12, 16), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(14)).Children(func() {
						ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Align(s.Center), s.Gap(10)).Children(func() {
							ui.Icon(icons.FolderOpen).Style(s.Size(20), s.NoShrink(true), s.TextColor(v.primary))
							ui.Text(func() string { return Text(c, "hostui_perm_finder_hint", "app", app.Get()) }).Style(s.TextColor(v.muted), s.MaxLines(2))
						})
						v.button("reveal-finder", false, func() *ui.SVG { return icons.FolderOpen }, v.text("hostui_perm_reveal_finder"), nil, func() {
							if fn := model.Peek().OnRevealApp; fn != nil {
								fn()
							}
						})
					})
				})
			})
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.NoShrink(true), s.Background(v.border))
		ui.Row().Key("perm-footer").Style(s.Width(s.Fill), s.Padding(12, 24), s.Background(v.surface), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
			v.button("recheck", false, func() *ui.SVG { return icons.Reload }, v.text("hostui_perm_recheck"), func() bool { return model.Get().Checking }, func() {
				if fn := model.Peek().OnRecheck; fn != nil {
					fn()
				}
			})
			closeGuide := func() {
				if fn := model.Peek().OnClose; fn != nil {
					fn()
				}
			}
			ui.Show(done, func() {
				v.button("finish", true, func() *ui.SVG { return icons.Check }, v.text("hostui_perm_finish"), nil, closeGuide)
			}, func() { v.button("later", false, nil, v.text("hostui_perm_later"), nil, closeGuide) })
		})
	})
}

func (v hostView) permissionHero(model *ui.Store[PermissionGuideModel], app *ui.Memo[string], done *ui.Memo[bool]) {
	accent := func() s.Color {
		if done.Get() {
			return v.success()
		}
		return v.primary()
	}
	ready := model.Select(func(m *PermissionGuideModel) int { n, _ := m.Counts(); return n })
	total := model.Select(func(m *PermissionGuideModel) int { return len(m.Items) })
	ui.Row().Key("perm-hero").Style(v.card(), s.Padding(16, 20), s.BorderColor(tint(accent, .38)), s.Align(s.Center), s.Gap(16)).Children(func() {
		ui.Image(func() ui.ImageSource {
			graphic := permHeroPendingSVG
			if done.Get() {
				graphic = permHeroReadySVG
			}
			return graphic.WithDark(v.palette().Dark)
		}).Style(s.Size(68), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
				ui.Text(func() string {
					if done.Get() {
						return Text(v.Context, "hostui_perm_hero_done_title")
					}
					return Text(v.Context, "hostui_perm_hero_title")
				}).Style(s.FontSize(22))
				ui.Row().Key("progress-pill").Style(s.NoShrink(true), s.Padding(5, 12), s.Radius(999), s.Background(tint(accent, .14)), s.BorderWidth(1), s.BorderColor(tint(accent, .35)), s.Align(s.Center), s.Gap(6), s.TextColor(accent)).Children(func() {
					ui.Icon(func() *ui.SVG {
						if done.Get() {
							return icons.CircleCheck
						}
						return icons.Shield
					}).Style(s.Size(16))
					ui.Text(func() string {
						return Text(v.Context, "hostui_perm_progress", "ready", ready.Get(), "total", total.Get())
					}).Style(s.FontFeatures("tnum"), s.SingleLine(true))
				})
			})
			ui.Text(func() string {
				key := "hostui_perm_hero_subtitle"
				if done.Get() {
					key = "hostui_perm_hero_done_subtitle"
				}
				return Text(v.Context, key, "app", app.Get())
			}).Style(s.TextColor(v.muted), s.MaxLines(2))
			ui.DynamicOn(total.Get, func(n int) {
				if n == 0 {
					return
				}
				ui.Row().Key("progress-segments").Style(s.Width(s.Fill), s.Gap(6), s.PaddingTop(2)).Children(func() {
					for i := range n {
						ui.Box().Key(i).Style(s.Grow(1), s.Height(6), s.Radius(999), s.Background(chooseColor(func() bool { return i < ready.Get() }, v.success, v.border)))
					}
				})
			})
		})
	})
}

func (v hostView) permissionSteps(app *ui.Memo[string]) {
	steps := []struct {
		key         string
		graphic     *ui.SVG
		title, desc func() string
	}{
		{"step-1", permStepClickSVG, v.text("hostui_perm_step1_title"), v.text("hostui_perm_step1_desc")},
		{"step-2", permStepToggleSVG, v.text("hostui_perm_step2_title"), func() string { return Text(v.Context, "hostui_perm_step2_desc", "app", app.Get()) }},
		{"step-3", permStepLiveSVG, v.text("hostui_perm_step3_title"), v.text("hostui_perm_step3_desc")},
	}
	ui.Row().Key("perm-steps").Style(v.card(), s.Padding(10, 14), s.Background(func() s.Color { return v.palette().Muted.Alpha(.55) }), s.Align(s.Center), s.Gap(10)).Children(func() {
		for i, step := range steps {
			if i > 0 {
				ui.Icon(icons.ArrowRight).Key("arrow-"+step.key).Style(s.Size(16), s.TextColor(v.muted), s.NoShrink(true))
			}
			ui.Row().Key(step.key).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(10), s.Align(s.Center)).Children(func() {
				v.graphic(step.graphic, 40)
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(step.title).Style(s.FontSize(16), s.SingleLine(true))
					ui.Text(step.desc).Style(s.TextColor(v.muted), s.MaxLines(2))
				})
			})
		}
	})
}

func (v hostView) permissionCard(item *ui.Store[PermissionItem], model *ui.Store[PermissionGuideModel]) {
	perm := item.Peek().Permission
	granted := item.Select(func(i *PermissionItem) bool { return i.Granted })
	border := func() s.Color {
		if granted.Get() {
			return v.success().Alpha(.45)
		}
		return v.border()
	}
	ui.Row().Key(string(perm)).Style(v.card(), s.Padding(12, 16), s.BorderColor(border), s.Align(s.Center), s.Gap(14)).Children(func() {
		ui.Box().Key("tile").Style(s.Size(48), s.NoShrink(true), s.Radius(v.largeRadius), s.BorderWidth(1), s.BorderColor(border), s.Align(s.Center), s.Justify(s.Center), s.Background(chooseColor(granted.Get, tint(v.success, .12), func() s.Color { return v.palette().Muted }))).Children(func() {
			ui.DynamicOn(func() *ui.SVG { return item.Get().Graphic }, func(svg *ui.SVG) {
				if svg != nil {
					v.graphic(svg, 32)
				} else {
					ui.Icon(icons.Shield).Style(s.Size(24), s.TextColor(v.primary))
				}
			})
		})
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text(func() string { return Text(v.Context, item.Get().TitleKey) }).Style(s.FontSize(16), s.TextColor(func() s.Color { return v.palette().SurfaceForeground }), s.SingleLine(true))
				ui.Show(granted, func() { v.statusBadge(v.success, icons.CircleCheck, "hostui_perm_badge_granted") }, func() { v.statusBadge(v.warning, icons.CircleDot, "hostui_perm_badge_pending") })
			})
			ui.Text(func() string { return Text(v.Context, item.Get().DescKey) }).Style(s.TextColor(v.muted), s.MaxLines(2))
		})
		ui.Show(granted, func() {
			ui.Row().Key("granted-btn").Style(s.NoShrink(true), s.Height(38), s.PaddingX(14), s.Radius(v.radius), s.Background(tint(v.success, .12)), s.BorderWidth(1), s.BorderColor(tint(v.success, .35)), s.Align(s.Center), s.Gap(6), s.TextColor(v.success)).Children(func() {
				ui.Icon(icons.Check).Style(s.Size(16))
				ui.Text(v.text("hostui_perm_action_granted")).Style(s.FontSize(16), s.SingleLine(true))
			})
		}, func() {
			v.button("auth-"+string(perm), true, func() *ui.SVG { return icons.ExternalLink }, v.text("hostui_perm_action_authorize"), func() bool { return item.Get().Busy }, func() {
				if fn := model.Peek().OnAuthorize; fn != nil {
					fn(perm)
				}
			})
		})
	})
}

func (v hostView) statusBadge(color func() s.Color, icon *ui.SVG, key string) {
	ui.Row().Key("badge").Style(s.NoShrink(true), s.Padding(3, 10), s.Radius(999), s.Background(tint(color, .14)), s.BorderWidth(1), s.BorderColor(tint(color, .35)), s.Align(s.Center), s.Gap(5), s.TextColor(color)).Children(func() {
		ui.Icon(icon).Style(s.Size(14))
		ui.Text(v.text(key)).Style(s.SingleLine(true))
	})
}
