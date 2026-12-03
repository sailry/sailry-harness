// Package i18n shares window-local translation catalogs with native pages.
package i18n

import (
	"io/fs"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
)

type Catalog = i18n.Catalog

func New(sources ...fs.FS) *Catalog                   { return i18n.New(sources...) }
func Bind(c *ui.Context, catalog *Catalog)            { i18n.Bind(c, catalog) }
func T(c *ui.Context, key string, args ...any) string { return i18n.T(c, key, args...) }
func In(language, key string, args ...any) string     { return i18n.In(language, key, args...) }

// Ago is how long before now a moment was: just now, then minutes, hours
// or days ago, in the window's language.
func Ago(c *ui.Context, at, now time.Time) string { return i18n.Ago(c, at, now) }
