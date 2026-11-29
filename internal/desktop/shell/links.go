package shell

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type LinkKind string

const (
	LinkScheme    LinkKind = "scheme"
	LinkReference LinkKind = "reference"
	LinkFile      LinkKind = "file"
	LinkDirectory LinkKind = "directory"
	LinkPage      LinkKind = "page"

	LinkDefaultPriority = -1
)

// LinkRoute claims a URL scheme, a reference kind, a registered page target,
// or a validated workspace file or directory. Name is empty for workspace paths.
type LinkRoute struct {
	Kind LinkKind
	Name string
}

// LinkTarget carries the source location. Path is relative to Worktree ("."
// for its root); Line is one-based or zero if unspecified.
type LinkTarget struct {
	Route     LinkRoute
	Node      protocol.NodeID
	Session   string
	Worktree  protocol.WorktreeID
	Turn      protocol.TurnID
	URL       string
	Reference protocol.ConversationReference
	Payload   json.RawMessage
	Path      string
	Line      int
	External  bool
	// ConversationWorkspace reports whether this worktree can be shown in the
	// source conversation's panel. It does not select a destination.
	ConversationWorkspace bool
}

// LinkFileDestination names exactly one registered workspace page or panel.
type LinkFileDestination struct {
	Page  Page
	Panel panel.Kind
}

// LinkActions act only on the captured target, during the handler call.
type LinkActions struct {
	LinkServices
	OpenWorkspaceFile      func(LinkFileDestination) error
	ShowWorkspaceDirectory func(Page, func(*panel.Project, string)) error
	OpenSession            func() error
}

// LinkHandler owns the attempted open. An error never selects another handler.
type LinkHandler func(*ui.Context, LinkTarget, LinkActions) error

type linkHandlers map[LinkRoute][]*linkCandidate

type linkCandidate struct {
	priority int
	scope    LinkScope
	current  func(LinkTarget) bool
	handle   LinkHandler
}

func (registry *linkHandlers) register(route LinkRoute, candidate linkCandidate) (*LinkContribution, error) {
	valid := false
	switch route.Kind {
	case LinkScheme, LinkReference:
		valid = route.Name != "" && route.Name == strings.ToLower(strings.TrimSpace(route.Name))
	case LinkPage:
		valid = route.Name != "" && strings.TrimSpace(route.Name) == route.Name
	case LinkFile, LinkDirectory:
		valid = route.Name == ""
	}
	if !valid || candidate.handle == nil {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: fmt.Sprintf("invalid link route %q/%q", route.Kind, route.Name)}
	}
	for _, entry := range (*registry)[route] {
		if entry.priority == candidate.priority && entry.scope.overlaps(candidate.scope) {
			return nil, &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict,
				Message: fmt.Sprintf("link route %q/%q is already registered at priority %d in an overlapping scope", route.Kind, route.Name, candidate.priority)}
		}
	}
	if *registry == nil {
		*registry = make(linkHandlers)
	}
	(*registry)[route] = append((*registry)[route], &candidate)
	return &LinkContribution{registry: registry, route: route, candidate: &candidate}, nil
}

// RegisterLinkHandler declares a native handler at priority zero.
func (a *Assembly) RegisterLinkHandler(route LinkRoute, handler LinkHandler) {
	a.RegisterLinkHandlerWithPriority(route, 0, handler)
}

// RegisterLinkHandlerWithPriority declares a handler for every live window.
// An overlapping claim at the same priority is a configuration error.
func (a *Assembly) RegisterLinkHandlerWithPriority(route LinkRoute, priority int, handler LinkHandler) {
	if _, err := a.linkHandlers.register(route, linkCandidate{priority: priority, handle: handler}); err != nil {
		panic("shell: " + err.Error())
	}
}

// RegisterLinkHandler binds a native handler at priority zero to this window.
func (a *App) RegisterLinkHandler(route LinkRoute, handler LinkHandler) (release func(), err error) {
	return a.RegisterLinkHandlerWithPriority(route, 0, handler)
}

// RegisterLinkHandlerWithPriority binds a candidate to this window. On error
// it leaves existing candidates unchanged and returns no release function.
func (a *App) RegisterLinkHandlerWithPriority(route LinkRoute, priority int, handler LinkHandler) (release func(), err error) {
	registration, err := a.linkHandlers.register(route, linkCandidate{priority: priority, handle: handler})
	if err != nil {
		return nil, err
	}
	return registration.Close, nil
}

// RegisterDefaultLinkHandler registers the host's behavior at priority -1.
func (a *App) RegisterDefaultLinkHandler(route LinkRoute, handler LinkHandler) error {
	_, err := a.RegisterLinkHandlerWithPriority(route, LinkDefaultPriority, handler)
	return err
}

func (a *App) DispatchLink(c *ui.Context, target LinkTarget, actions LinkActions) (bool, error) {
	if a.Preview || a.DemoOn() {
		return false, nil
	}
	if target.Route.Kind == LinkScheme && protocol.ValidPluginLinkScheme(target.Route.Name) && !validContributionURL(target) {
		return true, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid plugin conversation link"}
	}
	candidates := a.linkHandlers[target.Route]
	if len(candidates) == 0 {
		return false, nil
	}
	var winner *linkCandidate
	for _, candidate := range candidates {
		if !candidate.eligible(target) {
			continue
		}
		if winner == nil || candidate.priority > winner.priority {
			winner = candidate
		}
	}
	if winner == nil {
		return true, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "conversation link is outside its mounted plugin scope"}
	}
	return true, winner.handle(c, target, actions)
}

func (a *App) WorkspacePageEnabled(page Page) bool {
	definition := a.nativePage(page)
	return definition != nil && definition.Resource != ""
}

// CanOpenNoticeTarget reports whether a notice's deep-link target has a
// registered page link handler or registered shell page.
func (a *App) CanOpenNoticeTarget(n *viewmodel.Notice) bool {
	if n == nil || n.Target == nil || n.Target.Page == "" {
		return false
	}
	if len(a.linkHandlers[LinkRoute{Kind: LinkPage, Name: n.Target.Page}]) > 0 {
		return true
	}
	return a.hasPage(Page(n.Target.Page))
}

// OpenNoticeTarget routes a notification with a deep-link Target through the
// registered LinkPage handler (passing Node and Payload) and navigates to the
// target page when registered. Returns true if the target was handled.
func (a *App) OpenNoticeTarget(c *ui.Context, n *viewmodel.Notice) bool {
	if n == nil || n.Target == nil || n.Target.Page == "" {
		return false
	}
	route := LinkRoute{Kind: LinkPage, Name: n.Target.Page}
	target := LinkTarget{
		Route:   route,
		Session: n.Session,
		Payload: slices.Clone(n.Target.Payload),
	}
	if id, err := hex.DecodeString(n.Node); err == nil && len(id) == len(target.Node) {
		copy(target.Node[:], id)
	}
	var actions LinkActions
	if n.Session != "" && a.Data != nil && a.Data.Find(n.Session) != nil {
		actions.OpenSession = func() error {
			a.OpenConversation(n.Session)
			return nil
		}
	}
	before := a.Page
	handled, err := a.DispatchLink(c, target, actions)
	if handled {
		if err != nil {
			if c != nil {
				kit.Toast(c, kit.Failed, i18n.T(c, "unavailable"))
			}
			return true
		}
		if a.Page == before && a.hasPage(Page(n.Target.Page)) {
			a.Navigate(Page(n.Target.Page))
		}
		return true
	}
	if a.hasPage(Page(n.Target.Page)) {
		a.Navigate(Page(n.Target.Page))
		return true
	}
	return false
}

func (a *App) installLinkHandlers(assembly Assembly) {
	if a.Preview {
		return
	}
	handlers := make(linkHandlers, len(assembly.linkHandlers))
	for route, candidates := range assembly.linkHandlers {
		handlers[route] = slices.Clone(candidates)
	}
	assembly.linkHandlers = handlers
	for _, scheme := range []string{"http", "https", "mailto", "tel"} {
		assembly.RegisterLinkHandlerWithPriority(LinkRoute{Kind: LinkScheme, Name: scheme}, LinkDefaultPriority, func(c *ui.Context, target LinkTarget, _ LinkActions) error {
			c.OpenURL(target.URL)
			return nil
		})
	}
	assembly.RegisterLinkHandlerWithPriority(LinkRoute{Kind: LinkScheme, Name: "sailry"}, LinkDefaultPriority, func(_ *ui.Context, _ LinkTarget, actions LinkActions) error {
		if actions.OpenSession == nil {
			return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "session link is unavailable"}
		}
		return actions.OpenSession()
	})
	a.linkHandlers = handlers
}
