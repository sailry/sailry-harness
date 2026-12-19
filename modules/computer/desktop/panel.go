//go:build !mygo1

package desktop

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

const (
	computerMinZoom   = float32(1.0)
	computerMaxZoom   = float32(4.0)
	computerWheelRate = 0.008
)

func computerPanelTitle(s *panel.State, _ panel.Tab) string {
	if s == nil || s.ComputerActions == nil || s.ComputerActions.State == nil {
		return ""
	}
	return strings.TrimSpace(s.ComputerActions.State().SelectedApp)
}

func computerPanelBusy(s *panel.State, _ panel.Tab) bool {
	if s == nil || s.ComputerActions == nil || s.ComputerActions.State == nil {
		return false
	}
	return s.ComputerActions.State().AIActive
}

func currentComputerTarget(act *panel.ComputerActions, snap panel.ComputerSnapshot) bool {
	return act.Current == nil || act.Current(snap.Generation)
}

func computerPanelTabMenu(c *ui.Context, m *ui.Menu, s *panel.State, _ panel.Tab) {
	if s == nil || s.ComputerActions == nil || s.ComputerActions.State == nil {
		return
	}
	act := s.ComputerActions
	snap := act.State()
	t := func(key string) string { return i18n.T(c, key) }

	if len(snap.Windows) > 0 {
		for _, option := range computerWindowOptions(snap.Windows) {
			if m.Item(option.Label).Checked(option.Value == snap.SelectedWindowID).Chosen() && act.SelectWindow != nil && currentComputerTarget(act, snap) {
				act.SelectWindow(option.Value)
			}
		}
		m.Separator()
	}
	if act.RefreshWindows != nil {
		if m.Item(t("computer_panel_refresh")).Chosen() && currentComputerTarget(act, snap) {
			act.RefreshWindows()
		}
	}
	if act.FocusWindow != nil && snap.SelectedWindowID != "" && currentComputerTarget(act, snap) {
		if m.Item(t("computer_panel_take_over")).Chosen() {
			act.FocusWindow()
		}
	}
	m.Separator()
}

// Keep the quick picker and the tab menu consistent. Never merge distinct
// targets just because the OS returned the same app or window title.
func computerWindowOptions(windows []panel.ComputerWindow) []kit.SelectOption {
	apps := make(map[string]int)
	for _, w := range windows {
		apps[strings.ToLower(strings.TrimSpace(w.App))]++
	}
	options := make([]kit.SelectOption, 0, len(windows))
	seen := make(map[string]bool)
	counts := make(map[string]int)
	for _, w := range windows {
		if w.ID == "" || seen[w.ID] {
			continue
		}
		seen[w.ID] = true
		label := formatWindowMenuLabel(w, apps[strings.ToLower(strings.TrimSpace(w.App))] > 1)
		counts[label]++
		options = append(options, kit.SelectOption{Value: w.ID, Label: label})
	}
	ordinal := make(map[string]int)
	for i, option := range options {
		if counts[option.Label] > 1 {
			ordinal[option.Label]++
			options[i].Label = fmt.Sprintf("%s (%d)", option.Label, ordinal[option.Label])
		}
	}
	return options
}

func formatWindowMenuLabel(w panel.ComputerWindow, showTitle bool) string {
	app := strings.TrimSpace(w.App)
	title := strings.TrimSpace(w.Title)
	if showTitle && app != "" && title != "" && !strings.EqualFold(app, title) {
		return app + " — " + title
	}
	if app != "" {
		return app
	}
	if title != "" {
		return title
	}
	return w.ID
}

func renderComputerPanel(c *ui.Context, s *panel.State, _ panel.Tab) {
	t := func(key string) string { return i18n.T(c, key) }
	if s == nil || s.ComputerActions == nil || s.ComputerActions.State == nil {
		kit.Result(c, kit.ResultProps{
			Icon:     icons.Monitor,
			Title:    t("computer_panel_unavailable_title"),
			SubTitle: t("computer_helper_unavailable"),
		})
		return
	}
	act := s.ComputerActions
	snap := act.State()

	if !snap.Local {
		kit.Result(c, kit.ResultProps{
			Icon:     icons.Monitor,
			Title:    t("computer_panel_remote_title"),
			SubTitle: t("computer_panel_remote_desc"),
		})
		return
	}
	if !snap.Available {
		kit.Result(c, kit.ResultProps{
			Icon:     icons.Monitor,
			Title:    t("computer_panel_unavailable_title"),
			SubTitle: t("computer_helper_unavailable"),
		})
		return
	}
	if !snap.Enabled {
		kit.Result(c, kit.ResultProps{
			Icon:     icons.Monitor,
			Title:    t("computer_panel_disabled_title"),
			SubTitle: t("computer_panel_disabled_desc"),
			Extra:    openComputerSettingsButton(c, t("computer_panel_open_settings"), act.OpenSettings),
		})
		return
	}
	if snap.NeedsScreenPermission {
		kit.Result(c, kit.ResultProps{
			Icon:     icons.ShieldAlert,
			Title:    t("computer_panel_permission_title"),
			SubTitle: t("computer_panel_permission_desc"),
			Extra:    openComputerSettingsButton(c, t("computer_panel_open_settings"), act.OpenSettings),
		})
		return
	}

	p := theme.Of(c)
	view := &s.ComputerView
	if view.Zoom < computerMinZoom || (snap.SelectedWindowID != "" && view.WindowID != snap.SelectedWindowID) {
		view.Zoom = computerMinZoom
		view.PanX = 0
		view.PanY = 0
		view.DragDist = 0
		view.WindowID = snap.SelectedWindowID
	}

	ui.Column(c.Key("computer-panel")).Fill().MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		renderComputerCanvas(c, p, t, snap, act, view)
		renderComputerControls(c, p, t, snap, act, view)
	})
}

func openComputerSettingsButton(c *ui.Context, label string, onOpen func()) func() {
	if onOpen == nil {
		return nil
	}
	return func() {
		kit.Secondary(c.Key("open-computer-settings"), label).Height(30).OnClick(onOpen)
	}
}

func renderComputerCanvas(c *ui.Context, p *theme.Palette, t func(string) string, snap panel.ComputerSnapshot, act *panel.ComputerActions, v *panel.ComputerCanvasView) {
	canvas := ui.Box(c.Key("computer-canvas")).Fill().MinHeight(0).MinWidth(0).Clip()

	if snap.Frame == nil {
		message := ""
		switch {
		case snap.WindowGone:
			message = t("computer_panel_window_gone")
		case snap.FrameError != "":
			message = t("computer_panel_preview_failed")
		case snap.Listing || snap.SelectedWindowID != "" || snap.SelectedApp != "":
			message = t("computer_panel_waiting_title")
		case len(snap.Windows) == 0:
			message = t("computer_panel_empty")
		}
		canvas.Center().Children(func() {
			ui.Column(c.Key("window-picker")).FillWidth().MaxWidth(300).Padding(16).Gap(14).AlignItems(ui.Center).Children(func() {
				if message != "" {
					ui.Text(c, message).FontSize(kit.RowFont).TextColor(p.SecondaryInk())
				}
				ui.Row(c.Key("window-actions")).FillWidth().Justify(ui.Center).AlignItems(ui.Center).Gap(6).Children(func() {
					if len(snap.Windows) > 0 && act.SelectWindow != nil {
						label := t("computer_panel_pick")
						chosen := ""
						trigger, changed := kit.SelectField(c.Key("window-select"), "computer-window", &chosen, kit.SelectProps{
							Label: label, Placeholder: label, Options: computerWindowOptions(snap.Windows),
						})
						trigger.Grow(1).MinWidth(0)
						if changed && currentComputerTarget(act, snap) {
							act.SelectWindow(chosen)
						}
					}
					if act.RefreshWindows != nil {
						kit.IconButton(c.Key("refresh-windows"), icons.RotateCw, t("computer_panel_refresh"), 32, false).Disabled(snap.Listing).OnClick(func() {
							if currentComputerTarget(act, snap) {
								act.RefreshWindows()
							}
						})
					}
				})
			})
		})
		return
	}

	bounds := canvas.Bounds()
	canvas.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputScroll:
			if ev.DY == 0 {
				return false
			}
			zoomCanvas(v, float32(math.Exp(float64(-ev.DY*computerWheelRate))), bounds, snap.FrameWidth, snap.FrameHeight)
			return true
		case ui.InputZoom:
			if ev.Scale <= 0 {
				return false
			}
			zoomCanvas(v, ev.Scale, bounds, snap.FrameWidth, snap.FrameHeight)
			return true
		default:
			return false
		}
	})

	if dx, dy, ok := canvas.Dragged(); ok && (dx != 0 || dy != 0) && v.Zoom > computerMinZoom+0.001 {
		v.DragDist += float32(math.Hypot(float64(dx), float64(dy)))
		v.PanX += dx
		v.PanY += dy
		clampCanvasPan(v, bounds, snap.FrameWidth, snap.FrameHeight)
	}

	canvas.Cursor(ui.CursorPointer).
		OnClick(func() {
			if v.DragDist > 4 {
				v.DragDist = 0
				return
			}
			v.DragDist = 0
			if act.ClickAt == nil || !currentComputerTarget(act, snap) {
				return
			}
			px, py, ok := canvas.PointerPosition()
			if !ok {
				return
			}
			nx, ny, inside := canvasClickNorm(bounds, snap.FrameWidth, snap.FrameHeight, v.Zoom, v.PanX, v.PanY, px, py)
			if inside {
				act.ClickAt(nx, ny)
			}
		}).
		Draw(func(pt *ui.Painter, r ui.Rect) {
			imgRect := zoomedImageRect(r, snap.FrameWidth, snap.FrameHeight, v.Zoom, v.PanX, v.PanY)
			if imgRect.W > 0 && imgRect.H > 0 {
				pt.Image(snap.Frame, imgRect, ui.Contain)
			}
		}).
		DrawOver(func(pt *ui.Painter, r ui.Rect) {
			if snap.AIPaused {
				pt.Stroke(r, p.Warning, 0, 1.5)
			} else if !snap.ActionPulseAt.IsZero() {
				kit.BorderBeamSweep(pt, r, 0, snap.ActionPulseAt, p.Dark)
			}
			if !snap.HighlightUntil.IsZero() && pt.Now().Before(snap.HighlightUntil) {
				imgRect := zoomedImageRect(r, snap.FrameWidth, snap.FrameHeight, v.Zoom, v.PanX, v.PanY)
				if imgRect.W > 0 && imgRect.H > 0 {
					cx := imgRect.X + snap.HighlightX*imgRect.W
					cy := imgRect.Y + snap.HighlightY*imgRect.H
					ringColor := p.Primary
					if snap.HighlightUser {
						ringColor = p.Success
					}
					const outerR = float32(14)
					const innerR = float32(5)
					pt.Fill(ui.Rect{X: cx - outerR, Y: cy - outerR, W: outerR * 2, H: outerR * 2}, ringColor.Alpha(0.28), outerR)
					pt.Fill(ui.Rect{X: cx - innerR, Y: cy - innerR, W: innerR * 2, H: innerR * 2}, ringColor, innerR)
					pt.After(60 * time.Millisecond)
				}
			}
		})
}

func renderComputerControls(c *ui.Context, p *theme.Palette, t func(string) string, snap panel.ComputerSnapshot, act *panel.ComputerActions, v *panel.ComputerCanvasView) {
	zoomed := snap.Frame != nil && v.Zoom > computerMinZoom+0.01
	canPause := (snap.AIActive || snap.AIPaused) && act.TogglePause != nil
	if !zoomed && !canPause {
		return
	}
	// Keep the canvas and its pointer coordinates stable as controls appear.
	ui.Row(c.Key("computer-controls")).Absolute().Right(8).Bottom(8).Gap(4).
		AlignItems(ui.Center).Radius(p.RadiusLg).Background(p.Surface).
		Children(func() {
			if zoomed {
				zoomLabel := fmt.Sprintf("%d%%", int(math.Round(float64(v.Zoom*100))))
				kit.Ghost(c.Key("reset-zoom"), zoomLabel, false).Height(24).PaddingX(6).OnClick(func() {
					v.Zoom = computerMinZoom
					v.PanX = 0
					v.PanY = 0
					v.DragDist = 0
				}).Children(func() {
					ui.Text(c, zoomLabel).FontSize(kit.RowFont)
				})
			}

			if canPause {
				pauseIcon := icons.Pause
				pauseLabel := t("computer_panel_pause")
				if snap.AIPaused {
					pauseIcon = icons.Play
					pauseLabel = t("computer_panel_resume")
				}
				kit.IconButton(c.Key("toggle-pause"), pauseIcon, pauseLabel, 24, false).OnClick(func() {
					if currentComputerTarget(act, snap) {
						act.TogglePause()
					}
				})
			}
		})
}

func zoomCanvas(v *panel.ComputerCanvasView, factor float32, bounds ui.Rect, imgW, imgH int) {
	if factor <= 0 || math.IsNaN(float64(factor)) {
		return
	}
	next := v.Zoom * factor
	if next < computerMinZoom {
		next = computerMinZoom
	}
	if next > computerMaxZoom {
		next = computerMaxZoom
	}
	v.Zoom = next
	if v.Zoom <= computerMinZoom+0.001 {
		v.Zoom = computerMinZoom
		v.PanX = 0
		v.PanY = 0
		return
	}
	clampCanvasPan(v, bounds, imgW, imgH)
}

func clampCanvasPan(v *panel.ComputerCanvasView, bounds ui.Rect, imgW, imgH int) {
	fitted := fittedImageRect(bounds, imgW, imgH)
	if fitted.W <= 0 || fitted.H <= 0 {
		v.PanX, v.PanY = 0, 0
		return
	}
	rw, rh := fitted.W*v.Zoom, fitted.H*v.Zoom
	maxX := max((rw-bounds.W)/2, 0)
	maxY := max((rh-bounds.H)/2, 0)
	v.PanX = min(max(v.PanX, -maxX), maxX)
	v.PanY = min(max(v.PanY, -maxY), maxY)
}

// fittedImageRect returns the aspect-ratio-preserved rectangle painted by
// Fit(ui.Contain) inside container bounds.
func fittedImageRect(bounds ui.Rect, imgW, imgH int) ui.Rect {
	if bounds.W <= 0 || bounds.H <= 0 || imgW <= 0 || imgH <= 0 {
		return ui.Rect{}
	}
	scaleX := bounds.W / float32(imgW)
	scaleY := bounds.H / float32(imgH)
	scale := scaleX
	if scaleY < scale {
		scale = scaleY
	}
	w := float32(imgW) * scale
	h := float32(imgH) * scale
	return ui.Rect{
		X: bounds.X + (bounds.W-w)/2,
		Y: bounds.Y + (bounds.H-h)/2,
		W: w,
		H: h,
	}
}

// zoomedImageRect returns the rendered rectangle for the mirrored image after
// applying zoom and pan around the canvas center.
func zoomedImageRect(bounds ui.Rect, imgW, imgH int, zoom, panX, panY float32) ui.Rect {
	fitted := fittedImageRect(bounds, imgW, imgH)
	if fitted.W <= 0 || fitted.H <= 0 {
		return ui.Rect{}
	}
	if zoom < computerMinZoom {
		zoom = computerMinZoom
	}
	rw, rh := fitted.W*zoom, fitted.H*zoom
	return ui.Rect{
		X: bounds.X + (bounds.W-rw)/2 + panX,
		Y: bounds.Y + (bounds.H-rh)/2 + panY,
		W: rw,
		H: rh,
	}
}

// canvasClickNorm maps a window-space pointer position inside bounds to
// normalized [0,1]x[0,1] coordinates within the zoomed/panned image rectangle.
// Returns ok=false when clicking on letterbox margins outside the image.
func canvasClickNorm(bounds ui.Rect, imgW, imgH int, zoom, panX, panY, px, py float32) (nx, ny float64, ok bool) {
	imgRect := zoomedImageRect(bounds, imgW, imgH, zoom, panX, panY)
	if imgRect.W <= 0 || imgRect.H <= 0 {
		return 0, 0, false
	}
	if px < imgRect.X || px > imgRect.X+imgRect.W || py < imgRect.Y || py > imgRect.Y+imgRect.H {
		return 0, 0, false
	}
	return float64((px - imgRect.X) / imgRect.W), float64((py - imgRect.Y) / imgRect.H), true
}
