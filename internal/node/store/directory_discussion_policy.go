package store

import (
	"context"
	"database/sql"

	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	DirectoryRole = contract.DirectoryRole
	DirectoryTeam = contract.DirectoryTeam
)

type GroupTaskAssignment = contract.GroupTaskAssignment
type DirectoryDiscussion = contract.DirectoryDiscussion
type DirectoryDiscussionRegistration = contract.DirectoryDiscussionRegistration
type DirectoryDiscussions = contract.DirectoryDiscussions

type directoryDiscussionsKey struct{}

func WithDirectoryDiscussions(ctx context.Context, rules DirectoryDiscussions) context.Context {
	return context.WithValue(ctx, directoryDiscussionsKey{}, rules)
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
