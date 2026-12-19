//go:build mygo1

package botdesktop

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

var (
	botAskCtrlsMu sync.RWMutex
	botAskCtrls   []*controller
)

func attachBotAskController(p *controller) {
	if p == nil {
		return
	}
	botAskCtrlsMu.Lock()
	if !slices.Contains(botAskCtrls, p) {
		botAskCtrls = append(botAskCtrls, p)
	}
	botAskCtrlsMu.Unlock()
}

func detachBotAskController(p *controller) {
	if p == nil {
		return
	}
	botAskCtrlsMu.Lock()
	botAskCtrls = slices.DeleteFunc(botAskCtrls, func(cur *controller) bool { return cur == p })
	botAskCtrlsMu.Unlock()
}

func activeBotAskController(node protocol.NodeID) *controller {
	botAskCtrlsMu.RLock()
	defer botAskCtrlsMu.RUnlock()
	for i := len(botAskCtrls) - 1; i >= 0; i-- {
		ctrl := botAskCtrls[i]
		if node == (protocol.NodeID{}) || ctrl.activeNode() == node {
			return ctrl
		}
	}
	if len(botAskCtrls) > 0 {
		return botAskCtrls[len(botAskCtrls)-1]
	}
	return nil
}

type botAskBlockSpec struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
}

func parseBotAskBlock(raw string) (botAskBlockSpec, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 16*1024 || trimmed[0] != '{' {
		return botAskBlockSpec{}, false
	}
	var spec botAskBlockSpec
	if json.Unmarshal([]byte(trimmed), &spec) != nil {
		return botAskBlockSpec{}, false
	}
	spec.Question = strings.TrimSpace(spec.Question)
	if spec.Question == "" {
		return botAskBlockSpec{}, false
	}
	cleanOpts := make([]string, 0, min(len(spec.Options), 6))
	for _, opt := range spec.Options {
		if len(cleanOpts) >= 6 {
			break
		}
		if s := strings.TrimSpace(opt); s != "" {
			cleanOpts = append(cleanOpts, s)
		}
	}
	spec.Options = cleanOpts
	return spec, true
}

func renderBotAskOptionRow(c *ui.Context, key, label string, selected, disabled bool, onClick func()) {
	pal := theme.Of(c)
	row := ui.ButtonBase().Key(key).Label(label).Style(style.Width(style.Fill), style.Padding(10, 12), style.Radius(pal.Radius), style.Gap(10), style.Align(style.Center), style.Cursor(style.CursorPointer)).Disabled(disabled).AccessSelected(selected)
	if selected {
		row.Style(style.Background(pal.Primary.Alpha(0.08)), style.BorderWidth(1), style.BorderColor(pal.Primary))
	} else {
		row.Style(style.BorderWidth(1), style.BorderColor(pal.Border))
		if !disabled {
			row.Style(style.Hover(style.Background(pal.Hover)))
		}
	}
	row.Children(func() {
		radio := ui.Box().Key("radio").Style(style.Width(16), style.Height(16), style.Radius(8), style.Shrink(0), style.Align(style.Center), style.Justify(style.Center))
		if selected {
			radio.Style(style.BorderWidth(1.5), style.BorderColor(pal.Primary)).Children(func() {
				ui.Box().Key("dot").Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(pal.Primary))
			})
		} else {
			radio.Style(style.BorderWidth(1.5), style.BorderColor(pal.MutedForeground.Alpha(0.5)))
		}
		ui.Text(label).Key("label").Style(style.FontSize(kit.RowFont), style.LineHeight(1.45), style.Grow(1), style.MinWidth(0), style.TextColor(pal.Foreground))
	}).OnClick(onClick)
}

func renderBotAskMarkdownBlock(c *ui.Context, node protocol.NodeID, raw string) bool {
	spec, ok := parseBotAskBlock(raw)
	if !ok {
		return false
	}
	ctrl := activeBotAskController(node)
	pal := theme.Of(c)

	card := ui.Column().Key("sailry-ask").Style(style.Width(style.Fill), style.Gap(8), style.Padding(12, 14), style.Radius(pal.RadiusLg), style.Background(pal.Foreground.Alpha(0.03)), style.BorderWidth(1), style.BorderColor(pal.Border))
	chosen := ui.NewSignal("")
	selected := ui.NewSignal(-1)
	custom := ui.NewSignal("")
	titleLabel := i18n.T(c, "bot_ask_title")
	otherLabel := i18n.T(c, "bot_ask_other")
	otherPlaceholder := i18n.T(c, "bot_ask_other_placeholder")
	confirmLabel := i18n.T(c, "bot_ask_confirm")
	cancelLabel := i18n.T(c, "bot_ask_cancel")
	unavailableMsg := i18n.T(c, "bot_ask_send_unavailable")
	canWrite := func() bool {
		if ctrl == nil {
			return false
		}
		ctrl.observe()
		return !ctrl.closed && ctrl.connected()
	}
	otherIdx := len(spec.Options)

	card.Children(func() {
		ui.DynamicOn(chosen.Get, func(answer string) {
			isResolved := answer != ""
			ui.Row().Key("head").Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
				if isResolved {
					ui.Icon(icons.Check).Style(style.FontSize(14), style.TextColor(pal.Success), style.Shrink(0))
					ui.Text(i18n.T(c, "bot_ask_selected", "choice", answer)).Key("done").Style(style.FontSize(kit.RowFont), style.TextColor(pal.MutedForeground), style.SingleLine(true), style.Ellipsis("…"))
				} else {
					ui.Icon(icons.TriangleAlert).Style(style.FontSize(14), style.TextColor(pal.Warning), style.Shrink(0))
					ui.Text(titleLabel).Key("title").Style(style.FontSize(kit.RowFont), style.TextColor(pal.Warning), style.SingleLine(true))
				}
			})
			kit.Markdown(c, spec.Question, kit.MarkdownProps{Variant: kit.Chat}).Key("q").Style(style.Width(style.Fill))
			if !isResolved {
				ui.Column().Key("opts").Style(style.Width(style.Fill), style.Gap(6), style.MarginTop(4)).Children(func() {
					ui.Dynamic(func() {
						idx := selected.Get()
						for i, opt := range spec.Options {
							renderBotAskOptionRow(c, fmt.Sprintf("opt-%d", i), opt, idx == i, !canWrite(), func() { selected.Set(i) })
						}
						renderBotAskOptionRow(c, "opt-other", otherLabel, idx == otherIdx, !canWrite(), func() { selected.Set(otherIdx) })
					})
					ui.Show(func() bool { return selected.Get() == otherIdx }, func() {
						ui.TextAreaBase(custom).Lines(2, 4).Key("other-input").Label(otherPlaceholder).Placeholder(otherPlaceholder).Style(style.Width(style.Fill), style.PlaceholderColor(pal.HeadingInk()), style.FontSize(kit.RowFont), style.Padding(8, 10), style.Radius(pal.Radius), style.BorderWidth(1), style.BorderColor(pal.Border)).Disabled(func() bool { return !canWrite() })
					})
				})
				finalAnswer := func() string {
					idx := selected.Get()
					if idx == otherIdx {
						return strings.TrimSpace(custom.Get())
					}
					if idx >= 0 && idx < len(spec.Options) {
						return strings.TrimSpace(spec.Options[idx])
					}
					return ""
				}
				ui.Row().Key("actions").Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8), style.MarginTop(4)).Children(func() {
					kit.Secondary(c, cancelLabel).Key("cancel").Disabled(func() bool { return !canWrite() || selected.Get() < 0 && strings.TrimSpace(custom.Get()) == "" }).OnClick(func() { selected.Set(-1); custom.Set("") })
					kit.Primary(c, confirmLabel, false).Key("confirm").Disabled(func() bool { return !canWrite() || finalAnswer() == "" }).Children(func() { ui.Text(confirmLabel).Style(style.FontSize(kit.RowFont), style.SingleLine(true)) }).OnClick(func() {
						reply := finalAnswer()
						if reply == "" || chosen.Peek() != "" {
							return
						}
						if !canWrite() || !ctrl.sendContactPrompt(node, "", reply) {
							kit.Toast(c, kit.Failed, unavailableMsg)
							return
						}
						chosen.Set(reply)
					})
				})
			}
		})
	})
	return true
}
