//go:build !mygo1

package composer

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

var (
	foldGroups   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6 3l6 6 6-6M6 21l6-6 6 6"/></svg>`))
	unfoldGroups = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6 9l6-6 6 6M6 15l6 6 6-6"/></svg>`))
)

type overviewScopeKey struct{}

// The host and contributed sections share a command only while building this
// panel. Each section owns its disclosure, including across contact changes.
func overviewScope(c *ui.Context) **OverviewState {
	return ui.Local(c.Root(), overviewScopeKey{}, func() *OverviewState { return nil })
}

func (s *OverviewState) buildGroups(c *ui.Context, build func()) {
	scope := overviewScope(c)
	previous, hadGroups, wasOpen := *scope, s.hasGroups, s.anyOpen
	*scope = s
	s.hasGroups, s.anyOpen = false, false
	build()
	*scope = previous
	s.foldCommand = nil
	if hadGroups != s.hasGroups || wasOpen != s.anyOpen {
		c.Invalidate()
	}
}

// GroupButton controls the active overview's sections from its tab strip.
func (s *OverviewState) GroupButton(c *ui.Context) {
	if !s.hasGroups {
		return
	}
	icon, key := foldGroups, "chat_assets_fold_all"
	if !s.anyOpen {
		icon, key = unfoldGroups, "chat_assets_unfold_all"
	}
	kit.IconButton(c.Key("toggle-groups"), icon, i18n.T(c, key), 28, false).OnClick(func() {
		s.foldCommand = new(!s.anyOpen)
	})
}

// A folded section previews at most three sources, regardless of inventory size.
func sourceStack(c *ui.Context, o *Overview) {
	n := min(3, len(o.Sources))
	if n == 0 {
		return
	}
	ui.Box(c.Key("source-stack")).Size(float32(33+25*(n-1)), 26).Shrink(0).Children(func() {
		for i, a := range o.Sources[:n] {
			tile := ui.Box(c.Key(a.ID)).Absolute().Left(float32(25*i)).Size(33, 26).Radius(6).Border(2, theme.Of(c).Background)
			overviewThumbnail(c, o, a, tile)
		}
	})
}
