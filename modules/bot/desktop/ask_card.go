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

func renderBotAskMarkdownBlock(c *ui.Context, node protocol.NodeID, raw string) bool {
	spec, ok := parseBotAskBlock(raw)
	if !ok {
		return false
	}
	ctrl := activeBotAskController(node)
	pal := theme.Of(c)

	card := ui.Column(c.Key("sailry-ask")).FillWidth().Gap(8).Padding(12, 14).Radius(pal.RadiusLg)
	chosen := ui.Local(card, "chosen", func() string { return "" })
	isResolved := chosen != nil && *chosen != ""
	if isResolved {
		card.Background(pal.Foreground.Alpha(0.03)).Border(1, pal.Border)
	} else {
		card.Background(pal.Warning.Alpha(0.06)).Border(1, pal.Warning.Alpha(0.35))
	}

	titleLabel := i18n.T(c, "bot_ask_title")
	otherLabel := i18n.T(c, "bot_ask_other")
	unavailableMsg := i18n.T(c, "bot_ask_send_unavailable")
	canWrite := ctrl != nil && ctrl.connected()

	card.Children(func() {
		ui.Row(c.Key("head")).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			if isResolved {
				ui.Icon(c, icons.Check).FontSize(13).TextColor(pal.Success).Shrink(0)
				ui.Text(c.Key("done"), i18n.T(c, "bot_ask_selected", "choice", *chosen)).
					FontSize(kit.CaptionFont).TextColor(pal.MutedForeground).SingleLine().Ellipsis("…")
			} else {
				ui.Icon(c, icons.TriangleAlert).FontSize(13).TextColor(pal.Warning).Shrink(0)
				ui.Text(c.Key("title"), titleLabel).FontSize(kit.CaptionFont).TextColor(pal.Warning).SingleLine()
			}
		})
		kit.Markdown(c.Key("q"), spec.Question, kit.MarkdownProps{Variant: kit.Chat}).FillWidth()
		if !isResolved {
			ui.Row(c.Key("opts")).FillWidth().Wrap().Gap(8).Margin(2, 0, 0, 0).Children(func() {
				for i, opt := range spec.Options {
					optLabel := opt
					send := func() {
						if ctrl == nil || !ctrl.sendContactPrompt(node, "", optLabel) {
							kit.Toast(c, kit.Failed, unavailableMsg)
							return
						}
						if chosen != nil {
							*chosen = optLabel
						}
					}
					if i == 0 {
						kit.Primary(c.Key(fmt.Sprintf("opt-%d", i)), optLabel, !canWrite).Children(func() {
							ui.Text(c, optLabel).FontSize(kit.RowFont).SingleLine()
						}).OnClick(send)
					} else {
						kit.Secondary(c.Key(fmt.Sprintf("opt-%d", i)), optLabel).Disabled(!canWrite).OnClick(send)
					}
				}
				kit.Secondary(c.Key("other"), otherLabel).Disabled(!canWrite).OnClick(func() {
					if ctrl == nil || !ctrl.fillContactPrompt(node, "", "") {
						kit.Toast(c, kit.Failed, unavailableMsg)
					}
				})
			})
		}
	})
	return true
}
