package controls

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

type NavigationTab = kit.NavigationTab
type NavigationTabsProps = kit.NavigationTabsProps

// NavigationDot is the status dot that leads a tab.
type NavigationDot = kit.NavigationDot

const (
	NoDot      = kit.NoDot
	DotRest    = kit.DotRest
	DotInfo    = kit.DotInfo
	DotWaiting = kit.DotWaiting
)

func NavigationTabs(c *ui.Context, tabs []NavigationTab, props NavigationTabsProps) ui.Element {
	return kit.NavigationTabs(c, tabs, props)
}
