//go:build !mygo1

package i18n

import "github.com/egoist/mygo/ui"

type catalogKey struct{}

func windowCatalog(c *ui.Context, bind *Catalog) *Catalog {
	bound := ui.Local(c.Root(), catalogKey{}, func() *Catalog { return shared })
	if bound == nil {
		return shared
	}
	if bind != nil {
		*bound = bind
	}
	return *bound
}
