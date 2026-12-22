package settings

import (
	"slices"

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
	var snapshot *[]kit.TreemapGroup
	memory := ObserveValue(m, func() *[]kit.TreemapGroup {
		if snapshot == nil || !slices.EqualFunc(*snapshot, m.Memory, func(a, b kit.TreemapGroup) bool {
			return a.ID == b.ID && a.Label == b.Label && a.Detail == b.Detail && slices.Equal(a.Items, b.Items)
		}) {
			groups := slices.Clone(m.Memory)
			for i := range groups {
				groups[i].Items = slices.Clone(groups[i].Items)
			}
			snapshot = &groups
		}
		return snapshot
	})
	visible := ui.NewMemo(func() bool { return len(*memory()) != 0 })
	ui.Dynamic(func() {
		if !visible.Get() {
			return
		}
		kit.Group(c, "memory", i18n.T(c, "settings_ram"), "", nil, func() {
			kit.Treemap(c, "memory-map", func() []kit.TreemapGroup { return *memory() }, kit.TreemapOptions{})
		})
	})
}
