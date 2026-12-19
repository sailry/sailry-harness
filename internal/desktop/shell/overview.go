//go:build !mygo1

package shell

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

const overviewKind panel.Kind = "session-overview"

func overviewTab(host PanelHost) panel.Tab {
	return panel.Tab{Kind: overviewKind, ID: host.key}
}

// publishOverview binds the body to its owner even on surfaces whose header
// is compacted. Two different pages can legitimately use the same scope name.
func (a *App) publishOverview(c *ui.Context, key string, o *composer.Overview) *overviewPopover {
	entry := a.overviewEntry(key)
	host := a.CapturePanelHost(key)
	if entry.host != host {
		entry.close()
		*entry = overviewPopover{host: host, shown: true}
	}
	entry.title = i18n.T(c, "reference_group_context")
	entry.observe(o)
	return entry
}

// RenderOverviewButton routes an activity action to its own panel, including
// when its pane does not have focus in the merged split strip.
func (a *App) RenderOverviewButton(c *ui.Context, key string, o *composer.Overview, size float32) {
	if o == nil {
		return
	}
	entry := a.publishOverview(c, key, o)
	o = entry.observed
	if !a.overviewFits || !a.ShowsPanelHost(entry.host) {
		composer.OverviewButton(c, &entry.state, o, size)
		return
	}
	tab := overviewTab(entry.host)
	shown := a.PanelOpen && a.Panel.Active == tab
	composer.OverviewPanelButton(c, &entry.state, o, size, shown, func() {
		if shown {
			a.foldConversationPanel()
			return
		}
		a.openOverview(key)
	})
}

// openCurrentOverview supplies a useful first tab only when the user has
// no previous selection to restore.
func (a *App) openCurrentOverview() bool {
	if len(a.Panel.Tabs) != 0 || !a.overviewFits {
		return false
	}
	owner := a.panelOwner()
	// A newly created session can already have an ID. Until its first
	// turn, keep the resource launcher available for the empty draft.
	for key, entry := range a.overviews {
		if entry.host.key != owner || !entry.shown || entry.observed == nil {
			continue
		}
		if a.Page == ConversationPage && entry.observed.CustomBody == nil && !hasActions(a.SelectedConversation()) {
			return false
		}
		return a.openOverview(key)
	}
	return false
}

// RevealOverview opens a published overview only if the current panel host fits it.
func (a *App) RevealOverview(key string) bool {
	return a.overviewFits && a.openOverview(key)
}

func (a *App) openOverview(key string) bool {
	entry := a.overviews[key]
	if entry == nil || !entry.shown || !composer.OverviewCardShown(entry.observed) || !a.ShowsPanelHost(entry.host) {
		return false
	}
	host := entry.host
	// A parked tab retains only identifiers. Rendering resolves the current
	// frame's actions and data after the owning transcript has been built.
	resolve := func() *overviewPopover {
		current := a.overviews[key]
		if current == nil || current.host != host || !a.ShowsPanelHost(host) || !composer.OverviewCardShown(current.observed) {
			return nil
		}
		return current
	}
	mt := panel.ModuleTab{
		Title: entry.title, Icon: icons.ChartPie,
		DefaultWidth: PanelMin,
		HeaderActions: func(c *ui.Context) {
			// The strip precedes the transcript, which republishes the overview
			// later in this frame. Use the last group state of this host only.
			if current := resolve(); a.overviewFits && current != nil {
				current.state.GroupButton(c.Key(host.key))
			}
		},
		Render: func(c *ui.Context) {
			if !a.overviewFits {
				return
			}
			current := resolve()
			if current == nil || !current.shown {
				// A retained tab can outlive a disconnected module. Never reuse a
				// stale body or dispatch its actions to the newly selected page.
				if current != nil {
					c.Invalidate() // Drop the previous header action on the next sweep.
				}
				kit.EmptyBox(c, "overview-unavailable", i18n.T(c, "unavailable"))
				return
			}
			current.inPanel = true
			composer.OverviewPanel(c, &current.state, current.observed)
			if source, ok := current.act.(ArtifactSource); ok && !a.sampled() {
				a.artifactActions(c.Key(host.key), source)
			}
		},
	}
	return a.OpenScopedPanel(host, func(s *panel.State) {
		s.OpenModuleTab(overviewTab(host), mt)
	})
}

// finishOverviews releases the inventory read when the tab is hidden,
// another tab takes focus, or the source is no longer mounted.
func (a *App) finishOverviews() {
	for _, entry := range a.overviews {
		if !entry.inPanel && (!entry.shown || !entry.state.Open()) {
			composer.OverviewClosed(&entry.state, entry.observed)
			entry.close()
		}
	}
}

// PublishOverview binds a mounted conversation's current data to its tab,
// including on pages where the header button has no room to render.
func (a *App) PublishOverview(c *ui.Context, key string, o *composer.Overview) {
	if o != nil {
		a.publishOverview(c, key, o)
	}
}

// conversationOverview is cv's overview with what its transcript tells:
// the current turn's status and elapsed time, and the files its turns
// changed, which act reviews.
func (a *App) conversationOverview(c *ui.Context, cv *preview.Conversation, act ConversationActions) *composer.Overview {
	o := a.sessionOverview(c, cv)
	if !o.Session && !a.sampled() {
		return o
	}
	if t := currentTurn(cv.Turns); t != nil {
		o.Turn, o.Status, o.Elapsed = true, t.Reply.Status, t.Reply.Elapsed
	}
	if len(o.Changes) == 0 {
		o.Changes = changedFiles(cv.Turns)
	}
	if act != nil {
		o.OpenChange = func(turn, path string) {
			if turn == "" {
				act.OpenChange(path)
				return
			}
			act.Review(turn, path)
		}
	}
	return o
}

// currentTurn is the turn running, else the last that started; nil for
// none. A compaction and a queued message are not turns of their own here.
func currentTurn(turns []conversation.Turn) *conversation.Turn {
	var last *conversation.Turn
	for i := len(turns) - 1; i >= 0; i-- {
		t := &turns[i]
		if t.Compaction != nil || t.Reply.Status == conversation.Queued {
			continue
		}
		if t.Reply.Status.Active() {
			return t
		}
		if last == nil {
			last = t
		}
	}
	return last
}

// changedFiles are the files the turns changed and did not undo, each once
// in the order first changed: the lines of every turn's change summed, and
// the last turn that changed it.
func changedFiles(turns []conversation.Turn) []composer.OverviewChange {
	var out []composer.OverviewChange
	at := map[string]int{}
	for _, t := range turns {
		ch := t.Reply.Changes
		if ch == nil || ch.Undone[""] {
			continue
		}
		for _, f := range ch.Files {
			if ch.Undone[f.Path] {
				continue
			}
			i, seen := at[f.Path]
			if !seen {
				i = len(out)
				at[f.Path] = i
				out = append(out, composer.OverviewChange{Path: f.Path})
			}
			out[i].Turn = t.ID
			out[i].Added += f.Added
			out[i].Removed += f.Removed
		}
	}
	return out
}
