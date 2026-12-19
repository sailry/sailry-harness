//go:build mygo1

package desktop

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// collections keeps the last usable rows visible during refreshes and outages.
func collections(c *ui.Context, s *settings.State) {
	ui.Dynamic(func() { settings.Title(c, s); renderRows(c, s) })
}

func renderRows(c *ui.Context, s *settings.State) {
	empty := len(s.Collections) == 0
	if empty || s.CollectionsFailed || s.CollectionsPartial {
		result := kit.ResultProps{Card: true, Icon: icons.BookOpen}
		action := "settings_retry"
		switch {
		case s.CollectionsLoading:
			result.Title = i18n.T(c, "knowledge_collections_loading")
		case s.CollectionsFailed:
			result.Status, result.Icon = kit.ResultError, nil
			result.Title = i18n.T(c, "knowledge_collections_failed")
		case s.CollectionsPartial:
			result.Title = i18n.T(c, "knowledge_collections_partial")
		default:
			result.Title = i18n.T(c, "knowledge_collections_empty")
			result.SubTitle = i18n.T(c, "knowledge_collections_hint")
			action = "refresh"
		}
		if !s.CollectionsLoading && s.RefreshCollections != nil {
			result.Extra = func() {
				kit.Secondary(c, i18n.T(c, action)).Key("refresh").OnClick(s.RefreshCollections)
			}
		}
		kit.Result(c, result).Key("collection-status")
		if empty {
			return
		}
	}
	kit.Group(c, "collections", i18n.T(c, "knowledge_collections"), "", nil, func() {
		kit.Card(c, func() {
			for _, x := range s.Collections {
				kit.Entry(c, x.ID, func() { kit.Record(c, settings.ProviderHostLabel(c, s.Model, x.Node, x.Name), collectionState(c, x)) }, nil, func() {
					paused := x.State == viewmodel.KnowledgePaused
					icon, label := icons.Pause, "knowledge_pause"
					if paused {
						icon, label = icons.Play, "knowledge_resume"
					}
					kit.Action(c, icon, i18n.T(c, label), x.Busy || x.ReadOnly).Key("pause").OnClick(func() {
						s.RunModelAction(c, func(a *settings.ModelActions) { a.CollectionPause(x.ID, !paused) })
					})
					kit.Action(c, icons.Reload, i18n.T(c, "knowledge_update"), x.Busy || x.ReadOnly || paused).Key("update").OnClick(func() {
						s.RunModelAction(c, func(a *settings.ModelActions) { a.CollectionUpdate(x.ID) })
					})
				})
			}
		})
	})
}

// collectionState is a collection's state as its row says it: what it is
// doing with the sources indexed, or what could not be indexed and why.
func collectionState(c *ui.Context, x viewmodel.KnowledgeCollection) string {
	switch x.State {
	case viewmodel.KnowledgeUnavailable:
		return i18n.T(c, "knowledge_collection_unavailable")
	case viewmodel.KnowledgePaused:
		return i18n.T(c, "knowledge_collection_paused")
	case viewmodel.KnowledgeFailed:
		return i18n.T(c, "knowledge_collection_failed", "reason", x.Reason)
	case viewmodel.KnowledgeIndexing:
		return i18n.T(c, "knowledge_collection_indexing", "count", x.Sources)
	case viewmodel.KnowledgeReady:
		if x.Failed > 0 {
			return i18n.T(c, "knowledge_collection_failures", "count", x.Failed, "reason", x.Reason)
		}
		return i18n.T(c, "knowledge_collection_ready", "count", x.Sources)
	}
	return i18n.T(c, "knowledge_collection_pending")
}
