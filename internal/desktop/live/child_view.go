package live

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

type childProjection struct {
	status  string
	cv      *viewmodel.Conversation
	actions *conversationActions
	ctx     *composer.Context
}

func (r *Runtime) renderLiveChild(c *ui.Context, id string) {
	state := ui.NewSignal(childProjection{})
	update := func() {
		next := r.projectChild(c, id)
		previous := state.Peek()
		if next.cv != nil && previous.cv == next.cv {
			// Keep completed rows bound to the same controller. Retargeting or
			// streaming still needs a fresh action snapshot, as in the main pane.
			if previous.actions.RebindConversation(next.actions) && !next.cv.Running() {
				next.actions = previous.actions
			}
			*previous.ctx = *next.ctx
			previous.actions.comp.Refresh()
			r.App.Messages.UpdateSession(next.cv.ID, next.cv.Turns, &next.cv.Session, next.actions)
			return
		}
		state.Set(next)
	}
	r.App.BindSession(id, update)
	ui.DynamicOn(state.Get, func(p childProjection) {
		if p.status != "" {
			kit.Result(c, kit.ResultProps{Title: i18n.T(c, p.status)}).Style(style.Grow(1), style.Justify(style.Center))
			return
		}
		if p.cv != nil {
			conversation.Docked(c, r.App.Messages, p.cv.ID, p.cv.Turns, &p.cv.Session, p.actions, func() { composer.View(c, p.actions.comp, p.ctx, p.actions) })
			conversation.Navigation(c, r.App.Messages)
		}
	})
}

func (r *Runtime) projectChild(c *ui.Context, id string) (out childProjection) {
	root := r.localRuntime()
	if root.teams == nil {
		return
	}
	key := r.childTabKey(id)
	scope, known := root.teams.childScopes.tabs[key]
	r = root.runtimeFor(scope.node.String())
	if !known || r == nil {
		out.status = "chat_child_unavailable"
		return
	}
	retireScopeSource := func() {
		if scope.source != nil {
			retireConversationResourceSource(scope.source)
			scope.source = nil
			root.teams.childScopes.tabs[key] = scope
		}
	}
	session, exists := r.session(id)
	listed, inScope := scope.target.CheckScope(r.snapshot(), scope.node)
	if !exists || !inScope || !scope.target.MatchesSession(session) {
		retireScopeSource()
		out.status = "chat_child_unavailable"
		return
	}
	if listed && !scope.target.Listed {
		scope.target.Listed = true
		root.teams.childScopes.tabs[key] = scope
	}
	r.watchChild(scope.parent)
	state, ready := r.conversationState(scope.parent)
	if !ready || state.Loading && state.Snapshot.Page.Revision == 0 {
		out.status = "chat_reconnecting"
		return
	}
	page := &state.Snapshot.Page
	if state.Removed || state.Snapshot.Node != scope.node || page.Session != scope.parent {
		retireScopeSource()
		out.status = "chat_child_unavailable"
		return
	}
	if page.Revision != scope.revision {
		updated, stillFound := client.ConversationChildOpenTarget(r.snapshot(), state.Snapshot, session.ID)
		if !stillFound || !updated.MatchesSession(session) {
			retireScopeSource()
			out.status = "chat_child_unavailable"
			return
		}
		scope.revision = page.Revision
		scope.target = updated
		root.teams.childScopes.tabs[key] = scope
	}
	cv := r.childConversationView(session.ID, liveChildTitle(page, scope.target, c.Locale()))
	comp := r.App.ComposerOn(cv.Node, id)
	ctx, actions := r.conversation(c, cv, comp)
	ctx.Readonly = true
	resourceSource := r.bindChildResources(&scope, cv)
	root.teams.childScopes.tabs[key] = scope
	if resourceSource != nil {
		if ca, ok := actions.(*conversationActions); ok {
			ca.resourceSource = resourceSource
		}
		cv.Session.OpenTurnLink = resourceSource.openTurnLink
		if childState, ok := r.conversationState(session.ID); ok && !childState.Removed {
			cv.Session.References = r.scopedConversationReferences(resourceSource, childState.Snapshot.Page)
		}
	}
	out.cv, out.ctx = cv, ctx
	out.actions = actions.(*conversationActions)
	return
}
