package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// conversationResourceSource owns the resources opened from one transcript
// generation. Host placement and source authorization have separate lifetimes.
// All calls run on the window thread.
type conversationResourceSource struct {
	id          string
	host        shell.PanelHost
	owner       *Runtime
	target      *viewmodel.Conversation
	session     string
	readOnly    bool
	valid       func() bool
	canWrite    func() bool
	retired     bool
	tabs        map[panel.Tab]struct{}
	refRevision uint64
	refEntries  int
	refRuns     int
	references  map[string][]conversation.Reference
}

func (s *conversationResourceSource) alive() bool {
	return s != nil && !s.retired && s.valid != nil && s.valid()
}

func (s *conversationResourceSource) track(tab panel.Tab) {
	if s.tabs == nil {
		s.tabs = make(map[panel.Tab]struct{})
	}
	s.tabs[tab] = struct{}{}
}

func (s *conversationResourceSource) openTurnLink(c *ui.Context, id, turn, link string) bool {
	return s.owner.localRuntime().routeChatLink(c, id, link, s.owner, turn, s)
}

func (r *Runtime) activeConversationResourceSource(node protocol.NodeID, session string) *conversationResourceSource {
	var found *conversationResourceSource
	for s := range r.localRuntime().conversationResourceSources {
		if s.session != session || s.owner.controller.Target() != node || s.readOnly || !s.alive() {
			continue
		}
		if found != nil {
			return nil
		}
		found = s
	}
	return found
}

func retireConversationResourceSource(s *conversationResourceSource) {
	if s == nil {
		return
	}
	s.retired = true
	if s.owner != nil {
		delete(s.owner.localRuntime().conversationResourceSources, s)
		for tab := range s.tabs {
			s.owner.App.TakePanelTab(tab)
			s.owner.App.DropPanelTab(tab)
		}
		if len(s.tabs) != 0 {
			s.owner.pruneDocumentPreviews()
		}
	}
	s.tabs = nil
}

func (mounted *windowDockedConversation) retireResources() {
	s := mounted.resourceSource
	if s == nil {
		return
	}
	mounted.resourceSource = nil
	retireConversationResourceSource(s)
}

func (mounted *windowDockedConversation) bindResources(target *viewmodel.Conversation, readOnly bool) *conversationResourceSource {
	scope := mounted.spec.ResourcePanelScope
	owner := mounted.runtime
	if scope == nil && (owner == nil || owner.App == nil || !owner.App.IsModulePanelPage()) {
		return nil
	}
	id := target.ID
	s := mounted.resourceSource
	if s != nil && (s.session != id || s.readOnly != readOnly || !s.alive()) {
		mounted.retireResources()
		s = nil
	}
	if s == nil {
		selected := mounted.session
		var host shell.PanelHost
		if scope != nil {
			host = owner.App.CapturePanelHost(scope())
		} else {
			host = owner.App.CaptureActiveModulePanelHost()
		}
		s = &conversationResourceSource{host: host, owner: owner, target: target, session: id, readOnly: readOnly}
		if selected != (protocol.SessionID{}) && id == selected.String() && host != (shell.PanelHost{}) && target.Node == owner.controller.Target().String() {
			current, found := owner.session(id)
			if found {
				s.id = protocol.NewRequestID().String()
				s.canWrite = func() bool {
					return !readOnly && (mounted.spec.CanSend == nil || mounted.spec.CanSend()) &&
						(mounted.spec.SendBlocked == nil || !mounted.spec.SendBlocked())
				}
				s.valid = func() bool {
					if mounted.closed || mounted.runtime != owner || mounted.session != selected || mounted.readOnlyHistory != readOnly ||
						owner.ctx.Err() != nil || !owner.controller.Connected() || !owner.App.ShowsPanelHost(host) || !mounted.resourceAvailable() ||
						owner.sessionHidden(selected) || owner.conversationCache[selected].state.Removed {
						return false
					}
					next, ok := owner.session(id)
					if !ok || next.Worktree != current.Worktree {
						return false
					}
					if readOnly {
						return mounted.listedReadOnlyHistory(selected)
					}
					return mounted.match(next)
				}
			}
		}
		if s.alive() {
			mounted.resourceSource = s
			root := s.owner.localRuntime()
			if root.conversationResourceSources == nil {
				root.conversationResourceSources = make(map[*conversationResourceSource]struct{})
			}
			root.conversationResourceSources[s] = struct{}{}
		}
	}
	for tab := range s.tabs {
		if !s.owner.App.HasPanelTab(tab) {
			delete(s.tabs, tab)
		}
	}
	s.target = target
	return s
}
