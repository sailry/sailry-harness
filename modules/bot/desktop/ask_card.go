//go:build !mygo1

package botdesktop

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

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

type botAskSelectionState struct {
	selected int
	custom   string
}

func renderBotAskOptionRow(c *ui.Context, key, label string, selected, disabled bool, onClick func()) {
	pal := theme.Of(c)
	row := ui.ButtonBase(c.Key(key)).Label(label).FillWidth().Padding(10, 12).Radius(pal.Radius).
		Gap(10).AlignItems(ui.Center).Cursor(ui.CursorPointer).Disabled(disabled).AccessSelected(selected)
	if selected {
		row.Background(pal.Primary.Alpha(0.08)).Border(1, pal.Primary)
	} else {
		row.Border(1, pal.Border)
		if row.Hovered() && !disabled {
			row.Background(pal.Hover)
		}
	}
	row.Children(func() {
		radio := ui.Box(c.Key("radio")).Size(16, 16).Radius(8).Shrink(0).Center()
		if selected {
			radio.Border(1.5, pal.Primary).Children(func() {
				ui.Box(c.Key("dot")).Size(8, 8).Radius(4).Background(pal.Primary)
			})
		} else {
			radio.Border(1.5, pal.MutedForeground.Alpha(0.5))
		}
		ui.Text(c.Key("label"), label).FontSize(kit.RowFont).LineHeight(1.45).Grow(1).MinWidth(0).TextColor(pal.Foreground)
	}).OnClick(onClick)
}

func renderBotAskMarkdownBlock(c *ui.Context, node protocol.NodeID, raw string) bool {
	spec, ok := parseBotAskBlock(raw)
	if !ok {
		return false
	}
	ctrl := activeBotAskController(node)
	pal := theme.Of(c)

	card := ui.Column(c.Key("sailry-ask")).FillWidth().Gap(8).Padding(12, 14).Radius(pal.RadiusLg).
		Background(pal.Foreground.Alpha(0.03)).Border(1, pal.Border)
	chosen := ui.Local(card, "chosen", func() string { return "" })
	st := ui.Local(card, "ask-state", func() botAskSelectionState { return botAskSelectionState{selected: -1} })
	isResolved := chosen != nil && *chosen != ""

	titleLabel := i18n.T(c, "bot_ask_title")
	otherLabel := i18n.T(c, "bot_ask_other")
	otherPlaceholder := i18n.T(c, "bot_ask_other_placeholder")
	confirmLabel := i18n.T(c, "bot_ask_confirm")
	cancelLabel := i18n.T(c, "bot_ask_cancel")
	unavailableMsg := i18n.T(c, "bot_ask_send_unavailable")
	canWrite := ctrl != nil && ctrl.connected()
	otherIdx := len(spec.Options)

	card.Children(func() {
		ui.Row(c.Key("head")).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			if isResolved {
				ui.Icon(c, icons.Check).FontSize(14).TextColor(pal.Success).Shrink(0)
				ui.Text(c.Key("done"), i18n.T(c, "bot_ask_selected", "choice", *chosen)).
					FontSize(kit.RowFont).TextColor(pal.MutedForeground).SingleLine().Ellipsis("…")
			} else {
				ui.Icon(c, icons.TriangleAlert).FontSize(14).TextColor(pal.Warning).Shrink(0)
				ui.Text(c.Key("title"), titleLabel).FontSize(kit.RowFont).TextColor(pal.Warning).SingleLine()
			}
		})
		kit.Markdown(c.Key("q"), spec.Question, kit.MarkdownProps{Variant: kit.Chat}).FillWidth()
		if !isResolved {
			selected := -1
			if st != nil {
				selected = st.selected
			}
			ui.Column(c.Key("opts")).FillWidth().Gap(6).Margin(4, 0, 0, 0).Children(func() {
				for i, opt := range spec.Options {
					idx := i
					optLabel := opt
					renderBotAskOptionRow(c, fmt.Sprintf("opt-%d", i), optLabel, selected == idx, !canWrite, func() {
						if st != nil {
							st.selected = idx
						}
					})
				}
				renderBotAskOptionRow(c, "opt-other", otherLabel, selected == otherIdx, !canWrite, func() {
					if st != nil {
						st.selected = otherIdx
					}
				})
				if st != nil && st.selected == otherIdx {
					ui.TextAreaBase(c.Key("other-input"), &st.custom).
						FillWidth().Label(otherPlaceholder).Placeholder(otherPlaceholder).PlaceholderColor(pal.HeadingInk()).
						Lines(2, 4).FontSize(kit.RowFont).Padding(8, 10).Radius(pal.Radius).Border(1, pal.Border).
						Disabled(!canWrite)
				}
			})

			finalAnswer := ""
			if st != nil {
				switch {
				case st.selected >= 0 && st.selected < len(spec.Options):
					finalAnswer = strings.TrimSpace(spec.Options[st.selected])
				case st.selected == otherIdx:
					finalAnswer = strings.TrimSpace(st.custom)
				}
			}
			hasSelection := st != nil && (st.selected >= 0 || strings.TrimSpace(st.custom) != "")
			ui.Row(c.Key("actions")).FillWidth().Justify(ui.End).Gap(8).Margin(4, 0, 0, 0).Children(func() {
				kit.Secondary(c.Key("cancel"), cancelLabel).Disabled(!canWrite || !hasSelection).OnClick(func() {
					if st != nil {
						st.selected = -1
						st.custom = ""
					}
				})
				kit.Primary(c.Key("confirm"), confirmLabel, !canWrite || finalAnswer == "").Children(func() {
					ui.Text(c, confirmLabel).FontSize(kit.RowFont).SingleLine()
				}).OnClick(func() {
					if finalAnswer == "" {
						return
					}
					if ctrl == nil || !ctrl.sendContactPrompt(node, "", finalAnswer) {
						kit.Toast(c, kit.Failed, unavailableMsg)
						return
					}
					if chosen != nil {
						*chosen = finalAnswer
					}
				})
			})
		}
	})
	return true
}
