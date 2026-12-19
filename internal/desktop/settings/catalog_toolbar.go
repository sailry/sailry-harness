//go:build !mygo1

package settings

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// CatalogToolbar keeps the filter on the left and actions together on the right.
func CatalogToolbar(c *ui.Context, filter, actions func()) {
	ui.Row(c.Key("toolbar")).FillWidth().Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
		filter()
		ui.Row(c.Key("actions")).Grow(1).MinWidth(248).MaxWidthPercent(100).Wrap().Justify(ui.End).AlignItems(ui.Center).Gap(8).Children(actions)
	})
}

// EnabledFilter selects which installed plugins or skills to display.
type EnabledFilter struct{ tab int }

func (f *EnabledFilter) Tabs(c *ui.Context, label string) {
	options := []string{i18n.T(c, "settings_filter_all"), i18n.T(c, "settings_filter_enabled"), i18n.T(c, "settings_filter_disabled")}
	kit.Segmented(c, "filter", &f.tab, options, kit.SegmentedProps{}).Label(label)
}

func (f EnabledFilter) Matches(enabled bool) bool {
	return f.tab == 0 || f.tab == 1 && enabled || f.tab == 2 && !enabled
}
