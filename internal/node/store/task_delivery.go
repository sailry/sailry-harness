package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type TaskDeliveryPost = contract.TaskDeliveryPost

func cloneOptionalRoleID(id *protocol.RoleID) *protocol.RoleID {
	if id == nil || *id == (protocol.RoleID{}) {
		return nil
	}
	copied := *id
	return &copied
}

// deliveryTurnRoles refreshes a directory discussion's roster snapshot when
// posting a delivery turn so member additions or removals stay consistent
// without mutating session_revisions or bumping ExpectedRevision.
func deliveryTurnRoles(ctx context.Context, db *sql.Conn, node protocol.NodeID, session protocol.Session) protocol.RoleSnapshot {
	if !session.Association.IsDirectoryDiscussion() {
		return session.Roles
	}
	target, name, _, err := contactSelection(ctx, db, session.Association)
	if err != nil {
		return session.Roles
	}
	if target.Team != nil {
		teamProfile, err := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", target.Team.ID.String())
		if err != nil || teamProfile == nil {
			return session.Roles
		}
		if teamProfile.Lead != nil && slices.Contains(teamProfile.Members, *teamProfile.Lead) {
			roles, err := CaptureGroupSpeakerRoles(ctx, db, node, target.Team, teamProfile.MemberModels, *teamProfile.Lead)
			if err != nil {
				return session.Roles
			}
			roles.SelectedRole = *teamProfile.Lead
			roles.ReplySpeaker = name
			for _, p := range roles.Profiles {
				if p.ID == *teamProfile.Lead && strings.TrimSpace(p.Name) != "" {
					roles.ReplySpeaker = p.Name
					break
				}
			}
			return roles
		}
		roles, err := CaptureSessionRoles(ctx, db, node, protocol.ConversationExecutionTeam, target.Team, nil)
		if err != nil {
			return session.Roles
		}
		roles.ReplySpeaker = name
		return roles
	}
	if target.Role != nil {
		roles, err := SelectSessionRoles(ctx, db, node, session.Roles, []protocol.RoleReference{*target.Role})
		if err != nil {
			return session.Roles
		}
		roles.SelectedRole = target.Role.ID
		roles.Team = nil
		roles.ReplySpeaker = name
		return roles
	}
	return session.Roles
}

// LatestDirectorySession returns the newest active owner session bound to
// (namespace, kind, identity), or zero if no active discussion exists yet.
func LatestDirectorySession(ctx context.Context, db *sql.Conn, namespace, kind, identity string) (protocol.SessionID, error) {
	return directorySession(ctx, db, namespace, kind, identity, false)
}

// DefaultDirectorySession follows creation order, independent of renames,
// recent activity, manual sorting or the currently displayed session.
func DefaultDirectorySession(ctx context.Context, db *sql.Conn, namespace, kind, identity string) (protocol.SessionID, error) {
	return directorySession(ctx, db, namespace, kind, identity, true)
}

func directorySession(ctx context.Context, db *sql.Conn, namespace, kind, identity string, localOnly bool) (protocol.SessionID, error) {
	if namespace == "" || kind == "" || identity == "" {
		return protocol.SessionID{}, nil
	}
	local, err := LocalUser(ctx, db)
	if err != nil {
		return protocol.SessionID{}, err
	}
	order := "s.rowid DESC"
	rules, _ := ctx.Value(directoryDiscussionsKey{}).(DirectoryDiscussions)
	if localOnly && !rules[[2]string{namespace, kind}].ReadOnlyHistory {
		order = "s.rowid ASC"
	}
	var raw string
	err = db.QueryRowContext(ctx, `SELECT s.id FROM sessions s
		JOIN session_associations a ON a.session=s.id
		WHERE s.owner=?1 AND s.state='active' AND s.project IS NULL AND a.namespace=?2 AND a.kind=?3 AND a.identity=?4
		AND (?5=0 OR a.channel IS NULL) ORDER BY `+order+` LIMIT 1`, local.ID.String(), namespace, kind, identity, localOnly).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.SessionID{}, nil
	}
	if err != nil {
		return protocol.SessionID{}, err
	}
	return protocol.ParseSessionID(raw)
}

// PostTaskDelivery persists a signed assistant delivery message into an
// existing conversation. Signed task receipts follow a single-current
// contact across conversation changes. Other receipts are per session.
// It never queues a turn or calls any model.
func PostTaskDelivery(ctx context.Context, db *sql.Conn, node protocol.NodeID, post TaskDeliveryPost, now time.Time) (bool, protocol.ConversationRun, protocol.ConversationEntry, []protocol.Event, error) {
	dedupKey := strings.TrimSpace(post.DedupKey)
	if post.Session == (protocol.SessionID{}) || dedupKey == "" || len(dedupKey) > 512 || strings.TrimSpace(post.Text) == "" {
		return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, invalid("task delivery requires a session, deduplication key, and text")
	}
	session, err := ReadSession(ctx, db, post.Session)
	if err != nil {
		var f *protocol.Fault
		if !post.RequireActive && errors.As(err, &f) && f.Code == protocol.ErrorCodeNotFound {
			return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, nil
		}
		return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, err
	}
	rules, _ := ctx.Value(directoryDiscussionsKey{}).(DirectoryDiscussions)
	a := session.Association
	rule, registered := rules.Lookup(a)
	singleContact := registered && rule.ReadOnlyHistory && a.Channel == nil
	active := !session.Archived
	if singleContact {
		active, err = currentDirectoryDestination(ctx, db, session)
		if err != nil {
			return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, err
		}
	}
	if !active {
		if post.RequireActive {
			return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, fault(protocol.ErrorCodeNotFound, "delivery destination is no longer active")
		}
		return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, nil
	}
	eventID := "task-delivery:" + dedupKey
	if post.ExternalSender != nil {
		if err := post.ExternalSender.Validate(); err != nil {
			return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, invalid(err.Error())
		}
		if !session.Association.IsDirectoryDiscussion() || session.Association.Directory != DirectoryTeam || post.ExternalSender.ExternalID == "" {
			return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, invalid("external messages require a group and sender")
		}
		eventID = "external-message:" + dedupKey
	}
	var exists bool
	if singleContact && post.RequireActive && post.ExternalSender == nil {
		err = db.QueryRowContext(ctx, `SELECT EXISTS(
			SELECT 1 FROM session_associations a JOIN sessions s ON s.id=a.session
			JOIN agent_events e ON e.session=s.id
			WHERE s.owner=(SELECT owner FROM sessions WHERE id=?1) AND e.id=?2
			AND a.namespace=?3 AND a.kind=?4 AND a.identity=?5
			AND s.project IS NULL AND a.channel IS NULL)`,
			session.ID.String(), eventID, a.Namespace, a.Kind, a.ID).Scan(&exists)
	} else {
		err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM agent_events WHERE session=?1 AND id=?2)", session.ID.String(), eventID).Scan(&exists)
	}
	if err != nil {
		return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, err
	}
	if exists {
		return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, nil
	}
	local, err := LocalUser(ctx, db)
	if err != nil {
		return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, err
	}
	turnID := protocol.NewTurnID()
	request := protocol.NewRequest(node, protocol.Command{
		Kind: "submit_turn",
		Data: protocol.CommandSubmitTurnPayload{
			Session:          session.ID,
			ExpectedRevision: session.Revision,
			Message:          protocol.ConversationInput{},
		},
	})
	reqBody, err := encode(request)
	if err != nil {
		return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, err
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO requests(caller,id,body,status) VALUES(?1,?2,?3,'completed')", node[:], request.ID.String(), reqBody); err != nil {
		return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, err
	}
	rolesBody, err := encode(deliveryTurnRoles(ctx, db, node, session))
	if err != nil {
		return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, err
	}
	seq, err := NextCounter(ctx, db, CounterTurns)
	if err != nil {
		return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, err
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO turns(id,session,revision,request,caller,kind,plugins,roles,rowid,user) VALUES(?1,?2,?3,?4,?5,'task',X'5B5D',?6,?7,?8)",
		turnID.String(), session.ID.String(), session.Revision, request.ID.String(), node[:], rolesBody, seq, local.ID.String(),
	); err != nil {
		return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, err
	}
	if err := retainTurnOrigin(ctx, db, turnID); err != nil {
		return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, err
	}
	nowMs := now.UnixMilli()
	run := protocol.DefaultConversationRun()
	run.Turn = turnID
	run.Session = session.ID
	run.Worktree = session.Worktree
	run.Kind = protocol.ConversationRunKindTask
	run.Notice = true
	run.Sequence = seq
	run.Revision = session.Revision
	run.Status = protocol.ConversationStatusCompleted
	run.StartedMs = &nowMs
	run.FinishedMs = &nowMs
	runBody, err := encode(run)
	if err != nil {
		return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, err
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO agent_runs(turn,ready,body,provider,hooks,compaction_percent,media,compaction_default) VALUES(?1,0,?2,X'6E756C6C',X'5B5D',85,X'7B7D',1)",
		turnID.String(), runBody,
	); err != nil {
		return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, err
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO conversation_turns(session,turn) VALUES(?1,?2)", session.ID.String(), turnID.String()); err != nil {
		return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, err
	}
	var pres *canonical.Presentation
	if speaker := strings.TrimSpace(post.Speaker); speaker != "" || post.SpeakerRole != nil {
		pres = &canonical.Presentation{Speaker: speaker, SpeakerRole: cloneOptionalRoleID(post.SpeakerRole)}
	}
	record := canonical.Record{
		ID:         eventID,
		Created:    now.UTC(),
		Turn:       turnID,
		Provenance: canonical.Provenance{Author: "assistant", Branch: "main"},
		Metadata: canonical.Metadata{
			Presentation: pres,
			Runtime:      &canonical.Runtime{UserVisible: true, AgentVisible: true},
		},
		Kind: "message",
		Data: &canonical.Message{
			Role:      canonical.Assistant,
			PartCount: 1,
			Content:   []canonical.Block{{Index: 0, Kind: "text", Data: &canonical.TextContent{Text: post.Text}}},
		},
	}
	if post.ExternalSender != nil {
		record.Provenance.Author = "user"
		record.MutableMessage().Role = canonical.User
		record.Metadata.Presentation = nil
		record.Metadata.Input = &canonical.Input{ExternalSender: post.ExternalSender}
		record.Metadata.Runtime.AgentVisible = false
	}
	entry, events, err := AppendCanonicalWithProvider(ctx, db, session.ID, record, nil)
	if err != nil {
		return false, protocol.ConversationRun{}, protocol.ConversationEntry{}, nil, err
	}
	return true, run, entry, events, nil
}
