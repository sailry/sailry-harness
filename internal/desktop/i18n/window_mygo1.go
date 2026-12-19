//go:build mygo1

package i18n

import "github.com/egoist/mygo/ui"

// Accessed on the UI thread. Only the root Bind owns the signal; a lookup
// from an overlay or a temporary branch must not own its cleanup.
var windowCatalogs = make(map[*ui.Context]*ui.Signal[*Catalog])

func windowCatalog(c *ui.Context, bind *Catalog) *Catalog {
	bound := windowCatalogs[c]
	if bind == nil {
		if bound == nil {
			return shared
		}
		return bound.Get()
	}
	if bound == nil {
		windowCatalogs[c] = ui.NewSignal(bind)
		ui.OnCleanup(func() { delete(windowCatalogs, c) })
	} else {
		bound.Set(bind)
	}
	return bind
}
