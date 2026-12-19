//go:build mygo1

package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type NavigationTab struct {
	ID, Label, CloseLabel            string
	Icon                             *ui.SVG
	Closable, CloseDisabled, Loading bool
	// Dot, when set, follows the title with a status dot, as
	// a session's tab: DotRest a small dim dot, DotInfo the dot of
	// something new.
	Dot NavigationDot
	// Preview sets the title in italics: the tab passes, the next one
	// opened taking its place, until a double click (Keep) keeps it, as a
	// terminal's does.
	Preview bool
}

// NavigationDot is the status dot at the end of a tab.
type NavigationDot int

const (
	NoDot NavigationDot = iota
	DotRest
	DotInfo
	DotWaiting
)

type NavigationTabsProps struct {
	Selected, CloseLabel string
	MaxWidth             float32
	Disabled             bool
	Select, Close        func(string)
	// Keep hears a double click on a tab.
	Keep func(string)
	// Move places the dragged tab before or after the target tab.
	Move func(id, target string, after bool)
}

type navigationTabDrag struct {
	strip *ui.ScrollState
	id    string
}

func NavigationTabs(c *ui.Context, tabs []NavigationTab, props NavigationTabsProps) ui.Element {
	width := props.MaxWidth
	if width == 0 {
		width = 240
	}
	// The tabs scroll sideways without a bar, by a touchpad or by a mouse
	// wheel, whose turns move them left and right.
	scroll := ui.Row().Style(s.Width(s.Fill), s.Overflow(s.ScrollX)).Scrollbars(false)
	at := ui.NewScrollState()
	size := scroll.Size()
	tabWidth := func() float32 {
		if w := size.Get().Width; w > 0 {
			return min(width, w)
		}
		return width
	}
	scroll.TrackScroll(at).OnScroll(func(ev ui.ScrollEvent) bool {
		if ev.DX != 0 || ev.DY == 0 || at.MaxX() <= 0 {
			return false
		}
		x := min(max(at.X()+ev.DY, 0), at.MaxX())
		if x == at.X() {
			return false
		}
		at.ScrollTo(x, 0)
		return true
	})
	return scroll.Children(func() {
		ui.Row().Style(s.Gap(StripGap), s.Align(s.Center), s.Shrink(0)).Children(func() {
			for index, tab := range tabs {
				active := tab.ID == props.Selected
				if index > 0 {
					StripDivider(c, "divider-"+tab.ID)
				}
				button, hovered := stripTab(c, tab.ID, tab.Label, active, tabWidth)
				if props.Move != nil && !props.Disabled {
					navigationTabReorder(c, button, navigationTabDrag{at, tab.ID}, props.Move)
				}
				label := tab.CloseLabel
				if label == "" {
					label = props.CloseLabel
				}
				var close func()
				if tab.Closable && !tab.CloseDisabled && props.Close != nil {
					close = func() { props.Close(tab.ID) }
					if !props.Disabled && label != "" {
						button.ContextMenu(func(m *ui.Menu) {
							m.Item(label).OnClick(close)
						})
					}
				}
				Tooltip(c, button, tab.Label)
				button.Disabled(props.Disabled)
				if tab.Preview {
					button.Style(s.Italic(true))
				}
				if tab.Dot == NoDot || tab.Loading {
					button = StripTabBody(c, button, tab.Icon, tab.Label, active, hovered, tab.Loading, label, close)
				} else {
					dot := tab.Dot
					button = StripTabBodyWith(c, button, tab.Icon, func() { navigationDot(c, dot) }, tab.Label, hovered, label, close)
				}
				if props.Select != nil {
					button.OnClick(func() { props.Select(tab.ID) })
				}
				if props.Keep != nil && !props.Disabled {
					button.OnPointer(func(ev ui.PointerEvent) {
						if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 {
							props.Keep(tab.ID)
						}
					})
				}
			}
		})
	})
}

func navigationTabReorder(c *ui.Context, b ui.Element, tab navigationTabDrag, move func(string, string, bool)) {
	dragging := ui.NewSignal(false)
	b.Drag(tab).OnDragging(dragging.Set).Style(s.When(dragging, s.Opacity(.5)))
	valid := func(v navigationTabDrag) bool { return v.strip == tab.strip && v.id != tab.id }
	after := func(at ui.Point) bool {
		r := b.Bounds()
		return at.X >= r.X+r.W/2
	}
	var over, right bool
	b.OnDrop(func(v navigationTabDrag, at ui.Point) {
		if valid(v) {
			move(v.id, tab.id, after(at))
		}
	})
	b.OnDragOver(func(v navigationTabDrag, in bool) {
		over = in && valid(v)
		b.Repaint()
	})
	b.OnDragMove(func(v navigationTabDrag, at ui.Point) {
		right = after(at)
		b.Repaint()
	})
	b.DrawOver(func(pt *ui.Painter, r ui.Rect) {
		if !over {
			return
		}
		if right {
			r.X += r.W - 2
		}
		pt.Fill(ui.Rect{X: r.X, Y: r.Y + 4, W: 2, H: r.H - 8}, theme.Of(c).Primary, 1)
	})
}

// navigationDot is a tab's status dot in the slot a session's tab gives its
// mark (sidebar.StatusMark): at rest a small dim dot, else the 8 DIP dot.
func navigationDot(c *ui.Context, dot NavigationDot) {
	ui.Box().Style(s.Size(12), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		if dot == DotInfo || dot == DotWaiting {
			tone := Info
			if dot == DotWaiting {
				tone = Caution
			}
			ui.Box().Style(s.Size(8), s.Shrink(0), s.Radius(4), s.Background(func() s.Color { return tone.color(theme.Of(c)) }))
			return
		}
		ui.Box().Style(s.Size(6), s.Shrink(0), s.Radius(3), s.Background(func() s.Color { return theme.Of(c).MutedForeground.Alpha(0.45) }))
	})
}
