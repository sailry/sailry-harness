package shell

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/protocol"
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
		entry = &overviewPopover{host: host, shown: true, act: entry.act}
		a.overviews[key] = entry
	}
	entry.mounts++
	ui.OnCleanup(func() {
		entry.mounts--
		if entry.mounts != 0 {
			return
		}
		entry.shown = false
		// Rebinding a publisher in the same batch keeps the inventory read.
		c.After(0, func() {
			if a.overviews[key] == entry && entry.mounts == 0 {
				a.sweepOverviews()
			}
		})
	})
	ui.Watch(func() string { return i18n.T(c, "reference_group_context") }, func(title, _ string) { entry.title = title })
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
	type display struct{ dock, shown bool }
	mode := ui.NewMemo(func() display {
		a.Observe()
		return display{a.overviewFits && a.ShowsPanelHost(entry.host), a.PanelOpen && a.Panel.Active == overviewTab(entry.host)}
	})
	ui.Dynamic(func() {
		where := mode.Get()
		if !where.dock {
			composer.OverviewButton(c, &entry.state, entry.observed, size)
			return
		}
		composer.OverviewPanelButton(c, &entry.state, entry.observed, size, where.shown, func() {
			if where.shown {
				a.foldConversationPanel()
				return
			}
			a.openOverview(key)
		})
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
	// A sidebar reselect can request an already visible inspector. Keep
	// the live tab and its focused controls. A folded tab still needs reveal.
	if a.PanelOpen && a.Panel.Active == overviewTab(host) && a.Panel.IsModuleTab(a.Panel.Active) {
		return true
	}
	// A parked tab retains only identifiers. Rendering resolves the current
	// frame's actions and data after the owning transcript has been built.
	resolve := func() *overviewPopover {
		current := a.overviews[key]
		if current == nil || current.host != host || !a.ShowsPanelHost(host) || !composer.OverviewCardShown(current.observed) {
			return nil
		}
		// The publisher's delayed cleanup can run after the last window
		// update. Refresh only this panel's body and header when it leaves.
		if current.removed == nil {
			current.removed = ui.NewSignal(false)
		}
		if current.removed.Get() {
			return nil
		}
		return current
	}
	mt := panel.ModuleTab{
		Title: entry.title, Icon: icons.ChartPie,
		DefaultWidth: PanelMin,
		HeaderActions: func(c *ui.Context) {
			source := ui.NewMemo(func() *overviewPopover {
				a.Observe()
				if !a.overviewFits {
					return nil
				}
				return resolve()
			})
			ui.Dynamic(func() {
				if current := source.Get(); current != nil {
					current.state.GroupButton(c)
				}
			})
		},
		Render: func(c *ui.Context) {
			source := ui.NewMemo(func() *overviewPopover { a.Observe(); return resolve() })
			ui.Show(func() bool { a.Observe(); return a.overviewFits }, func() {
				ui.Dynamic(func() {
					current := source.Get()
					if current == nil || !current.shown {
						kit.EmptyBox(c, "overview-unavailable", i18n.T(c, "unavailable"))
						return
					}
					a.mountPanelOverview(c, current)
					composer.OverviewPanel(c, &current.state, current.observed)
					a.overviewArtifacts(c, key, current)
				})
			})
		},
	}
	return a.OpenScopedPanel(host, func(s *panel.State) {
		s.OpenModuleTab(overviewTab(host), mt)
	})
}

// The mounted overview and its actions can both change in place. Subscribe
// only the artifact controls and retain an open picker across unrelated updates.
func (a *App) overviewArtifacts(c *ui.Context, key string, current *overviewPopover) {
	if !slices.ContainsFunc(a.nativePages, func(p NativePage) bool { return p.ArtifactAction != nil }) {
		return
	}
	read := func() ArtifactContext {
		if source, ok := current.act.(ArtifactSource); ok && !a.sampled() && current.shown {
			return ui.Untrack(source.ProjectArtifacts)
		}
		return ArtifactContext{}
	}
	snapshot := func(next ArtifactContext) *overviewArtifactSnapshot {
		if len(next.Paths) == 0 {
			return nil
		}
		next.Paths = slices.Clone(next.Paths)
		return &overviewArtifactSnapshot{next}
	}
	inventory := ui.NewSignal(snapshot(read()))
	var cancel func()
	refresh := func() {
		cancel = nil
		next := read()
		if old := inventory.Peek(); old != nil && old.matches(next) {
			old.Execute, old.Report = next.Execute, next.Report
			return
		}
		inventory.Set(snapshot(next))
	}
	// Feed notifications also run the transcript projection. Wait for it to
	// finish before sampling the delivered files, regardless of listener order.
	a.OnSession(key, func() {
		if cancel == nil {
			cancel = c.After(0, refresh)
		}
	})
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	ui.DynamicOn(inventory.Get, func(scope *overviewArtifactSnapshot) {
		if scope != nil {
			a.artifactActions(c, scope)
		}
	})
}

type overviewArtifactSnapshot struct{ ArtifactContext }

func (s *overviewArtifactSnapshot) matches(next ArtifactContext) bool {
	return s.App == next.App && s.Node == next.Node && s.OwnerNode == next.OwnerNode &&
		s.Session == next.Session && s.Project == next.Project && slices.Equal(s.Paths, next.Paths) &&
		(s.Execute == nil) == (next.Execute == nil) && (s.Report == nil) == (next.Report == nil)
}

// A new Node snapshot can rebind actions without changing the inventory.
// Keep the latest callbacks for this owner, never redirect an old picker.
func (s *overviewArtifactSnapshot) ProjectArtifacts() ArtifactContext {
	out := s.ArtifactContext
	if s.Execute != nil {
		out.Execute = func(cmd protocol.Command, done func(*ui.Context, protocol.Output, error)) { s.Execute(cmd, done) }
	}
	if s.Report != nil {
		out.Report = func(c *ui.Context, err error) { s.Report(c, err) }
	}
	return out
}

type overviewMount struct{ entry *overviewPopover }

// Release the previous reader before opening another scope. A rebind of
// the same reader within one batch must not restart its inventory request.
func (a *App) mountPanelOverview(c *ui.Context, current *overviewPopover) {
	if previous := a.panelOverview; previous != nil && previous.entry != current {
		previous.entry.leavePanel()
	}
	mount := &overviewMount{current}
	a.panelOverview = mount
	current.inPanel = true
	ui.OnCleanup(func() {
		c.After(0, func() {
			if a.panelOverview == mount {
				a.panelOverview = nil
				current.leavePanel()
			}
		})
	})
}

// A compact popover owns its own open signal and can outlive a panel transition.
func (entry *overviewPopover) leavePanel() {
	entry.inPanel = false
	if !entry.state.Open() {
		composer.OverviewClosed(&entry.state, entry.observed)
		entry.close()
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
