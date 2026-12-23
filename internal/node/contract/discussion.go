package contract

import (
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
	// ReadOnlyHistory rotates idle conversations on a new user start and
	// prevents restoring old transcripts as independent writable sessions.
	ReadOnlyHistory bool
	// ResumeHistoryOnSend lets a direct user message rotate a single
	// contact back to its original session. History stays closed to wakes,
	// deliveries and independent restores.
	ResumeHistoryOnSend bool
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

// SessionContextStats summarizes a session's current context footprint and
// lifecycle state for Bot handoff decisions.
type SessionContextStats struct {
	ContextTokens uint64
	ContextLimit  uint32
	Compacted     bool
	Running       bool
	Archived      bool
}

// SessionBotSwitch describes an in-place Bot (role) switch on an idle session,
// with optional mode override and idle worktree switch.
type SessionBotSwitch struct {
	Session  protocol.SessionID
	Role     protocol.RoleReference
	Mode     protocol.WorkMode
	Worktree protocol.WorktreeID
}

// TaskDeliveryPost describes a signed, idempotent canonical assistant message
// posted to an existing conversation without queueing or invoking a model.
type TaskDeliveryPost struct {
	// RequireActive distinguishes a stale destination from a duplicate receipt.
	RequireActive  bool
	ExternalSender *protocol.ConversationExternalSender
	Session        protocol.SessionID
	DedupKey       string
	Speaker        string
	SpeakerRole    *protocol.RoleID
	Text           string
}
