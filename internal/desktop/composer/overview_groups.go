package composer

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

var (
	foldGroups   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6 3l6 6 6-6M6 21l6-6 6 6"/></svg>`))
	unfoldGroups = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6 9l6-6 6 6M6 15l6 6 6-6"/></svg>`))
)

// Standard sections are registered before their content arrives. Only
// populated groups participate in the tab strip's fold/unfold action.
type overviewGroup struct {
	open    *ui.Signal[bool]
	visible func() bool
}

func (s *OverviewState) registerGroup(open *ui.Signal[bool], visible func() bool) {
	if s.foldCommand != nil && ui.Untrack(visible) {
		open.OwnedWrite().Set(*s.foldCommand)
	}
	s.registering = append(s.registering, overviewGroup{open, visible})
}

// Like kit overlays, scope is local to the current window and only lives
// during the synchronous build of a panel (including contributed groups).
type overviewScope struct {
	owner     *OverviewState
	delegated bool
}

var overviewScopes = make(map[*ui.Context]*overviewScope)

// OverviewGroups captures a custom panel's group registry. Use the returned
// function inside the binding that owns the section list. This releases the
// previous fold controls when that list changes, even if the panel stays put.
func OverviewGroups(c *ui.Context) func(func()) {
	if scope := overviewScopes[c]; scope != nil {
		scope.delegated = true
		return func(build func()) { scope.owner.buildGroups(c, build) }
	}
	return func(build func()) { build() }
}

// RegisterOverviewGroup binds an existing disclosure to the host's fold
// action inside OverviewGroups. Keyed panels can update membership without
// rebuilding the controls they already display.
func RegisterOverviewGroup(c *ui.Context, open *ui.Signal[bool]) {
	if scope := overviewScopes[c]; scope != nil && !scope.delegated {
		scope.owner.registerGroup(open, func() bool { return true })
	}
}

func (s *OverviewState) buildGroups(c *ui.Context, build func()) {
	previous := overviewScopes[c]
	scope := &overviewScope{owner: s}
	overviewScopes[c] = scope
	defer func() {
		if previous == nil {
			delete(overviewScopes, c)
		} else {
			overviewScopes[c] = previous
		}
	}()
	s.registering = nil
	s.hasGroups, s.anyOpen = false, false
	build()
	if scope.delegated {
		return
	}
	s.foldCommand = nil
	groups := s.registering
	s.registering = nil
	detail := s.detailID != ""
	if s.groupStatus == nil {
		s.groupStatus = ui.NewSignal(0).OwnedWrite()
	}
	update := func() {
		s.hasGroups, s.anyOpen = detail, detail
		s.groups = s.groups[:0]
		for _, group := range groups {
			if !group.visible() {
				continue
			}
			s.groups = append(s.groups, group.open)
			s.hasGroups = true
			if group.open.Get() {
				s.anyOpen = true
			}
		}
		status := 0
		if s.hasGroups {
			status = 1
		}
		if s.anyOpen {
			status = 2
		}
		s.groupStatus.Set(status)
	}
	if len(groups) == 0 {
		update()
		return
	}
	ui.Effect(update)
}

// GroupButton controls the active overview's sections from its tab strip.
func (s *OverviewState) GroupButton(c *ui.Context) {
	if s.groupStatus == nil {
		s.groupStatus = ui.NewSignal(0).OwnedWrite()
	}
	ui.Dynamic(func() {
		status := s.groupStatus.Get()
		if status == 0 {
			return
		}
		icon, key := foldGroups, "chat_assets_fold_all"
		if status == 1 {
			icon, key = unfoldGroups, "chat_assets_unfold_all"
		}
		kit.IconButton(c, icon, i18n.T(c, key), 28, false).Key("toggle-groups").OnClick(func() {
			if s.detailID != "" {
				s.foldCommand = new(false)
				s.Refresh()
				return
			}
			for _, open := range s.groups {
				open.Set(status == 1)
			}
		})
	})
}

// A folded section previews at most three sources, regardless of inventory size.
func (s *OverviewState) sourceStack(c *ui.Context, o *Overview) {
	n := min(3, len(o.Sources))
	if n == 0 {
		return
	}
	ui.Box().Key("source-stack").Style(style.Width(float32(33+25*(n-1))), style.Height(26), style.Shrink(0)).Children(func() {
		for i, a := range o.Sources[:n] {
			tile := ui.Box().Key(a.ID).Style(style.Position(style.Absolute), style.Left(float32(25*i)), style.Width(33), style.Height(26), style.Radius(6), style.BorderWidth(2), style.BorderColor(theme.Of(c).Background))
			s.overviewThumbnail(c, o, a, tile)
		}
	})
}
