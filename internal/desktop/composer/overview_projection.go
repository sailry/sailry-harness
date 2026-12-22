package composer

import (
	"reflect"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
)

// The transcript, clock and context meter publish much more often than the
// docked inventory. Keep its scroll view and pressed rows until their content
// changes. Callbacks read the current Overview, not a captured publication.
func (s *OverviewState) panelBody(o *Overview) func() {
	type header struct {
		local                                       uint64
		custom, hasProject                          bool
		session, active, loading, failed, more      bool
		load, child, asset, source, change, thumb   bool
		title, model, permission, name, icon, color string
		status                                      conversation.RunStatus
		added, removed, files                       int
	}
	var old header
	var children []OverviewChild
	var steps []conversation.Step
	var changes []OverviewChange
	var recent []ChangedFile
	var output, sources []OverviewAsset
	var citations []conversation.Citation
	var generation uint64
	memo := ui.NewMemo(func() uint64 {
		s.observeOverview()
		h := header{local: s.localRevision, custom: o.CustomBody != nil, hasProject: o.project != nil, session: o.Session, active: o.Active, loading: o.Loading, failed: o.Failed, more: o.More,
			load: o.Load != nil, child: o.OpenChild != nil, asset: o.OpenAsset != nil, source: o.OpenSource != nil, change: o.OpenChange != nil, thumb: o.ResolveThumbnail != nil,
			title: o.sessionName, model: o.model, permission: o.permission, status: o.Status}
		if pr := o.project; pr != nil {
			h.name, h.icon, h.color = pr.Name, pr.Icon, pr.Color
		}
		var files []ChangedFile
		if g := o.GitChanges; g != nil {
			h.added, h.removed, h.files = g.Added, g.Removed, g.Files
			files = g.Recent
		}
		if generation != 0 && o.CustomBody == nil && h == old && slices.Equal(children, o.Children) && slices.Equal(steps, o.Steps) && slices.Equal(changes, o.Changes) && slices.Equal(recent, files) && slices.Equal(sources, o.Sources) && slices.Equal(output, o.Output) && slices.Equal(citations, o.Citations) {
			return generation
		}
		generation++
		old = h
		children, steps, changes = slices.Clone(o.Children), slices.Clone(o.Steps), slices.Clone(o.Changes)
		recent, sources, output, citations = slices.Clone(files), slices.Clone(o.Sources), slices.Clone(o.Output), slices.Clone(o.Citations)
		return generation
	})
	return func() { memo.Get() }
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
