package store

import (
	"context"
	"database/sql"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	DirectoryRole = "role"
	DirectoryTeam = "team"
)

// GroupTaskAssignment describes the live group team, coordinator, members,
// and optional turn speaker when preparing or approving a task assignment.
type GroupTaskAssignment struct {
	Team      protocol.TeamSelection
	Lead      protocol.RoleID
	Members   []protocol.RoleReference
	Speaker   *protocol.RoleReference
	Requested protocol.ProjectTaskOwnerSelection
}

// DirectoryDiscussion binds a product's private native association to one
// personal directory. ResolveTaskOwner is a pure module policy, called on
// both preparation and use of an approval with the live participant revision.
// ResolveGroupTaskOwner handles coordinator-led team directories when set.
type DirectoryDiscussion struct {
	Namespace string
	Kind      string
	Directory string
	// MultiSession keeps older discussions active on a new user start.
	// Background deliveries use the earliest active one as the default.
	MultiSession bool
	// FullConversationTools opts this directory discussion into the ordinary
	// conversation toolset (shell/command tools, HTML documents & previews,
	// web-search, browser, memory, reminders, scheduled tasks, builtins, MCP,
	// and plugins) alongside the module's own DiscussionToolProvider tools.
	FullConversationTools bool
	ResolveTaskOwner      func(participant, requested protocol.ProjectTaskOwnerSelection) (protocol.ProjectTaskOwnerSelection, error)
	ResolveGroupTaskOwner func(GroupTaskAssignment) (protocol.ProjectTaskOwnerSelection, error)
}

type DirectoryDiscussionRegistration struct {
	DirectoryDiscussion
	Module string
}

type DirectoryDiscussions map[[2]string]DirectoryDiscussionRegistration
type directoryDiscussionsKey struct{}

func WithDirectoryDiscussions(ctx context.Context, rules DirectoryDiscussions) context.Context {
	return context.WithValue(ctx, directoryDiscussionsKey{}, rules)
}

func (rules DirectoryDiscussions) Lookup(a *protocol.ConversationAssociation) (DirectoryDiscussionRegistration, bool) {
	if a == nil || !protocol.IsNativeDiscussionNamespace(a.Namespace) {
		return DirectoryDiscussionRegistration{}, false
	}
	rule, ok := rules[[2]string{a.Namespace, a.Kind}]
	return rule, ok
}

// FullConversation reports whether association a is registered with
// FullConversationTools enabled.
func (rules DirectoryDiscussions) FullConversation(a *protocol.ConversationAssociation) bool {
	if a == nil || !a.IsDirectoryDiscussion() {
		return false
	}
	rule, ok := rules.Lookup(a)
	return ok && rule.Directory == a.Directory && rule.FullConversationTools
}

// FullConversationDiscussion checks whether ctx carries a DirectoryDiscussion
// registration enabling full conversation tools for association a.
func FullConversationDiscussion(ctx context.Context, a *protocol.ConversationAssociation) bool {
	rules, _ := ctx.Value(directoryDiscussionsKey{}).(DirectoryDiscussions)
	return rules.FullConversation(a)
}

func directoryRule(ctx context.Context, a *protocol.ConversationAssociation) (DirectoryDiscussionRegistration, error) {
	rules, _ := ctx.Value(directoryDiscussionsKey{}).(DirectoryDiscussions)
	if rule, ok := rules.Lookup(a); ok && rule.Directory == a.Directory {
		return rule, nil
	}
	return DirectoryDiscussionRegistration{}, fault(protocol.ErrorCodeNotConfigured, "the native discussion provider is unavailable")
}

// A hint requires a matching declaration. Earlier clients may omit it: the
// registered key or a previously persisted binding still protects that kind.
// Other native associations remain opaque, even if they reuse a catalog ID.
func bindDirectoryDraft(ctx context.Context, db *sql.Conn, draft *protocol.ConversationStart) error {
	a := draft.Association
	if a == nil {
		return nil
	}
	rules, _ := ctx.Value(directoryDiscussionsKey{}).(DirectoryDiscussions)
	if rule, ok := rules.Lookup(a); ok {
		if a.RequestedDirectory != "" && a.RequestedDirectory != rule.Directory || a.Directory != "" && a.Directory != rule.Directory {
			return invalid("the requested directory does not match this association")
		}
		captured := *a
		captured.Directory, captured.RequestedDirectory = rule.Directory, ""
		draft.Association = &captured
		return nil
	}
	if a.RequestedDirectory != "" || a.IsDirectoryDiscussion() {
		_, err := directoryRule(ctx, a)
		return err
	}
	if !protocol.IsNativeDiscussionNamespace(a.Namespace) {
		return nil
	}
	var bound bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM session_associations WHERE namespace=?1 AND kind=?2 AND directory!='')`, a.Namespace, a.Kind).Scan(&bound); err != nil {
		return err
	}
	if bound {
		return fault(protocol.ErrorCodeNotConfigured, "the native discussion provider is unavailable")
	}
	return nil
}
