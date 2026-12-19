//go:build !mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

func (r *Runtime) renderLiveChild(c *ui.Context, id string) {
	root := r.localRuntime()
	if root.teams == nil {
		return
	}
	key := r.childTabKey(id)
	scope, known := root.teams.childScopes.tabs[key]
	r = root.runtimeFor(scope.node.String())
	if !known || r == nil {
		kit.Result(c, kit.ResultProps{Title: i18n.T(c, "chat_child_unavailable")}).Grow(1).Justify(ui.Center)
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
		kit.Result(c, kit.ResultProps{Title: i18n.T(c, "chat_child_unavailable")}).Grow(1).Justify(ui.Center)
		return
	}
	if listed && !scope.target.Listed {
		scope.target.Listed = true
		root.teams.childScopes.tabs[key] = scope
	}
	r.watchChild(scope.parent)
	state, ready := r.conversationState(scope.parent)
	if !ready || state.Loading && state.Snapshot.Page.Revision == 0 {
		kit.Result(c, kit.ResultProps{Title: i18n.T(c, "chat_reconnecting")}).Grow(1).Justify(ui.Center)
		return
	}
	page := &state.Snapshot.Page
	if state.Removed || state.Snapshot.Node != scope.node || page.Session != scope.parent {
		retireScopeSource()
		kit.Result(c, kit.ResultProps{Title: i18n.T(c, "chat_child_unavailable")}).Grow(1).Justify(ui.Center)
		return
	}
	if page.Revision != scope.revision {
		updated, stillFound := client.ConversationChildOpenTarget(r.snapshot(), state.Snapshot, session.ID)
		if !stillFound || !updated.MatchesSession(session) {
			retireScopeSource()
			kit.Result(c, kit.ResultProps{Title: i18n.T(c, "chat_child_unavailable")}).Grow(1).Justify(ui.Center)
			return
		}
		scope.revision = page.Revision
		scope.target = updated
		root.teams.childScopes.tabs[key] = scope
	}
	cv := r.childConversationView(session.ID, liveChildTitle(page, scope.target, c.Locale()))
	comp := r.App.Composer(id)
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
	conversation.Docked(c, r.App.Messages, id, cv.Turns, &cv.Session, actions, func() {
		composer.View(c, comp, ctx, actions)
	})
	conversation.Navigation(c, r.App.Messages)
}
