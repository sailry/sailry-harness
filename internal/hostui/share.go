package hostui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// ShareNodeOption describes one selectable network/relay route in the Share Window.
type ShareNodeOption struct {
	ID        string
	Title     string
	TitleKey  string
	DescKey   string
	Locales   map[string]string
	Selection *protocol.NetworkSelection
	LatencyMS *uint64
	Probing   bool
	Custom    bool
}

// ShareWindowModel holds the renderable state and callbacks of the Share Window.
type ShareWindowModel struct {
	AppName          string
	LoopbackOnly     bool
	NodeSwitching    bool
	SelectedNodeID   string
	Nodes            []ShareNodeOption
	CustomAddress    string
	CustomError      string
	StateKind        string // "preparing", "retrying", "ready", "paired", "failed"
	Code             string
	RemainingSeconds int
	TotalSeconds     int
	Copied           bool
	OnSelectNode     func(id string)
	OnChangeCustom   func(address string)
	OnApplyCustom    func(address string)
	OnCopyCode       func()
	OnRefreshCode    func()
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

// ShareController manages network route selection, live ShareForRole sessions, and the native Share Window.
type ShareController struct {
	ctx           context.Context
	appName       string
	endpoint      *link.Link
	controller    *client.Client
	pairingOrigin string
	copyClipboard func(string)
	onPaired      func()
	onVisibility  func()

	mu          sync.Mutex
	model       ShareWindowModel
	revision    uint64
	presets     []protocol.NetworkPreset
	win         *mygo.Window
	shareCancel context.CancelFunc
	shareGen    uint64
}

// NewShareController constructs a ShareController for standalone Host.
func NewShareController(ctx context.Context, appName string, endpoint *link.Link, controller *client.Client, pairingOrigin string, onPaired func(), onVisibility func()) *ShareController {
	sc := &ShareController{
		ctx:           ctx,
		appName:       appName,
		endpoint:      endpoint,
		controller:    controller,
		pairingOrigin: pairingOrigin,
		copyClipboard: func(text string) { mygo.Clipboard.WriteText(text) },
		onPaired:      onPaired,
		onVisibility:  onVisibility,
		model: ShareWindowModel{
			AppName:        appName,
			SelectedNodeID: "auto",
			StateKind:      "preparing",
			TotalSeconds:   60,
			Nodes:          defaultShareNodeOptions(),
		},
	}
	sc.model.OnSelectNode = sc.selectNode
	sc.model.OnChangeCustom = func(addr string) {
		sc.mu.Lock()
		sc.model.CustomAddress = addr
		sc.model.CustomError = ""
		sc.mu.Unlock()
	}
	sc.model.OnApplyCustom = sc.applyCustomNode
	sc.model.OnCopyCode = sc.copyCode
	sc.model.OnRefreshCode = func() { sc.restartShareSession() }
	return sc
}

func defaultShareNodeOptions() []ShareNodeOption {
	direct := protocol.NetworkSelection{Kind: "direct"}
	return []ShareNodeOption{
		{
			ID:       "auto",
			TitleKey: "hostui_share_node_auto",
			DescKey:  "hostui_share_node_auto_desc",
		},
		{
			ID:        "direct",
			TitleKey:  "hostui_share_node_direct",
			DescKey:   "hostui_share_node_direct_desc",
			Selection: &direct,
		},
		{
			ID:       "custom",
			TitleKey: "hostui_share_node_custom",
			DescKey:  "hostui_share_node_custom_desc",
			Custom:   true,
		},
	}
}

// IsVisible reports whether the Share Window is currently open and visible.
func (sc *ShareController) IsVisible() bool {
	sc.mu.Lock()
	win := sc.win
	sc.mu.Unlock()
	return win != nil && !win.IsDestroyed() && win.IsVisible()
}

// Show opens or raises the Share Window and starts a live executor pairing session.
func (sc *ShareController) Show(lang string) {
	sc.mu.Lock()
	win := sc.win
	sc.mu.Unlock()

	title := TextIn(lang, "hostui_share_window_title", "app", sc.appName)
	if win != nil && !win.IsDestroyed() {
		win.SetTitle(title)
		win.Show()
		win.Focus()
		win.Invalidate()
		if sc.onVisibility != nil {
			sc.onVisibility()
		}
		sc.loadNetworkAndShare()
		return
	}

	created := mygo.NewWindow(mygo.WindowOptions{
		Title:          title,
		Width:          660,
		Height:         640,
		MinWidth:       580,
		MinHeight:      560,
		UseContentSize: true,
		Content: ui.View(func(c *ui.Context) {
			sc.mu.Lock()
			snapshot := sc.model
			snapshot.Nodes = append([]ShareNodeOption(nil), sc.model.Nodes...)
			sc.mu.Unlock()
			RenderShareWindow(c, &snapshot)
		}),
	})
	created.OnClose(func(e *mygo.CloseEvent) {
		if sc.ctx.Err() == nil {
			e.PreventDefault()
			sc.Hide()
		}
	})
	created.OnClosed(func() {
		sc.stopShareSession()
		sc.mu.Lock()
		if sc.win == created {
			sc.win = nil
		}
		sc.mu.Unlock()
		if sc.onVisibility != nil {
			sc.onVisibility()
		}
	})

	sc.mu.Lock()
	sc.win = created
	sc.mu.Unlock()
	created.Show()
	created.Focus()
	if sc.onVisibility != nil {
		sc.onVisibility()
	}
	sc.loadNetworkAndShare()
}

// Hide hides the Share Window and cancels its active pairing session.
func (sc *ShareController) Hide() {
	sc.stopShareSession()
	sc.mu.Lock()
	win := sc.win
	sc.mu.Unlock()
	if win != nil && !win.IsDestroyed() {
		win.Hide()
	}
	if sc.onVisibility != nil {
		sc.onVisibility()
	}
}

// Destroy closes the Share Window during Host shutdown.
func (sc *ShareController) Destroy() {
	sc.stopShareSession()
	sc.mu.Lock()
	win := sc.win
	sc.win = nil
	sc.mu.Unlock()
	if win != nil && !win.IsDestroyed() {
		win.Destroy()
	}
}

func (sc *ShareController) invalidate() {
	sc.mu.Lock()
	win := sc.win
	sc.mu.Unlock()
	if win != nil && !win.IsDestroyed() {
		win.Invalidate()
	}
}

func (sc *ShareController) loadNetworkAndShare() {
	sc.restartShareSession()
	if sc.controller == nil {
		return
	}
	go func() {
		settings, ok := sc.readNetworkSettings(sc.ctx)
		if ok {
			sc.mu.Lock()
			sc.revision = settings.Revision
			sc.model.LoopbackOnly = settings.Effective == nil
			active := settings.Effective
			if active == nil {
				active = settings.Selection
			}
			sc.syncSelectedNodeLocked(active)
			sc.mu.Unlock()
			sc.invalidate()
		}

		if listing, ok := sc.listPresets(sc.ctx, false); ok {
			sc.applyPresets(listing.Presets)
		}
		if listing, ok := sc.listPresets(sc.ctx, true); ok {
			sc.applyPresets(listing.Presets)
		}
	}()
}

func (sc *ShareController) applyPresets(presets []protocol.NetworkPreset) {
	sc.mu.Lock()
	sc.presets = presets
	direct := protocol.NetworkSelection{Kind: "direct"}
	nodes := []ShareNodeOption{
		{
			ID:       "auto",
			TitleKey: "hostui_share_node_auto",
			DescKey:  "hostui_share_node_auto_desc",
		},
		{
			ID:        "direct",
			TitleKey:  "hostui_share_node_direct",
			DescKey:   "hostui_share_node_direct_desc",
			Selection: &direct,
		},
	}
	for _, preset := range presets {
		if preset.Selection.Kind != "custom" || preset.ID == "direct" || preset.ID == "custom" {
			continue
		}
		if _, err := link.NetworkRelayURLs(sc.ctx, preset.Selection); err != nil {
			continue
		}
		sel := preset.Selection
		nodes = append(nodes, ShareNodeOption{
			ID:        "preset/" + preset.ID,
			Title:     preset.Label.Label,
			Locales:   preset.Label.Locales,
			DescKey:   "hostui_share_node_preset_desc",
			Selection: &sel,
		})
	}
	nodes = append(nodes, ShareNodeOption{
		ID:       "custom",
		TitleKey: "hostui_share_node_custom",
		DescKey:  "hostui_share_node_custom_desc",
		Custom:   true,
	})
	sc.model.Nodes = nodes
	if sc.endpoint != nil {
		sc.syncSelectedNodeLocked(sc.endpoint.NetworkSelection())
	}
	sc.mu.Unlock()
	sc.invalidate()

	// Probe preset latencies concurrently.
	for _, preset := range presets {
		sel := preset.Selection
		id := "preset/" + preset.ID
		go func() {
			ms := sc.probeSelection(sc.ctx, sel)
			if ms == nil {
				return
			}
			sc.mu.Lock()
			for i := range sc.model.Nodes {
				if sc.model.Nodes[i].ID == id {
					sc.model.Nodes[i].LatencyMS = ms
				}
			}
			sc.updateAutoLatencyLocked()
			sc.mu.Unlock()
			sc.invalidate()
		}()
	}
}

func (sc *ShareController) updateAutoLatencyLocked() {
	var best *uint64
	for _, node := range sc.model.Nodes {
		if strings.HasPrefix(node.ID, "preset/") && node.LatencyMS != nil {
			if best == nil || *node.LatencyMS < *best {
				val := *node.LatencyMS
				best = &val
			}
		}
	}
	for i := range sc.model.Nodes {
		if sc.model.Nodes[i].ID == "auto" {
			sc.model.Nodes[i].LatencyMS = best
			break
		}
	}
}

func (sc *ShareController) syncSelectedNodeLocked(active *protocol.NetworkSelection) {
	if active == nil {
		return
	}
	if active.Kind == "direct" {
		sc.model.SelectedNodeID = "direct"
		return
	}
	activeJSON, _ := json.Marshal(active)
	for _, opt := range sc.model.Nodes {
		if opt.Selection != nil {
			optJSON, _ := json.Marshal(opt.Selection)
			if string(optJSON) == string(activeJSON) {
				sc.model.SelectedNodeID = opt.ID
				return
			}
		}
	}
	if active.Kind == "custom" {
		if payload, ok := decodeValue[protocol.NetworkSelectionCustomPayload](active.Data); ok && len(payload.Relays) > 0 {
			sc.model.CustomAddress = link.RelayInputAddress(payload.Relays[0])
		}
		sc.model.SelectedNodeID = "custom"
	}
}

func (sc *ShareController) selectNode(id string) {
	sc.mu.Lock()
	sc.model.SelectedNodeID = id
	sc.model.CustomError = ""
	if id == "custom" {
		sc.mu.Unlock()
		sc.invalidate()
		return
	}
	var target protocol.NetworkSelection
	found := false
	if id == "auto" {
		target, found = sc.bestAutoSelectionLocked()
	} else {
		for _, opt := range sc.model.Nodes {
			if opt.ID == id && opt.Selection != nil {
				target = *opt.Selection
				found = true
				break
			}
		}
	}
	sc.mu.Unlock()
	sc.invalidate()
	if found {
		go sc.applyNetworkSelection(target)
	}
}

func (sc *ShareController) bestAutoSelectionLocked() (protocol.NetworkSelection, bool) {
	var chosen *protocol.NetworkSelection
	var bestMS *uint64
	for _, opt := range sc.model.Nodes {
		if strings.HasPrefix(opt.ID, "preset/") && opt.Selection != nil {
			if chosen == nil || (opt.LatencyMS != nil && (bestMS == nil || *opt.LatencyMS < *bestMS)) {
				sel := *opt.Selection
				chosen = &sel
				bestMS = opt.LatencyMS
			}
		}
	}
	if chosen != nil {
		return *chosen, true
	}
	return protocol.NetworkSelection{Kind: "direct"}, true
}

func (sc *ShareController) applyCustomNode(address string) {
	trimmed := strings.TrimSpace(address)
	if trimmed == "" {
		return
	}
	sc.mu.Lock()
	sc.model.CustomAddress = trimmed
	sc.model.CustomError = ""
	presets := append([]protocol.NetworkPreset(nil), sc.presets...)
	sc.mu.Unlock()

	go func() {
		candidate := protocol.NetworkSelection{
			Kind: "custom",
			Data: protocol.NetworkSelectionCustomPayload{Relays: []string{trimmed}},
		}
		if _, err := link.NetworkRelayURLs(sc.ctx, candidate); err != nil {
			resolved, resolveErr := link.ResolveNetworkSelection(sc.ctx, candidate, presets)
			if resolveErr != nil {
				sc.mu.Lock()
				sc.model.CustomError = resolveErr.Error()
				sc.mu.Unlock()
				sc.invalidate()
				return
			}
			candidate = resolved
		}
		sc.applyNetworkSelection(candidate)
	}()
}

func (sc *ShareController) applyNetworkSelection(selection protocol.NetworkSelection) {
	if sc.controller == nil {
		return
	}
	sc.mu.Lock()
	sc.model.NodeSwitching = true
	sc.model.StateKind = "preparing"
	sc.model.Code = ""
	sc.mu.Unlock()
	sc.stopShareSession()
	sc.invalidate()

	settings, ok := sc.readNetworkSettings(sc.ctx)
	if ok {
		sc.mu.Lock()
		sc.revision = settings.Revision
		sc.mu.Unlock()
	}

	sc.mu.Lock()
	rev := sc.revision
	sc.mu.Unlock()

	req := sc.controller.Prepare(protocol.Command{
		Kind: "save_network_settings",
		Data: protocol.CommandSaveNetworkSettingsPayload{
			ExpectedRevision: rev,
			Selection:        selection,
		},
	})
	output, err := sc.controller.Settle(sc.ctx, req)
	sc.mu.Lock()
	sc.model.NodeSwitching = false
	if err == nil {
		if updated, ok := decodeValue[protocol.NetworkSettings](output.Data); ok {
			sc.revision = updated.Revision
		}
	} else if selection.Kind == "custom" {
		sc.model.CustomError = err.Error()
	}
	sc.mu.Unlock()
	sc.invalidate()
	sc.restartShareSession()
}

func (sc *ShareController) copyCode() {
	sc.mu.Lock()
	code := sc.model.Code
	if code == "" {
		sc.mu.Unlock()
		return
	}
	sc.model.Copied = true
	copyFn := sc.copyClipboard
	sc.mu.Unlock()
	if copyFn != nil {
		copyFn(code)
	}
	sc.invalidate()

	go func() {
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case <-sc.ctx.Done():
			return
		case <-timer.C:
		}
		sc.mu.Lock()
		if sc.model.Code == code {
			sc.model.Copied = false
		}
		sc.mu.Unlock()
		sc.invalidate()
	}()
}

func (sc *ShareController) stopShareSession() {
	sc.mu.Lock()
	sc.shareGen++
	cancel := sc.shareCancel
	sc.shareCancel = nil
	sc.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (sc *ShareController) restartShareSession() {
	sc.stopShareSession()
	if sc.endpoint == nil {
		return
	}
	sc.mu.Lock()
	sc.shareGen++
	gen := sc.shareGen
	shareCtx, cancel := context.WithCancel(sc.ctx)
	sc.shareCancel = cancel
	sc.model.StateKind = "preparing"
	sc.model.Code = ""
	sc.model.Copied = false
	sc.model.RemainingSeconds = 0
	sc.mu.Unlock()
	sc.invalidate()

	go sc.driveShareSession(shareCtx, gen)
}

func (sc *ShareController) driveShareSession(ctx context.Context, gen uint64) {
	session, err := sc.endpoint.ShareForRole(ctx, sc.pairingOrigin, link.PairingExecutor)
	if err != nil {
		sc.mu.Lock()
		if sc.shareGen == gen {
			sc.model.StateKind = "failed"
		}
		sc.mu.Unlock()
		sc.invalidate()
		return
	}
	defer session.Close()

	// Ticker updates RemainingSeconds live while a PIN is ready.
	var expiresAtMS uint64
	var stateMu sync.Mutex
	tickerDone := make(chan struct{})
	defer close(tickerDone)
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tickerDone:
				return
			case <-ticker.C:
				stateMu.Lock()
				exp := expiresAtMS
				stateMu.Unlock()
				if exp == 0 {
					continue
				}
				rem := int((int64(exp) - time.Now().UnixMilli() + 999) / 1000)
				if rem < 0 {
					rem = 0
				}
				sc.mu.Lock()
				if sc.shareGen == gen && sc.model.StateKind == "ready" {
					sc.model.RemainingSeconds = rem
				}
				sc.mu.Unlock()
				sc.invalidate()
			}
		}
	}()

	for {
		state, nextErr := session.Next(ctx)
		if ctx.Err() != nil {
			return
		}
		if nextErr != nil {
			if !errors.Is(nextErr, io.EOF) {
				sc.mu.Lock()
				if sc.shareGen == gen {
					sc.model.StateKind = "failed"
				}
				sc.mu.Unlock()
				sc.invalidate()
			}
			return
		}

		stateMu.Lock()
		expiresAtMS = state.ExpiresAtMS
		stateMu.Unlock()

		rem := 0
		total := 60
		if state.ExpiresAtMS > 0 {
			rem = int((int64(state.ExpiresAtMS) - time.Now().UnixMilli() + 999) / 1000)
			if rem < 0 {
				rem = 0
			}
			if rem > total {
				total = rem
			}
		}

		sc.mu.Lock()
		if sc.shareGen != gen {
			sc.mu.Unlock()
			return
		}
		sc.model.StateKind = state.Kind
		if state.Kind == "ready" {
			sc.model.Code = state.Code
			sc.model.RemainingSeconds = rem
			sc.model.TotalSeconds = total
			sc.model.Copied = false
		} else if state.Kind != "paired" {
			sc.model.Code = ""
			sc.model.RemainingSeconds = 0
		}
		sc.mu.Unlock()
		sc.invalidate()

		if state.Kind == "paired" {
			if sc.onPaired != nil {
				sc.onPaired()
			}
			// Show paired confirmation briefly, then auto-refresh with a new pairing code.
			timer := time.NewTimer(2500 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			sc.mu.Lock()
			sameGen := sc.shareGen == gen
			win := sc.win
			sc.mu.Unlock()
			if sameGen && win != nil && !win.IsDestroyed() && win.IsVisible() {
				sc.mu.Lock()
				stillGen := sc.shareGen == gen
				sc.mu.Unlock()
				if stillGen {
					sc.restartShareSession()
				}
			}
			return
		}
	}
}

func (sc *ShareController) readNetworkSettings(ctx context.Context) (protocol.NetworkSettings, bool) {
	out, err := sc.controller.Do(ctx, protocol.Command{Kind: "read_network_settings"})
	if err != nil || out.Kind != "network_settings" {
		return protocol.NetworkSettings{}, false
	}
	return decodeValue[protocol.NetworkSettings](out.Data)
}

func (sc *ShareController) listPresets(ctx context.Context, refresh bool) (protocol.NetworkListing, bool) {
	out, err := sc.controller.Do(ctx, protocol.Command{
		Kind: "list_network_presets",
		Data: protocol.CommandListNetworkPresetsPayload{Refresh: refresh},
	})
	if err != nil || out.Kind != "network_presets" {
		return protocol.NetworkListing{}, false
	}
	return decodeValue[protocol.NetworkListing](out.Data)
}

func (sc *ShareController) probeSelection(ctx context.Context, sel protocol.NetworkSelection) *uint64 {
	out, err := sc.controller.Do(ctx, protocol.Command{
		Kind: "probe_network",
		Data: protocol.CommandProbeNetworkPayload{Selection: sel},
	})
	if err != nil || out.Kind != "network_latency" {
		return nil
	}
	latency, ok := decodeValue[protocol.NetworkLatency](out.Data)
	if !ok {
		return nil
	}
	return latency.Millis
}

func decodeValue[T any](raw any) (T, bool) {
	switch typed := raw.(type) {
	case T:
		return typed, true
	case *T:
		if typed != nil {
			return *typed, true
		}
	}
	var zero T
	encoded, err := json.Marshal(raw)
	if err != nil {
		return zero, false
	}
	if err := json.Unmarshal(encoded, &zero); err != nil {
		return zero, false
	}
	return zero, true
}
