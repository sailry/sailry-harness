package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type NavigationTab struct {
	ID, Label, CloseLabel            string
	Icon                             *ui.SVG
	Closable, CloseDisabled, Loading bool
	// Dot, when set, leads the tab with a status dot in place of Icon, as
	// a session's tab: DotRest a small dim dot, DotInfo the dot of
	// something new.
	Dot NavigationDot
	// Preview sets the title in italics: the tab passes, the next one
	// opened taking its place, until a double click (Keep) keeps it, as a
	// terminal's does.
	Preview bool
}

// NavigationDot is the status dot that leads a tab.
type NavigationDot int

const (
	NoDot NavigationDot = iota
	DotRest
	DotInfo
)

type NavigationTabsProps struct {
	Selected, CloseLabel string
	MaxWidth             float32
	Disabled             bool
	Select, Close        func(string)
	// Keep hears a double click on a tab.
	Keep func(string)
}

func NavigationTabs(c *ui.Context, tabs []NavigationTab, props NavigationTabsProps) ui.Element {
	width := props.MaxWidth
	if width == 0 {
		width = 240
	}
	// The tabs scroll sideways without a bar, by a touchpad or by a mouse
	// wheel, whose turns move them left and right.
	scroll := ui.ScrollHorizontal(c).FillWidth().Scrollbars(false)
	at := ui.Local(scroll, "navigation-tabs-scroll", func() ui.ScrollState { return ui.ScrollState{} })
	scroll.TrackScroll(at).HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind != ui.InputScroll || ev.DX != 0 || ev.DY == 0 || at.MaxX <= 0 {
			return false
		}
		x := min(max(at.X+ev.DY, 0), at.MaxX)
		if x == at.X {
			return false
		}
		at.X = x
		return true
	})
	return scroll.Children(func() {
		ui.Row(c).Gap(StripGap).AlignItems(ui.Center).Children(func() {
			for index, tab := range tabs {
				active := tab.ID == props.Selected
				if index > 0 {
					StripDivider(c, "divider-"+tab.ID)
				}
				button, hovered := StripTab(c, tab.ID, tab.Label, active, width)
				label := tab.CloseLabel
				if label == "" {
					label = props.CloseLabel
				}
				var close func()
				if tab.Closable && !tab.CloseDisabled && props.Close != nil {
					close = func() { props.Close(tab.ID) }
				}
				button.Disabled(props.Disabled)
				if tab.Preview {
					button.Italic()
				}
				if tab.Dot == NoDot || tab.Loading {
					button = StripTabBody(c, button, tab.Icon, tab.Label, active, hovered, tab.Loading, label, close)
				} else {
					dot := tab.Dot
					button = StripTabBodyWith(c, button, func() { navigationDot(c, dot) }, tab.Label, active, hovered, label, close)
				}
				if props.Select != nil {
					button.OnClick(func() { props.Select(tab.ID) })
				}
				if props.Keep != nil && button.DoubleClicked() {
					props.Keep(tab.ID)
				}
			}
		})
	})
}

// navigationDot is a tab's status dot in the slot a session's tab gives its
// mark (sidebar.StatusMark): at rest a small dim dot, else the 8 DIP dot.
func navigationDot(c *ui.Context, dot NavigationDot) {
	ui.Box(c).Size(12, 12).Shrink(0).Center().Children(func() {
		if dot == DotInfo {
			ui.Box(c).Size(8, 8).Shrink(0).Radius(4).Background(Info.color(theme.Of(c)))
			return
		}
		ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(theme.Of(c).MutedForeground.Alpha(0.45))
	})
}
