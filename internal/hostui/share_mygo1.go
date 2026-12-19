//go:build mygo1

package hostui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
)

func (sc *ShareController) view() *ui.Content {
	return ui.View(func() { sc.mount(ui.Current()) })
}

func (sc *ShareController) mount(c *ui.Context) {
	bindWindow(c, &sc.updates, sc.snapshot, RenderShareWindow)
}

// RenderShareWindow mounts the route picker and live pairing code.
func RenderShareWindow(c *ui.Context, model *ui.Store[ShareWindowModel]) {
	hostWindow(c, func(v hostView) {
		ui.ScrollView().Key("share-scroll").Style(s.Grow(1), s.Width(s.Fill), s.Padding(24, 28)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(20)).Children(func() {
				v.shareHero()
				v.shareNodes(model)
				v.shareCode(model)
			})
		})
	})
}

func (v hostView) shareHero() {
	ui.Column().Key("share-hero").Style(v.card(), s.Padding(20, 22), s.Gap(16)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(18)).Children(func() {
			v.graphic(shareHeroSVG, 72)
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(6)).Children(func() {
				ui.Text(v.text("hostui_share_hero_title")).Style(s.FontSize(22))
				ui.Text(v.text("hostui_share_hero_subtitle")).Style(s.TextColor(v.muted), s.MaxLines(2))
			})
		})
		ui.Row().Key("topology-strip").Style(v.card(), s.Padding(10, 14), s.Radius(v.radius), s.Background(func() s.Color { return v.palette().Muted.Alpha(.6) }), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
			v.topologyBadge("topo-desktop", icons.Monitor, "hostui_share_flow_desktop", v.primary)
			ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
				ui.Box().Style(s.Grow(1), s.Height(2), s.Background(tint(v.primary, .35)))
				v.statusBadge(v.success, icons.Shield, "hostui_share_flow_encrypted")
				ui.Box().Style(s.Grow(1), s.Height(2), s.Background(tint(v.success, .45)))
			})
			v.topologyBadge("topo-host", icons.Cpu, "hostui_share_flow_host", v.success)
		})
	})
}

func (v hostView) topologyBadge(key string, icon *ui.SVG, label string, accent func() s.Color) {
	ui.Row().Key(key).Style(s.NoShrink(true), s.Padding(5, 10), s.Radius(v.radius), s.Background(v.surface), s.BorderWidth(1), s.BorderColor(v.border), s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Icon(icon).Style(s.Size(16), s.TextColor(accent))
		ui.Text(v.text(label)).Style(s.SingleLine(true))
	})
}

func (v hostView) shareNodes(model *ui.Store[ShareWindowModel]) {
	ui.Column().Key("node-section").Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Icon(icons.Network).Style(s.Size(18), s.TextColor(v.primary))
				ui.Text(v.text("hostui_share_node_title")).Style(s.FontSize(16))
			})
			ui.Text(v.text("hostui_share_node_hint")).Style(s.TextColor(v.muted), s.SingleLine(true))
		})
		ui.Show(func() bool { return model.Get().LoopbackOnly }, func() {
			ui.Row().Key("loopback-notice").Style(v.card(), s.Padding(14, 16), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Icon(icons.Info).Style(s.Size(18), s.TextColor(v.warning), s.NoShrink(true))
				ui.Text(v.text("hostui_share_loopback_notice")).Style(s.TextColor(v.muted), s.MaxLines(2))
			})
		}, func() {
			ui.Box().Key("node-grid").Style(s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(10), s.Width(s.Fill)).Children(func() {
				nodes := model.Field(func(m *ShareWindowModel) *[]ShareNodeOption { return &m.Nodes })
				ui.ForStore(nodes, func(n ShareNodeOption) string { return n.ID }, func(node *ui.Store[ShareNodeOption]) { v.nodeOption(node, model) })
			})
			ui.Show(func() bool { return model.Get().SelectedNodeID == "custom" }, func() { v.customRelay(model) })
		})
	})
}

func (v hostView) customRelay(model *ui.Store[ShareWindowModel]) {
	box := ui.Column().Key("custom-relay-box").Style(v.card(), s.Padding(14, 16), s.Gap(10))
	// Keep the editor and its selection alive across network and clock updates.
	draft := ui.NewSignal(model.Peek().CustomAddress)
	ui.Watch(func() string { return model.Get().CustomAddress }, func(address, _ string) {
		if !box.FocusWithin() {
			draft.Set(address)
		}
	})
	box.OnFocusLeave(func() { draft.Set(model.Peek().CustomAddress) })
	box.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.TextInput(draft).Placeholder(v.text("hostui_share_custom_placeholder")).OnChange(func() {
				if fn := model.Peek().OnChangeCustom; fn != nil {
					fn(draft.Peek())
				}
			}).Key("custom-input").Label(v.text("hostui_share_node_custom")).Style(s.FontSize(MinimumFontSize), s.Grow(1)).Disabled(func() bool { return model.Get().NodeSwitching })
			v.button("apply-custom", true, func() *ui.SVG { return icons.Check }, v.text("hostui_share_custom_apply"), func() bool {
				return model.Get().NodeSwitching || strings.TrimSpace(draft.Get()) == ""
			}, func() {
				if fn := model.Peek().OnApplyCustom; fn != nil {
					fn(draft.Peek())
				}
			})
		})
		ui.Show(func() bool { return model.Get().CustomError != "" }, func() {
			ui.Text(func() string { return model.Get().CustomError }).Style(s.TextColor(v.danger))
		})
	})
}

func (v hostView) nodeOption(node *ui.Store[ShareNodeOption], model *ui.Store[ShareWindowModel]) {
	id := node.Peek().ID
	title := node.Select(func(n *ShareNodeOption) string {
		if localized := n.Locales[i18n.Match(v.Locale())]; localized != "" {
			return localized
		}
		if n.Title == "" && n.TitleKey != "" {
			return Text(v.Context, n.TitleKey)
		}
		return n.Title
	})
	selected := model.Select(func(m *ShareWindowModel) bool { return m.SelectedNodeID == id })
	disabled := model.Select(func(m *ShareWindowModel) bool { return m.NodeSwitching })
	ui.ButtonBase().Key("node-"+id).Label(title).Disabled(disabled).Style(
		v.card(), s.Padding(14, 16), s.Align(s.Start), s.Justify(s.Start), s.Cursor(s.CursorPointer),
		s.Dynamic(func() s.Attr {
			if selected.Get() {
				return s.Of(s.BorderColor(v.primary()), s.Background(v.primary().Alpha(.1)))
			}
			if disabled.Get() {
				return s.Attr{}
			}
			return s.Hover(s.Background(v.palette().Hover))
		}),
	).OnClick(func() {
		if fn := model.Peek().OnSelectNode; fn != nil {
			fn(id)
		}
	}).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MinWidth(0), s.Shrink(1)).Children(func() {
					ui.Icon(func() *ui.SVG {
						switch {
						case id == "auto":
							return icons.Zap
						case id == "direct":
							return icons.Network
						case node.Get().Custom:
							return icons.Settings2
						default:
							return icons.Globe
						}
					}).Style(s.Size(18), s.TextColor(chooseColor(selected.Get, v.primary, v.muted)), s.NoShrink(true))
					ui.Text(title).Style(s.FontSize(16), s.SingleLine(true))
				})
				ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(6)).Children(func() {
					latency := node.Select(func(n *ShareNodeOption) string {
						if n.LatencyMS == nil {
							return ""
						}
						return fmt.Sprintf("%d ms", *n.LatencyMS)
					})
					ui.Show(func() bool { return latency.Get() != "" }, func() { ui.Text(latency).Style(s.FontFeatures("tnum"), s.TextColor(v.success), s.SingleLine(true)) })
					ui.Show(selected, func() { ui.Icon(icons.CircleCheck).Style(s.Size(16), s.TextColor(v.primary)) })
				})
			})
			ui.Show(func() bool { return node.Get().DescKey != "" }, func() {
				ui.Text(func() string { return Text(v.Context, node.Get().DescKey) }).Style(s.TextColor(v.muted), s.MaxLines(1))
			})
		})
	})
}

func (v hostView) shareCode(model *ui.Store[ShareWindowModel]) {
	kind := model.Select(func(m *ShareWindowModel) string { return m.StateKind })
	type status struct {
		color s.Color
		icon  *ui.SVG
		key   string
	}
	state := ui.NewMemo(func() status {
		switch kind.Get() {
		case "ready":
			return status{v.primary(), icons.Clock, "hostui_share_state_ready"}
		case "paired":
			return status{v.success(), icons.CircleCheck, "hostui_share_state_paired"}
		case "retrying":
			return status{v.warning(), icons.Reload, "hostui_share_state_retrying"}
		case "failed":
			return status{v.danger(), icons.CircleAlert, "hostui_share_state_failed"}
		default:
			return status{v.primary(), icons.Clock, "hostui_share_state_preparing"}
		}
	})
	accent := func() s.Color { return state.Get().color }
	code := model.Select(func(m *ShareWindowModel) string { return strings.TrimSpace(m.Code) })
	ui.Column().Key("code-section").Style(v.card(), s.Padding(20, 22), s.Gap(18),
		s.BorderColor(func() s.Color {
			switch kind.Get() {
			case "paired":
				return v.success().Alpha(.5)
			case "ready":
				return v.primary().Alpha(.4)
			default:
				return v.border()
			}
		}),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
			ui.Text(v.text("hostui_share_code_title")).Style(s.FontSize(16), s.SingleLine(true))
			ui.Row().Key("code-status-pill").Style(s.Shrink(1), s.Padding(4, 12), s.Radius(999), s.Background(tint(accent, .12)), s.BorderWidth(1), s.BorderColor(tint(accent, .32)), s.Align(s.Center), s.Gap(6), s.TextColor(accent)).Children(func() {
				ui.Icon(func() *ui.SVG { return state.Get().icon }).Style(s.Size(14), s.NoShrink(true))
				ui.Text(func() string {
					if kind.Get() == "ready" {
						return Text(v.Context, state.Get().key, "seconds", max(1, model.Get().RemainingSeconds))
					}
					return Text(v.Context, state.Get().key)
				}).Style(s.FontFeatures("tnum"), s.SingleLine(true))
			})
		})
		ui.Row().Key("pin-digits").Style(s.Width(s.Fill), s.Justify(s.Center), s.Gap(10)).Children(func() {
			for i := range 6 {
				digit := ui.NewMemo(func() string {
					chars := []rune(code.Get())
					if i < len(chars) && (kind.Get() == "ready" || kind.Get() == "paired") {
						return string(chars[i])
					}
					return ""
				})
				visible := func() bool { return digit.Get() != "" }
				ui.Box().Key(i).Style(s.Size(60, 72), s.Radius(v.largeRadius), s.Background(v.background), s.BorderWidth(1), s.BorderColor(chooseColor(visible, tint(accent, .45), v.border)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text(func() string {
						if visible() {
							return digit.Get()
						}
						return "•"
					}).Style(s.FontFeatures("tnum"), s.FontSize(24), s.TextColor(chooseColor(visible, v.foreground, tint(v.muted, .45))), s.When(visible, s.FontSize(32)))
				})
			}
		})
		ui.Show(func() bool { return kind.Get() == "ready" && model.Get().TotalSeconds > 0 }, func() {
			ui.Box().Key("ttl-track").Style(s.Width(s.Fill), s.Height(6), s.Radius(999), s.Background(func() s.Color { return v.palette().Muted })).Children(func() {
				ui.Box().Key("ttl-fill").Style(s.Width(func() s.Length {
					m := model.Get()
					total := max(1, m.TotalSeconds)
					return s.Percent(100 * float32(max(0, min(m.RemainingSeconds, total))) / float32(total))
				}), s.Height(6), s.Radius(999), s.Background(v.primary))
			})
		})
		ui.Row().Key("code-actions").Style(s.Width(s.Fill), s.Justify(s.Center), s.Gap(12)).Children(func() {
			copied := model.Select(func(m *ShareWindowModel) bool { return m.Copied })
			v.button("copy-code", true, func() *ui.SVG {
				if copied.Get() {
					return icons.Check
				}
				return icons.Copy
			}, func() string {
				if copied.Get() {
					return Text(v.Context, "hostui_share_copied")
				}
				return Text(v.Context, "hostui_share_copy")
			}, func() bool { return kind.Get() != "ready" || code.Get() == "" }, func() {
				if fn := model.Peek().OnCopyCode; fn != nil {
					fn()
				}
			})
			v.button("refresh-code", false, func() *ui.SVG { return icons.Reload }, func() string {
				if kind.Get() == "paired" {
					return Text(v.Context, "hostui_share_new_code")
				}
				return Text(v.Context, "hostui_share_refresh")
			}, func() bool { return model.Get().NodeSwitching }, func() {
				if fn := model.Peek().OnRefreshCode; fn != nil {
					fn()
				}
			})
		})
	})
}
