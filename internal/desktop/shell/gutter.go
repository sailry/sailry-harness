package shell

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Keep the pointer capture alive across layout changes. Measure the drag
// in window coordinates so that movement of the gutter does not feed back.
func (a *App) gutter(c *ui.Context, left bool) {
	key, label := "panel-handle", "details"
	if left {
		key, label = "nav-handle", "sidebar_toggle"
	}
	open := func() float32 {
		f := a.layout()
		if left {
			return f.nav
		}
		return f.details
	}
	ui.Show(func() bool { return open() >= .999 }, func() {
		h := ui.Box().Key(key).Role(ui.RoleSplitter).Label(i18n.T(c, label)).Style(s.MarginX(-1), s.Shrink(0), s.ZIndex(1), s.Cursor(s.CursorResizeEW), s.Justify(s.Center), s.Align(s.Center), s.Dynamic(func() s.Attr { return s.Width(a.layout().gap + 2) }))
		hover, held := ui.NewSignal(false), ui.NewSignal(false)
		var last float32
		var changed bool
		finish := func() {
			held.Set(false)
			if changed {
				changed = false
				a.Notify()
			}
		}
		h.OnHover(hover.Set).OnPointer(func(e ui.PointerEvent) {
			if e.Button != 0 && e.Kind != ui.PointerCancel {
				return
			}
			switch e.Kind {
			case ui.PointerPress:
				last = e.Window.X
				held.Set(e.Clicks != 2)
				if e.Clicks == 2 && a.resizeColumn(left, 0, true) {
					a.Notify()
				}
			case ui.PointerCancel:
				finish()
			case ui.PointerMove, ui.PointerRelease:
				if held.Peek() {
					if a.resizeColumn(left, e.Window.X-last, false) {
						changed = true
						a.columnRevision.Set(a.columnRevision.Peek() + 1)
					}
					last = e.Window.X
					if e.Kind == ui.PointerRelease {
						finish()
					}
				}
			}
		})
		h.Children(func() {
			ui.Show(func() bool { return hover.Get() || held.Get() }, func() {
				ui.Box().Style(s.Width(func() float32 { return 3 / a.layout().zoom }), s.Height(func() float32 { return 36 / a.layout().zoom }), s.Radius(func() float32 { return 2 / a.layout().zoom }), s.Background(func() s.Color { return theme.Of(c).MutedForeground })).PassThrough(true)
			})
		})
	}, func() {
		ui.Box().Key(key+"-gap").Style(s.Width(func() float32 { return a.layout().gap * open() }), s.Shrink(0))
	})
}

func (a *App) resizeColumn(left bool, dx float32, reset bool) bool {
	f := a.geometry.Peek()
	apply := func(width *float32, fallback, delta float32, clamp func(float32) float32) bool {
		start := clamp(*width)
		next := clamp(start + delta*f.zoom)
		if reset {
			next = clamp(fallback)
		} else if start == next {
			return false
		}
		if next == *width {
			return false
		}
		*width = next
		return true
	}
	if left {
		clamp := a.clampNavigation
		if f.showsPanel {
			limit := f.window - RailWidth - MainMin - f.panelW*f.zoom
			clamp = func(v float32) float32 { return min(a.clampNavigation(v), limit) }
		}
		return apply(&a.NavWidth, NavWidth, dx, clamp)
	}
	nav := (f.navWidth*f.nav+f.rail)*f.zoom - RailWidth
	if a.workspaceDetails() || a.wideNativePanel() || a.scopedNativePanelWidth() {
		width := &a.pluginWorkspacePrefs().Width
		clamp := func(v float32) float32 { return a.clampPluginDetails(v, f.window, nav) }
		if !apply(width, a.pluginDetailsDefault, -dx, clamp) {
			return false
		}
		if (a.pluginDetailsWide || a.pluginDetailsRatio > 0) && *width == clamp(0) {
			*width = 0
		}
		return true
	}
	fallback := a.defaultPanelWidth(f.window - RailWidth - nav)
	clamp := func(v float32) float32 { return ClampPanel(v, f.window, nav) }
	if !apply(&a.PanelWidth, fallback, -dx, clamp) {
		return false
	}
	a.panelResized = a.PanelWidth != clamp(fallback)
	if !a.panelResized {
		a.panelAutoWidth = a.PanelWidth
	}
	return true
}
