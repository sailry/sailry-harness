//go:build !mygo1

package hostui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (sc *ShareController) view() *ui.Content {
	return ui.View(sc.mount)
}

func (sc *ShareController) mount(c *ui.Context) {
	snapshot := sc.snapshot()
	RenderShareWindow(c, &snapshot)
}

// RenderShareWindow draws the Share Window using >=14px typography, solid borders,
// multi-tone vector illustrations, node selection cards, and 32px PIN digit tiles.
func RenderShareWindow(c *ui.Context, m *ShareWindowModel) {
	theme.Apply(c, theme.BuiltinID, theme.System)
	BindLocale(c)
	p := theme.Of(c)

	appName := m.AppName
	if appName == "" {
		appName = "Sailry Host"
	}

	ui.Column(c).Fill().Background(p.Background).TextColor(p.Foreground).Children(func() {
		ui.Scroll(c.Key("share-scroll")).Grow(1).FillWidth().Padding(24, 28).Children(func() {
			ui.Column(c).FillWidth().Gap(20).Children(func() {
				renderShareHero(c, p, appName)
				renderShareNodeSection(c, p, m)
				renderShareCodeSection(c, p, m)
			})
		})
		kit.ToastHost(c)
	})
}

func renderShareHero(c *ui.Context, p *theme.Palette, _ string) {
	ui.Column(c.Key("share-hero")).FillWidth().Padding(20, 22).Radius(p.RadiusLg).
		Background(p.Surface).Border(1, p.Border).Gap(16).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(18).Children(func() {
			ui.Box(c).Size(72, 72).Shrink(0).Center().Children(func() {
				ui.Image(c, shareHeroSVG.WithDark(p.Dark)).Size(72, 72)
			})
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(6).Children(func() {
				ui.Text(c, Text(c, "hostui_share_hero_title")).
					FontSize(22).FontWeight(600).TextColor(p.Foreground)
				ui.Text(c, Text(c, "hostui_share_hero_subtitle")).
					FontSize(14).TextColor(p.MutedForeground).MaxLines(2)
			})
		})

		// Graphic encrypted connection topology strip (>=14px).
		ui.Row(c.Key("topology-strip")).FillWidth().Padding(10, 14).Radius(p.Radius).
			Background(p.Muted.Alpha(0.6)).Border(1, p.Border).
			AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
			renderTopologyBadge(c, p, "topo-desktop", icons.Monitor, Text(c, "hostui_share_flow_desktop"), p.Primary)
			ui.Row(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Gap(6).Children(func() {
				ui.Box(c).Grow(1).Height(2).Background(p.Primary.Alpha(0.35))
				ui.Row(c).Shrink(0).Padding(3, 10).Radius(999).
					Background(p.Success.Alpha(0.14)).Border(1, p.Success.Alpha(0.35)).
					AlignItems(ui.Center).Gap(5).Children(func() {
					ui.Icon(c, icons.Shield).FontSize(14).TextColor(p.Success)
					ui.Text(c, Text(c, "hostui_share_flow_encrypted")).
						FontSize(14).FontWeight(500).TextColor(p.Success).SingleLine()
				})
				ui.Box(c).Grow(1).Height(2).Background(p.Success.Alpha(0.45))
			})
			renderTopologyBadge(c, p, "topo-host", icons.Cpu, Text(c, "hostui_share_flow_host"), p.Success)
		})
	})
}

func renderTopologyBadge(c *ui.Context, p *theme.Palette, key string, icon *ui.SVG, label string, accent ui.Color) {
	ui.Row(c.Key(key)).Shrink(0).Padding(5, 10).Radius(p.Radius).
		Background(p.Surface).Border(1, p.Border).
		AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Icon(c, icon).FontSize(16).TextColor(accent)
		ui.Text(c, label).FontSize(14).FontWeight(500).TextColor(p.Foreground).SingleLine()
	})
}

func renderShareNodeSection(c *ui.Context, p *theme.Palette, m *ShareWindowModel) {
	ui.Column(c.Key("node-section")).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Icon(c, icons.Network).FontSize(18).TextColor(p.Primary)
				ui.Text(c, Text(c, "hostui_share_node_title")).
					FontSize(16).FontWeight(600).TextColor(p.Foreground)
			})
			ui.Text(c, Text(c, "hostui_share_node_hint")).
				FontSize(14).TextColor(p.MutedForeground).SingleLine()
		})

		if m.LoopbackOnly {
			ui.Row(c.Key("loopback-notice")).FillWidth().Padding(14, 16).Radius(p.RadiusLg).
				Background(p.Surface).Border(1, p.Border).
				AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Icon(c, icons.Info).FontSize(18).TextColor(p.Warning).Shrink(0)
				ui.Text(c, Text(c, "hostui_share_loopback_notice")).
					FontSize(14).TextColor(p.MutedForeground).MaxLines(2)
			})
			return
		}

		ui.Grid(c.Key("node-grid")).Columns(2).Gap(10).FillWidth().Children(func() {
			for _, node := range m.Nodes {
				renderNodeOptionCard(c, p, node, node.ID == m.SelectedNodeID, m.NodeSwitching, m.OnSelectNode)
			}
		})

		if m.SelectedNodeID == "custom" {
			customBox := ui.Column(c.Key("custom-relay-box")).FillWidth().Padding(14, 16).Radius(p.RadiusLg).
				Background(p.Surface).Border(1, p.Border).Gap(10)
			customValue := ui.Local(customBox, "custom-relay-input", func() string { return m.CustomAddress })
			if *customValue != m.CustomAddress && !customBox.FocusWithin() {
				*customValue = m.CustomAddress
			}
			customBox.Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
					input := ui.TextInput(c.Key("custom-input"), customValue).
						Label(Text(c, "hostui_share_node_custom")).
						Placeholder(Text(c, "hostui_share_custom_placeholder")).
						FontSize(14).Grow(1).Disabled(m.NodeSwitching)
					if input.Changed() && m.OnChangeCustom != nil {
						m.OnChangeCustom(*customValue)
					}
					hostPrimaryButton(c, "apply-custom", icons.Check, Text(c, "hostui_share_custom_apply"), m.NodeSwitching || strings.TrimSpace(*customValue) == "", func() {
						if m.OnApplyCustom != nil {
							m.OnApplyCustom(*customValue)
						}
					})
				})
				if m.CustomError != "" {
					ui.Text(c, m.CustomError).FontSize(14).TextColor(p.Danger)
				}
			})
		}
	})
}

func renderNodeOptionCard(c *ui.Context, p *theme.Palette, opt ShareNodeOption, selected, disabled bool, onSelect func(string)) {
	title := opt.Title
	if langTitle := opt.Locales[i18n.Match(c.Locale())]; langTitle != "" {
		title = langTitle
	}
	if title == "" && opt.TitleKey != "" {
		title = Text(c, opt.TitleKey)
	}
	desc := ""
	if opt.DescKey != "" {
		desc = Text(c, opt.DescKey)
	}

	icon := icons.Globe
	switch {
	case opt.ID == "auto":
		icon = icons.Zap
	case opt.ID == "direct":
		icon = icons.Network
	case opt.Custom:
		icon = icons.Settings2
	}

	borderColor := p.Border
	bgColor := p.Surface
	if selected {
		borderColor = p.Primary
		bgColor = p.Primary.Alpha(0.10)
	}

	optID := opt.ID
	card := ui.ButtonBase(c.Key("node-"+optID)).Label(title).Disabled(disabled).
		FillWidth().Padding(14, 16).Radius(p.RadiusLg).
		Border(1, borderColor).Background(bgColor).
		AlignItems(ui.Start).Justify(ui.Start).Cursor(ui.CursorPointer)
	if !selected && !disabled && card.Hovered() {
		card.Background(p.Hover)
	}
	if !disabled && onSelect != nil {
		card.OnClick(func() { onSelect(optID) })
	}

	card.Children(func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(8).MinWidth(0).Shrink(1).Children(func() {
					iconColor := p.MutedForeground
					if selected {
						iconColor = p.Primary
					}
					ui.Icon(c, icon).FontSize(18).TextColor(iconColor).Shrink(0)
					ui.Text(c, title).FontSize(16).FontWeight(600).TextColor(p.Foreground).SingleLine()
				})
				ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(6).Children(func() {
					if opt.LatencyMS != nil {
						ui.Text(c, fmt.Sprintf("%d ms", *opt.LatencyMS)).
							FontSize(14).FontFeatures("tnum").TextColor(p.Success).SingleLine()
					}
					if selected {
						ui.Icon(c, icons.CircleCheck).FontSize(16).TextColor(p.Primary)
					}
				})
			})
			if desc != "" {
				ui.Text(c, desc).FontSize(14).TextColor(p.MutedForeground).MaxLines(1)
			}
		})
	})
}

func renderShareCodeSection(c *ui.Context, p *theme.Palette, m *ShareWindowModel) {
	statusColor := p.Primary
	statusIcon := icons.Clock
	statusText := Text(c, "hostui_share_state_preparing")

	switch m.StateKind {
	case "ready":
		statusColor = p.Primary
		statusIcon = icons.Clock
		seconds := max(m.RemainingSeconds, 1)
		statusText = Text(c, "hostui_share_state_ready", "seconds", seconds)
	case "paired":
		statusColor = p.Success
		statusIcon = icons.CircleCheck
		statusText = Text(c, "hostui_share_state_paired")
	case "retrying":
		statusColor = p.Warning
		statusIcon = icons.Reload
		statusText = Text(c, "hostui_share_state_retrying")
	case "failed":
		statusColor = p.Danger
		statusIcon = icons.CircleAlert
		statusText = Text(c, "hostui_share_state_failed")
	}

	cardBorder := p.Border
	if m.StateKind == "paired" {
		cardBorder = p.Success.Alpha(0.5)
	} else if m.StateKind == "ready" {
		cardBorder = p.Primary.Alpha(0.4)
	}

	ui.Column(c.Key("code-section")).FillWidth().Padding(20, 22).Radius(p.RadiusLg).
		Background(p.Surface).Border(1, cardBorder).Gap(18).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Children(func() {
			ui.Text(c, Text(c, "hostui_share_code_title")).
				FontSize(16).FontWeight(600).TextColor(p.Foreground).SingleLine()

			ui.Row(c.Key("code-status-pill")).Shrink(1).Padding(4, 12).Radius(999).
				Background(statusColor.Alpha(0.12)).Border(1, statusColor.Alpha(0.32)).
				AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Icon(c, statusIcon).FontSize(14).TextColor(statusColor).Shrink(0)
				ui.Text(c, statusText).FontSize(14).FontWeight(500).FontFeatures("tnum").TextColor(statusColor).SingleLine()
			})
		})

		// 6 large solid-bordered PIN digit tiles (32px digits).
		runes := []rune(strings.TrimSpace(m.Code))
		ui.Row(c.Key("pin-digits")).FillWidth().Justify(ui.Center).Gap(10).Children(func() {
			for idx := range 6 {
				tileBorder := p.Border
				digitColor := p.Foreground
				char := "•"
				fontSize := float32(24)
				if idx < len(runes) && (m.StateKind == "ready" || m.StateKind == "paired") {
					char = string(runes[idx])
					fontSize = 32
					tileBorder = statusColor.Alpha(0.45)
				} else {
					digitColor = p.MutedForeground.Alpha(0.45)
				}
				ui.Box(c.Key(idx)).Size(60, 72).Radius(p.RadiusLg).
					Background(p.Background).Border(1, tileBorder).Center().Children(func() {
					ui.Text(c, char).FontSize(fontSize).FontWeight(700).FontFeatures("tnum").TextColor(digitColor)
				})
			}
		})

		// Countdown progress bar when ready.
		if m.StateKind == "ready" && m.TotalSeconds > 0 {
			ratio := float32(max(0, min(m.RemainingSeconds, m.TotalSeconds))) / float32(m.TotalSeconds)
			ui.Box(c.Key("ttl-track")).FillWidth().Height(6).Radius(999).Background(p.Muted).Children(func() {
				ui.Box(c.Key("ttl-fill")).WidthPercent(ratio * 100).Height(6).Radius(999).Background(p.Primary)
			})
		}

		// Copy + Refresh buttons (>=16px).
		canCopy := m.StateKind == "ready" && len(runes) > 0
		copyLabel := Text(c, "hostui_share_copy")
		copyIcon := icons.Copy
		if m.Copied {
			copyLabel = Text(c, "hostui_share_copied")
			copyIcon = icons.Check
		}
		refreshLabel := Text(c, "hostui_share_refresh")
		if m.StateKind == "paired" {
			refreshLabel = Text(c, "hostui_share_new_code")
		}

		ui.Row(c.Key("code-actions")).FillWidth().Justify(ui.Center).Gap(12).Children(func() {
			hostPrimaryButton(c, "copy-code", copyIcon, copyLabel, !canCopy, func() {
				if m.OnCopyCode != nil {
					m.OnCopyCode()
				}
			})
			hostSecondaryButton(c, "refresh-code", icons.Reload, refreshLabel, m.NodeSwitching, func() {
				if m.OnRefreshCode != nil {
					m.OnRefreshCode()
				}
			})
		})
	})
}
