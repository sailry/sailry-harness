//go:build mygo1

package settings

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// CatalogToolbar keeps the filter on the left and actions together on the right.
func CatalogToolbar(c *ui.Context, filter, actions func()) {
	ui.Row().Key("toolbar").Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(8)).Children(func() {
		filter()
		ui.Row().Key("actions").Style(style.Grow(1), style.MinWidth(248), style.MaxWidth(style.Percent(100)), style.Wrap(true), style.Justify(style.End), style.Align(style.Center), style.Gap(8)).Children(actions)
	})
}

// EnabledFilter selects which installed plugins or skills to display.
type EnabledFilter struct{ tab int }

func (f *EnabledFilter) Tabs(c *ui.Context, label string, changed ...func()) {
	options := []string{i18n.T(c, "settings_filter_all"), i18n.T(c, "settings_filter_enabled"), i18n.T(c, "settings_filter_disabled")}
	kit.Segmented(c, "filter", bind(&f.tab, changed...), options, kit.SegmentedProps{}).Label(label)
}

func (f EnabledFilter) Matches(enabled bool) bool {
	return f.tab == 0 || f.tab == 1 && enabled || f.tab == 2 && !enabled
}
