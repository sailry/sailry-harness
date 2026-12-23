package shell

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/plugins"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/sidebar"
)

type sessionSource struct {
	node, id string
	view     *preview.Conversation
}

type conversationMount struct {
	sources  []sessionSource
	registry *plugins.Registry
	used     int
	id       string
	messages *conversation.State
	version  *ui.Signal[uint64]
	deadline time.Time
	cancel   func()
}

// OnSession subscribes an already projected surface until its owning branch
// leaves the tree. General state changes and feed deliveries share one watch.
func (a *App) OnSession(id string, update func()) {
	a.watchSession(id, false, func(bool) { update() })
}

// BindSession projects immediately and records the Node feeds used by this
// surface, including parent history and delegated approval dependencies.
func (a *App) BindSession(id string, update func()) {
	a.watchSession(id, true, func(bool) { update() })
}

// TrackSession is called by the controller only while projecting a surface.
func (a *App) TrackSession(node, id string, view *preview.Conversation) {
	m := a.projecting
	if m == nil || a.DemoOn() {
		return
	}
	source := sessionSource{node, id, view}
	if m.used == len(m.sources) {
		m.sources = append(m.sources, source)
	} else {
		m.sources[m.used] = source
	}
	m.used++
}

// TrackComposerRegistry records the exact command, status and metrics source
// of the current session projection, even when no toolbar slot is visible.
func (a *App) TrackComposerRegistry(registry *plugins.Registry) {
	if m := a.projecting; m != nil && !a.DemoOn() {
		m.registry = registry
	}
}

// HasComposerRegistry checks the surviving panes after reactive cleanup.
// Parent history tracked by a child pane does not own the parent's plugins.
func (a *App) HasComposerRegistry(registry *plugins.Registry) bool {
	if registry != nil && !a.DemoOn() {
		for m := range a.sessions {
			if m.messages == a.Messages && m.registry == registry {
				return true
			}
		}
	}
	return false
}

func (a *App) WindowMounted() bool { return a.context != nil }

// VisitSessions inventories live mounts, not whichever components happened to
// re-render during this frame. Demo surfaces never own real Node resources.
func (a *App) VisitSessions(visit func(node, id string, view *preview.Conversation)) {
	if !a.DemoOn() {
		for m := range a.sessions {
			if m.messages != a.Messages {
				continue
			}
			for _, src := range m.sources {
				visit(src.node, src.id, src.view)
			}
		}
	}
}

func (a *App) watchSession(id string, bind bool, update func(feedOnly bool)) {
	if a.sessions == nil {
		a.sessions = make(map[*conversationMount]struct{})
	}
	mounts := a.sessions
	m := &conversationMount{id: id, messages: a.Messages, version: ui.NewSignal(uint64(0))}
	mounts[m] = struct{}{}
	ui.OnCleanup(func() {
		delete(mounts, m)
		if len(m.sources) > 0 && a.context != nil && !a.presentPending {
			a.Notify()
		}
		if m.cancel != nil {
			m.cancel()
		}
	})
	type revision struct{ general, feed uint64 }
	project := func(feedOnly bool) {
		prev := a.projecting
		a.projecting = m
		defer func() { a.projecting = prev }()
		// Only a projection that still has a running turn renews its clock.
		if m.cancel != nil {
			m.cancel()
			m.cancel = nil
		}
		m.used = 0
		m.registry = nil
		update(feedOnly)
		if m.used < len(m.sources) {
			clear(m.sources[m.used:])
			m.sources = m.sources[:m.used]
			if feedOnly {
				a.Notify()
			}
		}
	}
	initial := true
	ui.Watch(func() revision {
		v := revision{feed: m.version.Get()}
		if a.changes != nil {
			v.general = a.changes.Get()
		}
		return v
	}, func(v, prev revision) {
		if initial {
			initial = false
			// BindSession needs its first projection synchronously, but like
			// later deliveries it publishes state and belongs in Watch's apply.
			if bind {
				project(false)
			}
			return
		}
		if m.messages == a.Messages {
			project(v.general == prev.general)
		}
	})
}

// NotifySession does not wake the sidebar, selection, layout or sibling editors.
func (a *App) NotifySession(id string) { a.NotifySessionOn("", id) }

func (a *App) NotifySessionOn(node, id string) {
	if a.Demo() {
		return
	}
	for m := range a.sessions {
		if m.messages != a.Messages {
			continue
		}
		if len(m.sources) == 0 && m.id == id {
			m.version.Set(m.version.Peek() + 1)
			continue
		}
		for _, src := range m.sources {
			if src.id == id && (node == "" || node == src.node) {
				m.version.Set(m.version.Peek() + 1)
				break
			}
		}
	}
}

// WakeSessionAfter drives elapsed-time labels without a window-wide refresh.
func (a *App) WakeSessionAfter(c *ui.Context, id string, delay time.Duration) {
	when := c.Now().Add(delay)
	for m := range a.sessions {
		if a.projecting != nil && m != a.projecting || m.id != id || m.messages != a.Messages || (m.cancel != nil && !when.Before(m.deadline)) {
			continue
		}
		if m.cancel != nil {
			m.cancel()
		}
		m.deadline = when
		m.cancel = c.After(delay, func() {
			if _, ok := a.sessions[m]; !ok || m.cancel == nil || m.deadline != when {
				return
			}
			m.cancel = nil
			m.version.Set(m.version.Peek() + 1)
		})
	}
}

// Live actions captured by the editor must follow replaced Node snapshots.
// This preserves their concrete type and optional action interfaces.
type actionBinding interface {
	RebindConversation(ConversationActions) bool
}

func (a *App) conversation(c *ui.Context, cv *preview.Conversation, focus ui.Element) {
	id, node := cv.ID, cv.Node
	comp := a.ComposerOn(node, id)
	var ctx *composer.Context
	var act ConversationActions
	var transcript conversation.Actions
	var sample *sampleTranscript
	var stats *conversation.ContextStats
	var entry *overviewPopover
	var initialOverview *composer.Overview
	welcome := ui.NewSignal(false)
	var running, searching bool
	var draft string
	var blocked, readonly, loading bool
	overview := func() *composer.Overview {
		o := a.conversationOverview(c, cv, act)
		if o.Session && a.PanelOpen && a.Panel.Active.Kind == overviewKind {
			if stats != nil {
				o.Usage = stats
			}
			o.BindSession(c, comp, ctx, sidebar.Title(c, cv))
		}
		return o
	}
	project := func(feedOnly bool) {
		if ctx != nil {
			next := a.paneSession(session(id))
			if next == nil || next.Node != node || a.DraftComposerOn(node, id) != comp {
				return
			}
			cv = next
		}
		next, actions, usage := a.projectSession(c, cv, comp)
		stats = usage
		first := ctx == nil
		if first {
			ctx, act = next, actions
		} else {
			if b, ok := act.(actionBinding); ok {
				// A running turn needs the same controller identity too: replacing
				// it on every delivery tears down the mounted Markdown stream.
				if b.RebindConversation(actions) {
					actions = act
				}
			} else if x, ok := act.(*actionsPreview); ok {
				if _, preview := actions.(*actionsPreview); preview {
					x.cv = cv
					actions = act
				}
			}
			strip := ctx.Welcome
			*ctx = *next
			if showsWelcome(cv) {
				ctx.Welcome = strip
			}
		}
		transcript = actions
		if x, ok := actions.(*actionsPreview); ok && a.sampled() {
			if sample == nil || sample.actions != x || sample.view != cv {
				sample = &sampleTranscript{actions: x, view: cv}
			}
			sample.generation++
			if !feedOnly || sample.page == 0 || sample.count != len(cv.Turns) {
				sample.page++
				sample.count = len(cv.Turns)
			}
			transcript = sample
		}
		welcome.Set(showsWelcome(cv))
		if focus == a.mainPane && a.sessionHeader != nil {
			a.sessionHeader.Set(projectedHeader(cv))
		}
		if !first {
			a.Messages.UpdateSession(id, cv.Turns, &cv.Session, transcript)
			if !feedOnly {
				comp.Refresh()
			} else {
				comp.Refresh(composer.QueuePart, composer.InteractionPart, composer.ActivityPart, composer.PickerCatalogPart)
				if loading != cv.Session.Loading || running != comp.Running || readonly != ctx.Readonly {
					comp.Refresh(composer.LocationPart)
				}
				if loading != cv.Session.Loading || running != comp.Running || searching != comp.Searching || blocked != ctx.SendBlocked || readonly != ctx.Readonly {
					comp.Refresh(composer.RunPart, composer.ToolbarPart, composer.NoticePart, composer.DraftPart)
				} else if draft != comp.Draft {
					comp.Refresh(composer.DraftPart)
				}
			}
		}
		if !welcome.Peek() {
			// Read the overview's controller snapshot during projection, not
			// while constructing the transcript and its editor.
			if entry == nil {
				initialOverview = overview()
			} else {
				entry.act = actions
				entry.observe(overview())
			}
		}
		running, searching = comp.Running, comp.Searching
		draft, blocked, readonly, loading = comp.Draft, ctx.SendBlocked, ctx.Readonly, cv.Session.Loading
	}
	a.watchSession(id, true, project)
	if focus.Valid() {
		// OnKey runs before native layer dismissal. Let Escape close an open
		// popover or menu instead of stopping the reply behind it.
		focus.OnKey(func(k ui.KeyEvent) bool {
			if k.Key != ui.KeyEscape || k.Mods != 0 || !comp.Escapes() || kit.TipsHidden(c) || c.FocusInOverlay() {
				return false
			}
			if !comp.Escape(act) {
				return false
			}
			a.Notify()
			return true
		})
	}
	ui.Show(welcome, func() { a.welcomeConversation(c, cv, comp, ctx, act) }, func() {
		entry = a.publishOverview(c, id, initialOverview)
		initialOverview = nil
		entry.act = act
		ui.OnCleanup(func() { entry = nil })
		conversation.Docked(c, a.Messages, id, cv.Turns, &cv.Session, transcript, func() { composer.View(c, comp, ctx, act) })
		conversation.Navigation(c, a.Messages)
	})
}

type actionsPreview = actions

// The demo edits its reply in place. Its timer advances the reply generation,
// while page order changes only on commands or a history page arriving.
// Sample resources are fixed for the lifetime of this dataset.
type sampleTranscript struct {
	*actions
	view             *preview.Conversation
	generation, page uint64
	count            int
}

func (s *sampleTranscript) TranscriptGeneration() uint64       { return s.generation }
func (s *sampleTranscript) TranscriptPageRevision() uint64     { return s.page }
func (s *sampleTranscript) TranscriptResourceRevision() uint64 { return 1 }
