package composer

import (
	"reflect"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
)

// The header and transcript republish the same mutable Overview. Bind each
// consumer to the fields it displays and read actions from the current model.
func overviewValue[T comparable](s *OverviewState, read func() T) func() T {
	return ui.NewMemo(func() T {
		s.observeOverview()
		return read()
	}).Get
}

// Keep an owned snapshot: in-place edits must reach For, but a clock tick
// or a fresh copy with identical rows need not reconcile any list.
func overviewList[T comparable](s *OverviewState, read func() []T) func() []T {
	var snapshot *[]T
	current := overviewValue(s, func() *[]T {
		next := read()
		if snapshot == nil || !slices.Equal(*snapshot, next) {
			snapshot = new(slices.Clone(next))
		}
		return snapshot
	})
	return func() []T { return *current() }
}

func (s *OverviewState) identity(c *ui.Context, o *Overview) {
	type identity struct {
		title, model, permission, name, icon, color string
		project                                     bool
	}
	value := overviewValue(s, func() identity {
		v := identity{title: o.sessionName, model: o.model, permission: o.permission}
		if pr := o.project; pr != nil {
			v.project, v.name, v.icon, v.color = true, pr.Name, pr.Icon, pr.Color
		}
		return v
	})
	ui.Dynamic(func() {
		if value().title != "" {
			o.sessionInfo(c)
		}
	})
}

// The disclosure uses current occupancy and only the last request's breakdown.
// A host may mutate counts in place or copy identical stats on every update.
func (s *OverviewState) panelUsage(o *Overview) *ui.Memo[*conversation.ContextStats] {
	copyCount := func(n *uint64) *uint64 {
		if n == nil {
			return nil
		}
		return new(*n)
	}
	return ui.NewMemoFunc(func() *conversation.ContextStats {
		s.observeOverview()
		u := o.Usage
		if u == nil || u.Tokens == nil {
			return nil
		}
		snapshot := &conversation.ContextStats{Tokens: copyCount(u.Tokens), Limit: u.Limit, Estimated: u.Estimated, Model: u.Model}
		if len(u.Steps) > 0 {
			last := u.Steps[len(u.Steps)-1]
			parts := slices.Clone(last.Parts)
			for i := range parts {
				parts[i].Tokens = copyCount(parts[i].Tokens)
			}
			snapshot.Steps = []conversation.ContextStep{{Tokens: copyCount(last.Tokens), Limit: last.Limit, Estimated: last.Estimated, Model: last.Model, Parts: parts}}
		}
		return snapshot
	}, func(a, b *conversation.ContextStats) bool { return reflect.DeepEqual(a, b) })
}
