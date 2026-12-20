package i18n

import "github.com/egoist/mygo/ui"

// Accessed on the UI thread. Only the root Bind owns the signal; a lookup
// from an overlay or a temporary branch must not own its cleanup.
var windowCatalogs = make(map[*ui.Context]*ui.Signal[*Catalog])

// A shell's assembly is immutable for the lifetime of its mounted root.
// Locale is still read from Context by T and Lookup. Windows that replace
// catalogs in place use Bind instead and subscribe to its signal.
var assemblies = make(map[*ui.Context]*Catalog)

func BindAssembly(c *ui.Context, catalog *Catalog) {
	assemblies[c] = catalog
	ui.OnCleanup(func() { delete(assemblies, c) })
}

func windowCatalog(c *ui.Context, bind *Catalog) *Catalog {
	bound := windowCatalogs[c]
	if bind == nil {
		if bound == nil {
			if catalog := assemblies[c]; catalog != nil {
				return catalog
			}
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
