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

func computerPanelTabMenu(c *ui.Context, m *ui.Menu, s *panel.State, _ panel.Tab) {
	if s == nil || s.ComputerActions == nil || s.ComputerActions.State == nil {
		return
	}
	act := s.ComputerActions
	snap := act.State()
	t := func(key string) string { return i18n.T(c, key) }

	if len(snap.Windows) > 0 {
		appCount := map[string]int{}
		for _, w := range snap.Windows {
			appCount[strings.ToLower(strings.TrimSpace(w.App))]++
		}
		for _, w := range snap.Windows {
			w := w
			label := formatWindowMenuLabel(w, appCount[strings.ToLower(strings.TrimSpace(w.App))] > 1)
			if m.Item(label).Checked(w.ID == snap.SelectedWindowID).Chosen() {
				if act.SelectWindow != nil {
					act.SelectWindow(w.ID)
				}
			}
		}
		m.Separator()
	}
	if act.RefreshWindows != nil {
		if m.Item(t("computer_panel_refresh")).Chosen() {
			act.RefreshWindows()
		}
	}
	if act.FocusWindow != nil && (snap.SelectedWindowID != "" || snap.SelectedApp != "") {
		if m.Item(t("computer_panel_take_over")).Chosen() {
			act.FocusWindow()
		}
	}
	m.Separator()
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
		renderComputerStatusBar(c, p, t, snap, act, view)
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
	backdrop := p.Muted.Alpha(0.35)
	canvas := ui.Box(c.Key("computer-canvas")).
		Grow(1).MinHeight(0).FillWidth().
		Background(backdrop).
		Clip().
		AlignItems(ui.Center).Justify(ui.Center)

	if snap.Frame == nil {
		var extra func()
		if len(snap.Windows) > 0 && act.SelectWindow != nil {
			extra = func() {
				ui.Row(c.Key("window-picks")).Gap(6).Justify(ui.Center).Children(func() {
					limit := min(len(snap.Windows), 4)
					for i := 0; i < limit; i++ {
						w := snap.Windows[i]
						label := formatWindowMenuLabel(w, false)
						kit.Secondary(c.Key("pick-"+w.ID), label).Height(28).OnClick(func() {
							act.SelectWindow(w.ID)
						})
					}
				})
			}
		}
		canvas.Children(func() {
			desc := t("computer_panel_waiting_desc")
			if snap.FrameError != "" {
				desc = snap.FrameError
			} else if len(snap.Windows) > 0 && snap.SelectedWindowID == "" {
				desc = t("computer_panel_pick_desc")
			}
			kit.Result(c, kit.ResultProps{
				Icon:     icons.Monitor,
				Title:    t("computer_panel_waiting_title"),
				SubTitle: desc,
				Extra:    extra,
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
			if act.ClickAt == nil {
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

func renderComputerStatusBar(c *ui.Context, p *theme.Palette, t func(string) string, snap panel.ComputerSnapshot, act *panel.ComputerActions, v *panel.ComputerCanvasView) {
	statusText := t("computer_panel_status_ready")
	statusColor := p.MutedForeground
	switch {
	case snap.AIPaused:
		statusText = t("computer_panel_status_paused")
		statusColor = p.Warning
	case snap.AIActive:
		statusText = t("computer_panel_status_running")
		statusColor = p.Primary
	case snap.SelectedApp != "":
		statusText = t("computer_panel_status_hint")
	}

	ui.Row(c.Key("computer-status")).Height(34).Shrink(0).PaddingX(10).Gap(4).
		AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(p.Separator()).
		Children(func() {
			ui.Text(c, statusText).FontSize(kit.RowFont).SingleLine().Grow(1).Shrink(1).MinWidth(0).TextColor(statusColor)

			if v.Zoom > computerMinZoom+0.01 {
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

			if snap.AIActive || snap.AIPaused {
				pauseIcon := icons.Pause
				pauseLabel := t("computer_panel_pause")
				if snap.AIPaused {
					pauseIcon = icons.Play
					pauseLabel = t("computer_panel_resume")
				}
				kit.IconButton(c.Key("toggle-pause"), pauseIcon, pauseLabel, 24, false).OnClick(func() {
					if act.TogglePause != nil {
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
