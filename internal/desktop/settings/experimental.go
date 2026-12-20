package settings

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// experimental holds the sidebar's performance indicator and this
// Desktop's memory map. Developer demo and acceptance runs are started from
// the command line.
func experimental(c *ui.Context, m *Model) {
	if !m.HideHosts && !m.HideDeviceMetrics {
		kit.Group(c, "experimental", "", "", nil, func() {
			kit.Card(c, func() {
				kit.SwitchRow(c, "metrics", i18n.T(c, "settings_sidebar_metrics"), "", bind(&m.SidebarMetrics, m.PreferenceChanged))
			})
		})
	}
	ui.Dynamic(func() {
		m.observe()
		if len(m.Memory) == 0 {
			return
		}
		kit.Group(c, "memory", i18n.T(c, "settings_ram"), "", nil, func() {
			kit.Treemap(c, "memory-map", m.Memory, kit.TreemapOptions{})
		})
	})
}
