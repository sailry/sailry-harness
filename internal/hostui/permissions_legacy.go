//go:build !mygo1

package hostui

import (
	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (pc *PermissionController) view() *ui.Content {
	return ui.View(pc.mount)
}

func (pc *PermissionController) mount(c *ui.Context) {
	snapshot := pc.snapshot()
	RenderPermissionGuide(c, &snapshot)
}

// RenderPermissionGuide draws the Permission Guide Window using >=14px typography,
// multi-tone vector illustrations, solid borders, and semantic theme tokens.
func RenderPermissionGuide(c *ui.Context, m *PermissionGuideModel) {
	theme.Apply(c, theme.BuiltinID, theme.System)
	BindLocale(c)
	p := theme.Of(c)

	appName := m.AppName
	if appName == "" {
		appName = "Sailry Host"
	}
	ready, total := m.Counts()
	allDone := m.AllGranted()

	ui.Column(c).Fill().Background(p.Background).TextColor(p.Foreground).Children(func() {
		ui.Scroll(c.Key("perm-scroll")).Grow(1).FillWidth().Padding(18, 24).Children(func() {
			ui.Column(c).FillWidth().Gap(12).Children(func() {
				renderPermissionHero(c, p, appName, ready, total, allDone)
				renderPermissionStepsBanner(c, p, appName)
				ui.Column(c.Key("perm-cards")).FillWidth().Gap(10).Children(func() {
					for i := range m.Items {
						renderPermissionCard(c, p, &m.Items[i], m.OnAuthorize)
					}
				})
				if !allDone {
					renderFinderHelperCard(c, p, appName, m.OnRevealApp)
				}
			})
		})

		// Solid bottom action bar.
		ui.Box(c).FillWidth().Height(1).Background(p.Border).Shrink(0)
		ui.Row(c.Key("perm-footer")).FillWidth().Padding(12, 24).
			Background(p.Surface).
			AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Children(func() {
			hostSecondaryButton(c, "recheck", icons.Reload, Text(c, "hostui_perm_recheck"), m.Checking, func() {
				if m.OnRecheck != nil {
					m.OnRecheck()
				}
			})

			closeLabel := Text(c, "hostui_perm_later")
			if allDone {
				closeLabel = Text(c, "hostui_perm_finish")
			}
			if allDone {
				hostPrimaryButton(c, "finish", icons.Check, closeLabel, false, func() {
					if m.OnClose != nil {
						m.OnClose()
					}
				})
			} else {
				hostSecondaryButton(c, "later", nil, closeLabel, false, func() {
					if m.OnClose != nil {
						m.OnClose()
					}
				})
			}
		})
		kit.ToastHost(c)
	})
}

func renderPermissionHero(c *ui.Context, p *theme.Palette, appName string, ready, total int, allDone bool) {
	accent := p.Primary
	heroGraphic := permHeroPendingSVG
	titleKey := "hostui_perm_hero_title"
	subKey := "hostui_perm_hero_subtitle"
	if allDone {
		accent = p.Success
		heroGraphic = permHeroReadySVG
		titleKey = "hostui_perm_hero_done_title"
		subKey = "hostui_perm_hero_done_subtitle"
	}

	ui.Row(c.Key("perm-hero")).FillWidth().Padding(16, 20).Radius(p.RadiusLg).
		Background(p.Surface).Border(1, accent.Alpha(0.38)).
		AlignItems(ui.Center).Gap(16).Children(func() {
		ui.Box(c).Size(68, 68).Shrink(0).Center().Children(func() {
			ui.Image(c, heroGraphic.WithDark(p.Dark)).Size(68, 68)
		})

		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(8).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Children(func() {
				ui.Text(c, Text(c, titleKey)).FontSize(22).FontWeight(600).TextColor(p.Foreground)
				// Progress pill (>=14px).
				pillBg := accent.Alpha(0.14)
				ui.Row(c.Key("progress-pill")).Shrink(0).Padding(5, 12).Radius(999).
					Background(pillBg).Border(1, accent.Alpha(0.35)).
					AlignItems(ui.Center).Gap(6).Children(func() {
					icon := icons.Shield
					if allDone {
						icon = icons.CircleCheck
					}
					ui.Icon(c, icon).FontSize(16).TextColor(accent)
					ui.Text(c, Text(c, "hostui_perm_progress", "ready", ready, "total", total)).
						FontSize(14).FontWeight(600).FontFeatures("tnum").TextColor(accent).SingleLine()
				})
			})

			ui.Text(c, Text(c, subKey, "app", appName)).
				FontSize(14).TextColor(p.MutedForeground).MaxLines(2)

			// Solid segmented progress bar.
			if total > 0 {
				ui.Row(c.Key("progress-segments")).FillWidth().Gap(6).Padding(2, 0, 0, 0).Children(func() {
					for idx := range total {
						segColor := p.Border
						if idx < ready {
							segColor = p.Success
						}
						ui.Box(c.Key(idx)).Grow(1).Height(6).Radius(999).Background(segColor)
					}
				})
			}
		})
	})
}

func renderPermissionStepsBanner(c *ui.Context, p *theme.Palette, appName string) {
	steps := []struct {
		key     string
		graphic *ui.SVG
		title   string
		desc    string
	}{
		{"step-1", permStepClickSVG, Text(c, "hostui_perm_step1_title"), Text(c, "hostui_perm_step1_desc")},
		{"step-2", permStepToggleSVG, Text(c, "hostui_perm_step2_title"), Text(c, "hostui_perm_step2_desc", "app", appName)},
		{"step-3", permStepLiveSVG, Text(c, "hostui_perm_step3_title"), Text(c, "hostui_perm_step3_desc")},
	}

	ui.Row(c.Key("perm-steps")).FillWidth().Padding(10, 14).Radius(p.RadiusLg).
		Background(p.Muted.Alpha(0.55)).Border(1, p.Border).
		AlignItems(ui.Center).Gap(10).Children(func() {
		for i, step := range steps {
			if i > 0 {
				ui.Icon(c.Key("arrow-"+step.key), icons.ArrowRight).FontSize(16).TextColor(p.MutedForeground).Shrink(0)
			}
			ui.Row(c.Key(step.key)).Grow(1).Basis(0).MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(40, 40).Shrink(0).Center().Children(func() {
					ui.Image(c, step.graphic.WithDark(p.Dark)).Size(40, 40)
				})
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, step.title).FontSize(16).FontWeight(600).TextColor(p.Foreground).SingleLine()
					ui.Text(c, step.desc).FontSize(14).TextColor(p.MutedForeground).MaxLines(2)
				})
			})
		}
	})
}

func renderPermissionCard(c *ui.Context, p *theme.Palette, item *PermissionItem, onAuthorize func(permissionflow.Permission)) {
	borderColor := p.Border
	tileBg := p.Muted
	if item.Granted {
		borderColor = p.Success.Alpha(0.45)
		tileBg = p.Success.Alpha(0.12)
	}

	ui.Row(c.Key(string(item.Permission))).FillWidth().Padding(12, 16).Radius(p.RadiusLg).
		Background(p.Surface).Border(1, borderColor).
		AlignItems(ui.Center).Gap(14).Children(func() {
		// Graphic emblem tile.
		ui.Box(c.Key("tile")).Size(48, 48).Shrink(0).Radius(p.RadiusLg).
			Background(tileBg).Border(1, borderColor).Center().Children(func() {
			if item.Graphic != nil {
				ui.Image(c, item.Graphic.WithDark(p.Dark)).Size(32, 32)
			} else {
				ui.Icon(c, icons.Shield).FontSize(24).TextColor(p.Primary)
			}
		})

		// Title + live status badge + 14px explanation.
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(6).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, Text(c, item.TitleKey)).FontSize(16).FontWeight(600).TextColor(p.SurfaceForeground).SingleLine()
				renderPermissionStatusPill(c, p, item.Granted)
			})
			ui.Text(c, Text(c, item.DescKey)).FontSize(14).TextColor(p.MutedForeground).MaxLines(2)
		})

		// Action button (>=16px text).
		perm := item.Permission
		if item.Granted {
			ui.Row(c.Key("granted-btn")).Shrink(0).Height(38).PaddingX(14).Radius(p.Radius).
				Background(p.Success.Alpha(0.12)).Border(1, p.Success.Alpha(0.35)).
				AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Icon(c, icons.Check).FontSize(16).TextColor(p.Success)
				ui.Text(c, Text(c, "hostui_perm_action_granted")).FontSize(16).FontWeight(500).TextColor(p.Success).SingleLine()
			})
		} else {
			hostPrimaryButton(c, "auth-"+string(perm), icons.ExternalLink, Text(c, "hostui_perm_action_authorize"), item.Busy, func() {
				if onAuthorize != nil {
					onAuthorize(perm)
				}
			})
		}
	})
}

func renderPermissionStatusPill(c *ui.Context, p *theme.Palette, granted bool) {
	color := p.Warning
	icon := icons.CircleDot
	label := Text(c, "hostui_perm_badge_pending")
	if granted {
		color = p.Success
		icon = icons.CircleCheck
		label = Text(c, "hostui_perm_badge_granted")
	}
	ui.Row(c.Key("badge")).Shrink(0).Padding(3, 10).Radius(999).
		Background(color.Alpha(0.14)).Border(1, color.Alpha(0.35)).
		AlignItems(ui.Center).Gap(5).Children(func() {
		ui.Icon(c, icon).FontSize(14).TextColor(color)
		ui.Text(c, label).FontSize(14).FontWeight(500).TextColor(color).SingleLine()
	})
}

func renderFinderHelperCard(c *ui.Context, p *theme.Palette, appName string, onReveal func()) {
	ui.Row(c.Key("finder-helper")).FillWidth().Padding(12, 16).Radius(p.RadiusLg).
		Background(p.Surface).Border(1, p.Border).
		AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(14).Children(func() {
		ui.Row(c).Grow(1).Shrink(1).MinWidth(0).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Icon(c, icons.FolderOpen).FontSize(20).TextColor(p.Primary).Shrink(0)
			ui.Text(c, Text(c, "hostui_perm_finder_hint", "app", appName)).
				FontSize(14).TextColor(p.MutedForeground).MaxLines(2)
		})
		hostSecondaryButton(c, "reveal-finder", icons.FolderOpen, Text(c, "hostui_perm_reveal_finder"), false, func() {
			if onReveal != nil {
				onReveal()
			}
		})
	})
}

func hostPrimaryButton(c *ui.Context, key string, icon *ui.SVG, label string, disabled bool, onClick func()) ui.Element {
	p := theme.Of(c)
	b := ui.ButtonBase(c.Key(key)).Label(label).Disabled(disabled).DimDisabled(false).
		Shrink(0).Height(38).PaddingX(16).Radius(p.Radius).
		Center().Gap(8).Background(p.ButtonPrimary).TextColor(p.OnPrimary).Cursor(ui.CursorPointer)
	switch {
	case disabled && !p.Dark:
		b.Background(p.Active).TextColor(p.MutedForeground.Alpha(0.6)).Cursor(ui.CursorDefault)
	case disabled:
		b.Background(p.ButtonPrimary.Alpha(0.2)).TextColor(p.MutedForeground.Alpha(0.6)).Cursor(ui.CursorDefault)
	case b.Pressed():
		b.Background(p.ButtonPrimaryActive)
	case b.Hovered():
		b.Background(p.ButtonPrimaryHi)
	}
	if !disabled && onClick != nil {
		b.OnClick(onClick)
	}
	return b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).FontSize(16).PassThrough()
		}
		ui.Text(c, label).FontSize(16).FontWeight(500).SingleLine()
	})
}

func hostSecondaryButton(c *ui.Context, key string, icon *ui.SVG, label string, disabled bool, onClick func()) ui.Element {
	p := theme.Of(c)
	b := ui.ButtonBase(c.Key(key)).Label(label).Disabled(disabled).
		Shrink(0).Height(38).PaddingX(14).Radius(p.Radius).
		Center().Gap(8).Border(1, p.Border).
		Background(p.ButtonSecondary).TextColor(p.ButtonSecondaryForeground).Cursor(ui.CursorPointer)
	switch {
	case disabled:
		b.Cursor(ui.CursorDefault)
	case b.Pressed():
		b.Background(p.ButtonSecondaryActive)
	case b.Hovered():
		b.Background(p.ButtonSecondaryHover)
	}
	if !disabled && onClick != nil {
		b.OnClick(onClick)
	}
	return b.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).FontSize(16).PassThrough()
		}
		ui.Text(c, label).FontSize(16).FontWeight(500).SingleLine()
	})
}
