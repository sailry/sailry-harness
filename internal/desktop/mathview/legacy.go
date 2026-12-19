//go:build !mygo1

package mathview

import (
	"github.com/caelyreth/untie"
	untiemygo "github.com/caelyreth/untie/contrib/mygo"
	"github.com/egoist/mygo/ui"
)

type Renderer = untiemygo.Renderer

func New(fonts *untie.FontSet, entries int) (*Renderer, error) {
	return untiemygo.New(fonts, untiemygo.Options{CacheEntries: entries})
}

func Display(c *ui.Context, r *Renderer, source string) {
	if r == nil {
		ui.Text(c, source)
		return
	}
	r.DisplayMath(c, source)
}
