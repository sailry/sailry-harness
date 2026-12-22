package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type childGuidanceArguments struct {
	Session     *protocol.SessionID     `json:"session"`
	Message     string                  `json:"message"`
	Overlap     *bool                   `json:"overlap"`
	Attachments []protocol.AttachmentID `json:"attachments"`
}

type delegationArguments struct {
	Attachments []protocol.AttachmentID `json:"attachments"`
	Session     *protocol.SessionID     `json:"session"`
	Role        *string                 `json:"role"`
	Title       *string                 `json:"title"`
	Task        string                  `json:"task"`
	Worktree    *protocol.WorktreeID    `json:"worktree"`
	Background  bool                    `json:"background"`
	Overlap     bool                    `json:"overlap"`
}

// Older prompts quote attachment IDs in the assignment itself. Only match
// whole identifiers, never file names, paths or arbitrary conversation history.
var childAttachmentID = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)

func childAttachments(ctx context.Context, db *sql.Conn, parent protocol.TurnID, task string, ids []protocol.AttachmentID, explicit bool) ([]protocol.AttachmentID, error) {
	if explicit {
		if ids == nil || len(ids) > 8 {
			return nil, invalid("attachments must be an array of at most eight IDs")
		}
		if len(ids) == 0 {
			return nil, nil
		}
	} else if !childAttachmentID.MatchString(task) {
		return nil, nil
	}
	// Include user guidance already joined to this execution, never queued input.
	rows, err := db.QueryContext(ctx, `SELECT a.attachment FROM turn_attachments a JOIN agent_runs r ON r.turn=a.turn JOIN turns t ON t.id=a.turn
 WHERE t.session=(SELECT session FROM turns WHERE id=?1) AND (a.turn=?1 OR json_extract(r.body,'$.joined')=?1)`, parent.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	available := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		available[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if explicit {
		for _, id := range ids {
			if !available[id.String()] {
				return nil, invalid("attachment is not part of the current parent turn")
			}
		}
		return ids, nil
	}
	for _, raw := range childAttachmentID.FindAllString(task, -1) {
		key := strings.ToLower(raw)
		if available[key] {
			id, err := protocol.ParseAttachmentID(key)
			if err != nil {
				return nil, err
			}
			ids = append(ids, id)
			delete(available, key)
		}
	}
	return ids, nil
}

// DelegationAvailable uses the captured turn. Any non-child conversation turn
// can delegate to subagents automatically under the unified adaptive workflow.
func DelegationAvailable(session protocol.Session, turn protocol.QueuedTurn) bool {
	return DelegationAvailableFor(session, turn, false)
}

// DelegationAvailableFor extends DelegationAvailable to opted-in
// FullConversationTools Bot/Group discussions (excluding read-only observers).
func DelegationAvailableFor(session protocol.Session, turn protocol.QueuedTurn, fullConversationDiscussion bool) bool {
	if session.Delegation != nil {
		return false
	}
	if DiscussionOnly(session) {
		if !fullConversationDiscussion || turn.Roles.GroupObserver {
			return false
		}
	}
	return turn.Config.Resource == nil || turn.Config.Assistant != nil
}

func readDelegation(ctx context.Context, db *sql.Conn, turn protocol.TurnID) (*protocol.Delegation, error) {
	return readBody[protocol.Delegation](ctx, db, "SELECT body FROM agent_delegations WHERE turn=?1", turn.String())
}
func foundingDelegation(ctx context.Context, db *sql.Conn, session protocol.SessionID) (*protocol.Delegation, error) {
	// Avoid probing every turn in long histories on nodes without children.
	return readBody[protocol.Delegation](ctx, db, `SELECT d.body FROM agent_delegations d JOIN turns t ON t.id=d.turn
		WHERE EXISTS(SELECT 1 FROM agent_delegations) AND t.session=?1 ORDER BY t.rowid LIMIT 1`, session.String())
}
func queuedInvocationInput(ctx context.Context, db *sql.Conn, turn protocol.TurnID) (protocol.ConversationQueuedMessage, error) {
	var body []byte
	if err := db.QueryRowContext(ctx, "SELECT input FROM agent_runs WHERE turn=?1", turn.String()).Scan(&body); err != nil {
		return protocol.ConversationQueuedMessage{}, err
	}
	if len(body) == 0 {
		return readQueuedMessage(ctx, db, turn)
	}
	value := protocol.DefaultConversationQueuedMessage()
	var err error
	value.Turn, err = readTurnCapture(ctx, db, turn)
	if err != nil {
		return value, err
	}
	err = json.Unmarshal(body, &value.Message)
	return value, err
}
func DelegateAgent(ctx context.Context, db *sql.Conn, node protocol.NodeID, parent protocol.TurnID, identity canonical.ToolIdentity, selected *protocol.ConversationInput, ready bool, now time.Time) (AgentInvocation, []protocol.Event, error) {
	return delegateAgent(ctx, db, node, parent, identity, identity.Arguments, selected, ready, false, now, nil)
}

// DelegatePrepared admits a child for a call whose executing arguments differ
// from the ones the model sent: a package tool bound to agents.delegate or
// agents.guide prepares them. identity stays the recorded call, which locates it in the
// conversation; arguments describe the child. overlap records the effective
// foreground mode, which a default can choose without an argument.
func DelegatePrepared(ctx context.Context, db *sql.Conn, node protocol.NodeID, parent protocol.TurnID, identity canonical.ToolIdentity, arguments json.RawMessage, selected *protocol.ConversationInput, ready, overlap bool, now time.Time) (AgentInvocation, []protocol.Event, error) {
	return delegateAgent(ctx, db, node, parent, identity, arguments, selected, ready, overlap, now, nil)
}

// delegationOperation is the operation a delegation call runs: that of the
// core tool, or the one a package tool of the turn's captured packages is
// bound to. Core tool names never collide with package aliases.
func delegationOperation(ctx context.Context, db *sql.Conn, turn protocol.TurnID, name string) (protocol.ToolOperation, error) {
	switch name {
	case "spawn_agent":
		return protocol.ToolOperationDelegateAgent, nil
	case "guide_agent":
		return protocol.ToolOperationGuideAgent, nil
	}
	capture, err := readTurnCapture(ctx, db, turn)
	if err != nil {
		return "", err
	}
	for _, reference := range capture.Plugins {
		info, err := ReadPluginVersion(ctx, db, reference)
		if err != nil {
			return "", err
		}
		if operation := plugins.ToolOperation(info, name); operation != nil {
			return *operation, nil
		}
	}
	return "", nil
}
func delegateAgent(ctx context.Context, db *sql.Conn, node protocol.NodeID, parent protocol.TurnID, identity canonical.ToolIdentity, arguments json.RawMessage, selected *protocol.ConversationInput, ready, overlap bool, now time.Time, guidance *protocol.ConversationRun) (AgentInvocation, []protocol.Event, error) {
	empty := AgentInvocation{}
	operation, err := delegationOperation(ctx, db, parent, identity.Name)
	if err != nil {
		return empty, nil, err
	}
	guiding := operation == protocol.ToolOperationGuideAgent
	if operation != protocol.ToolOperationDelegateAgent && !guiding {
		return empty, nil, invalid("invalid delegation tool")
	}
	parentRun, err := activeAgentRun(ctx, db, parent)
	if err != nil {
		return empty, nil, err
	}
	previous, err := ReadSession(ctx, db, parentRun.Session)
	if err != nil {
		return empty, nil, err
	}
	if previous.Delegation != nil {
		return empty, nil, fault(protocol.ErrorCodePermissionDenied, "delegated children cannot delegate")
	}
	fullConv := FullConversationDiscussion(ctx, previous.Association)
	if DiscussionOnly(previous) && !fullConv {
		return empty, nil, fault(protocol.ErrorCodePermissionDenied, "discussion turns cannot delegate")
	}
	entry, part, _, err := locateAgentCall(ctx, db, parent, identity)
	if err != nil {
		return empty, nil, err
	}
	var existing bool
	if err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM agent_delegations WHERE parent_turn=?1 AND entry=?2 AND part=?3)", parent.String(), entry, part).Scan(&existing); err != nil {
		return empty, nil, err
	}
	if existing {
		return empty, nil, fault(protocol.ErrorCodeConflict, "child call was already admitted; execution was not replayed")
	}
	var args delegationArguments
	if guiding {
		var guide childGuidanceArguments
		if err = protocol.DecodeObject(arguments, &guide, []string{"session", "message"}, true); err != nil || guide.Session == nil {
			return empty, nil, invalid("invalid child guidance arguments")
		}
		args.Session, args.Task, args.Attachments = guide.Session, guide.Message, guide.Attachments
	} else if err = protocol.DecodeObject(arguments, &args, []string{"task"}, true); err != nil {
		return empty, nil, invalid("invalid delegation arguments")
	}
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(arguments, &fields)
	if value, ok := fields["session"]; ok && string(value) == "null" {
		return empty, nil, invalid("child session must not be null")
	}
	if args.Title != nil && (strings.TrimSpace(*args.Title) == "" || strings.ContainsAny(*args.Title, "\r\n")) {
		return empty, nil, invalid("invalid child title")
	}
	message := protocol.ConversationInput{Text: args.Task}
	if selected != nil {
		message = *selected
	} else if identity.Name == "spawn_agent" || identity.Name == "guide_agent" {
		_, explicit := fields["attachments"]
		message.Attachments, err = childAttachments(ctx, db, parent, args.Task, args.Attachments, explicit)
		if err != nil {
			return empty, nil, err
		}
	} else if _, ok := fields["attachments"]; ok {
		return empty, nil, invalid("package delegation cannot forward attachments")
	}
	if err = validateAgentInput(message); err != nil {
		return empty, nil, err
	}
	capture, err := readTurnCapture(ctx, db, parent)
	if err != nil {
		return empty, nil, err
	}
	if !DelegationAvailableFor(previous, capture, fullConv) {
		return empty, nil, fault(protocol.ErrorCodePermissionDenied, "delegation is unavailable for the captured conversation configuration")
	}
	var role *protocol.RoleProfile
	session := previous
	var provider *protocol.ConversationProvider
	var providerBody []byte
	if err = db.QueryRowContext(ctx, "SELECT provider FROM agent_runs WHERE turn=?1", parent.String()).Scan(&providerBody); err != nil {
		return empty, nil, err
	}
	if err = json.Unmarshal(providerBody, &provider); err != nil {
		return empty, nil, err
	}
	created := args.Session == nil
	inherit := parent
	if guidance != nil {
		inherit = guidance.Turn
	}
	var inheritModel, sessionChanged bool
	if created {
		session = protocol.DefaultSession()
		session.ID, session.Project, session.Worktree, session.Config, session.Revision = protocol.NewSessionID(), previous.Project, parentRun.Worktree, capture.Config, 1
		if args.Worktree != nil {
			if previous.Project == nil {
				return empty, nil, invalid("unassigned conversations cannot select another worktree")
			}
			var owns bool
			if err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM worktrees w WHERE w.id=?1 AND w.project=?2 AND NOT EXISTS(SELECT 1 FROM removed_worktrees r WHERE r.worktree=w.id))", args.Worktree.String(), previous.Project.String()).Scan(&owns); err != nil {
				return empty, nil, err
			}
			if !owns {
				return empty, nil, fault(protocol.ErrorCodeWrongTarget, "child worktree belongs to another project")
			}
			session.Worktree = *args.Worktree
		}
		if selected != nil && session.Worktree != parentRun.Worktree {
			return empty, nil, invalid("selected input cannot be delegated to another worktree")
		}
		if args.Role != nil {
			for _, candidate := range capture.Roles.Profiles {
				if candidate.Key == *args.Role {
					copy := candidate
					role = &copy
					break
				}
			}
			if role == nil {
				return empty, nil, invalid("role is not in the parent turn snapshot")
			}
			if role.ReadOnly {
				session.Config.Mode = protocol.WorkModePlan
			}
			model := role.Model
			if override, ok := capture.Roles.Models[role.ID]; ok {
				model = &override
			}
			if model != nil {
				provider = nil
				for _, candidate := range capture.Roles.Providers {
					if candidate.ID == model.Provider {
						copy := candidate
						provider = &copy
						break
					}
				}
				if provider == nil {
					return empty, nil, invalid("frozen role provider is missing")
				}
				session.Config, err = roleModelConfig(session.Config, *provider, *model)
				if err != nil {
					return empty, nil, err
				}
			}
		}
	} else {
		session, err = ReadSession(ctx, db, *args.Session)
		if err != nil {
			return empty, nil, err
		}
		origin, err := foundingDelegation(ctx, db, session.ID)
		if err != nil {
			return empty, nil, err
		}
		if origin == nil || origin.Session != parentRun.Session {
			return empty, nil, fault(protocol.ErrorCodeWrongTarget, "child belongs to another parent")
		}
		var busy bool
		if err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM agent_runs a JOIN turns t ON t.id=a.turn WHERE t.session=?1 AND (json_extract(a.body,'$.status') IN ('queued','running','stopping') OR json_extract(a.body,'$.status')='cancelled' AND json_extract(a.body,'$.finished_ms') IS NULL))", session.ID.String()).Scan(&busy); err != nil {
			return empty, nil, err
		}
		if busy && guidance == nil {
			return empty, nil, fault(protocol.ErrorCodeBusy, "child has active or pending work")
		}
		if args.Worktree != nil && *args.Worktree != session.Worktree {
			return empty, nil, fault(protocol.ErrorCodeConflict, "child worktree is immutable")
		}
		var owns bool
		if err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM worktrees w WHERE w.id=?1 AND NOT EXISTS(SELECT 1 FROM removed_worktrees r WHERE r.worktree=w.id))", session.Worktree.String()).Scan(&owns); err != nil {
			return empty, nil, err
		}
		if !owns {
			return empty, nil, fault(protocol.ErrorCodeNotFound, "child worktree is unavailable")
		}
		if !sameProject(previous.Project, session.Project) || previous.Project == nil && session.Worktree != parentRun.Worktree {
			return empty, nil, fault(protocol.ErrorCodeWrongTarget, "child belongs to another project or worktree")
		}
		if !withinSessionPermissions(capture.Config, session.Config) {
			return empty, nil, fault(protocol.ErrorCodePermissionDenied, "child exceeds parent permissions")
		}
		var fixedModel bool
		role, fixedModel, err = roleFromDelegation(ctx, db, *origin)
		if err != nil {
			return empty, nil, err
		}
		if _, explicit := fields["role"]; explicit {
			var chosen *protocol.RoleID
			if args.Role != nil {
				for _, candidate := range capture.Roles.Profiles {
					if candidate.Key == *args.Role {
						copy := candidate.ID
						chosen = &copy
						break
					}
				}
				if chosen == nil {
					return empty, nil, invalid("role is not in the parent turn snapshot")
				}
			}
			if chosen == nil && role != nil || chosen != nil && (role == nil || role.ID != *chosen) {
				return empty, nil, fault(protocol.ErrorCodeConflict, "child role is immutable")
			}
		}
		// A new task in an idle child inherits the calling turn's model.
		// Keep the child's own mode, worktree and tool options. Guidance
		// joins a running turn and must keep its frozen model.
		inheritModel = guidance == nil && !fixedModel
		before := session.Config
		if guidance == nil {
			session.Config.Permission = capture.Config.Permission
		}
		if inheritModel {
			session.Config.Provider, session.Config.Model = capture.Config.Provider, capture.Config.Model
			session.Config.Effort, session.Config.Features = capture.Config.Effort, capture.Config.Features
			session.Config.Credential = capture.Config.Credential
		} else if session.Profile != nil {
			copy := session.Profile.Provider
			provider = &copy
		} else {
			provider = nil
		}
		sessionChanged = !reflect.DeepEqual(before, session.Config)
	}
	if provider == nil {
		return empty, nil, fault(protocol.ErrorCodeNotConfigured, "captured child provider is unavailable")
	}
	captured, err := captureTurnProvider(ctx, db, *provider, session.Config.Model)
	if err != nil {
		return empty, nil, err
	}
	provider = &captured
	if (selected != nil || len(message.Attachments) > 0) && session.Worktree != parentRun.Worktree {
		return empty, nil, invalid("selected input and attachments require the parent worktree")
	}
	if created || inheritModel {
		profile := &protocol.SessionProfile{Source: node, Provider: *provider}
		sessionChanged = sessionChanged || inheritModel && !reflect.DeepEqual(session.Profile, profile)
		session.Profile = profile
	}
	if created {
		session.CreationOrder, err = NextCounter(ctx, db, CounterSessions)
		if err != nil {
			return empty, nil, err
		}
		var project any
		if session.Project != nil {
			project = session.Project.String()
		}
		if _, err = db.ExecContext(ctx, "INSERT INTO sessions(rowid,id,project,worktree,revision,owner) SELECT ?1,?2,?3,?4,1,owner FROM sessions WHERE id=?5", session.CreationOrder, session.ID.String(), project, session.Worktree.String(), previous.ID.String()); err != nil {
			return empty, nil, err
		}
		if err = insertSessionRevision(ctx, db, session); err != nil {
			return empty, nil, err
		}
		if _, err = db.ExecContext(ctx, "INSERT INTO session_media(session,body) SELECT ?1,body FROM session_media WHERE session=?2", session.ID.String(), previous.ID.String()); err != nil {
			return empty, nil, err
		}
		if args.Title != nil {
			body, e := encode(*args.Title)
			if e != nil {
				return empty, nil, e
			}
			if _, err = db.ExecContext(ctx, "INSERT INTO agent_state(owner,key,body) VALUES(?1,?2,?3)", session.ID.String(), sessionTitleKey, body); err != nil {
				return empty, nil, err
			}
		}
	} else if sessionChanged {
		session.Revision++
		if _, err = db.ExecContext(ctx, "UPDATE sessions SET revision=?2 WHERE id=?1", session.ID.String(), session.Revision); err != nil {
			return empty, nil, err
		}
		if err = insertSessionRevision(ctx, db, session); err != nil {
			return empty, nil, err
		}
	}
	turn := protocol.DefaultQueuedTurn()
	turn.ID, turn.Kind, turn.Session, turn.Request, turn.Revision, turn.Config, turn.Roles, turn.Plugins = protocol.NewTurnID(), protocol.ConversationRunKindTask, session.ID, capture.Request, session.Revision, session.Config, session.Roles, capture.Plugins
	if created && selected != nil && role != nil {
		input, err := queuedInvocationInput(ctx, db, parent)
		if err != nil {
			return empty, nil, err
		}
		roles, err := readInputRoles(input.Message)
		if err != nil {
			return empty, nil, err
		}
		if slices.ContainsFunc(roles, func(ref protocol.RoleReference) bool {
			return ref.ID == role.ID && ref.Revision == role.Revision
		}) {
			turn.Roles.ReplySpeaker = role.Name
		}
	}
	var hooks []byte
	if guidance != nil {
		// Guidance can join an already-admitted turn using its frozen settings.
		saved, e := readTurnCapture(ctx, db, guidance.Turn)
		if e != nil {
			return empty, nil, e
		}
		turn.Config, turn.Roles, turn.Plugins, turn.Revision = saved.Config, saved.Roles, saved.Plugins, saved.Revision
		turn.Roles.ReplySpeaker = ""
		if e = db.QueryRowContext(ctx, "SELECT provider,hooks FROM agent_runs WHERE turn=?1", guidance.Turn.String()).Scan(&providerBody, &hooks); e != nil {
			return empty, nil, e
		}
		if e = json.Unmarshal(providerBody, &provider); e != nil {
			return empty, nil, e
		}
	} else {
		hooks, err = captureHooks(ctx, db)
		if err != nil {
			return empty, nil, err
		}
	}
	seq, err := NextCounter(ctx, db, CounterTurns)
	if err != nil {
		return empty, nil, err
	}
	var caller, instructions []byte
	var compaction CompactionPolicy
	if err = db.QueryRowContext(ctx, "SELECT t.caller,t.instructions,a.compaction_percent,a.compaction_default FROM turns t JOIN agent_runs a ON a.turn=t.id WHERE t.id=?1", inherit.String()).Scan(&caller, &instructions, &compaction.Percent, &compaction.UseDefault); err != nil {
		return empty, nil, err
	}
	if guidance != nil {
		if err = db.QueryRowContext(ctx, "SELECT caller FROM turns WHERE id=?1", parent.String()).Scan(&caller); err != nil {
			return empty, nil, err
		}
	}
	plugins, err := encode(turn.Plugins)
	if err != nil {
		return empty, nil, err
	}
	roles, err := encode(turn.Roles)
	if err != nil {
		return empty, nil, err
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO turns(id,session,revision,request,caller,kind,plugins,roles,instructions,rowid,user) SELECT ?1,?2,?3,?4,?5,'task',?6,?7,?8,?9,user FROM turns WHERE id=?10", turn.ID.String(), session.ID.String(), turn.Revision, capture.Request.String(), caller, plugins, roles, instructions, seq, parent.String()); err != nil {
		return empty, nil, err
	}
	if err = inheritTurnOrigin(ctx, db, turn.ID, inherit); err != nil {
		return empty, nil, err
	}
	origin := protocol.Delegation{Session: parentRun.Session, Turn: parent, Entry: entry, Index: part, Overlap: overlap}
	if guidance != nil {
		// Guidance continues the running execution in its existing mode.
		prior, err := readDelegation(ctx, db, guidance.Turn)
		if err != nil {
			return empty, nil, err
		}
		origin.Overlap = prior != nil && prior.Overlap
	}
	if role != nil {
		origin.Role = &role.ID
	}
	body, err := encode(origin)
	if err != nil {
		return empty, nil, err
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO agent_delegations(turn,parent_turn,entry,part,body) VALUES(?1,?2,?3,?4,?5)", turn.ID.String(), parent.String(), entry, part, body); err != nil {
		return empty, nil, err
	}
	if err = BindTurnAttachments(ctx, db, turn.ID, message.Attachments); err != nil {
		return empty, nil, err
	}
	run := protocol.DefaultConversationRun()
	run.Turn, run.Session, run.Worktree, run.Kind, run.Sequence, run.Revision, run.Status = turn.ID, session.ID, session.Worktree, turn.Kind, seq, turn.Revision, protocol.ConversationStatusQueued
	body, err = encode(run)
	if err != nil {
		return empty, nil, err
	}
	providerBody, err = encode(provider)
	if err != nil {
		return empty, nil, err
	}
	input, err := encode(message)
	if err != nil {
		return empty, nil, err
	}
	// A child turn is admitted now and freezes the current media assignments.
	assignments, err := CaptureMedia(ctx, db)
	if err != nil {
		return empty, nil, err
	}
	media, err := encode(assignments)
	if err != nil {
		return empty, nil, err
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO agent_runs(turn,ready,body,provider,hooks,compaction_percent,input,media,compaction_default) VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9)", turn.ID.String(), ready, body, providerBody, hooks, compaction.Percent, input, media, compaction.UseDefault); err != nil {
		return empty, nil, err
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO conversation_turns(session,turn) VALUES(?1,?2)", session.ID.String(), turn.ID.String()); err != nil {
		return empty, nil, err
	}
	if err = bumpQueue(ctx, db, session.ID); err != nil {
		return empty, nil, err
	}
	if _, err = db.ExecContext(ctx, "UPDATE agent_queues SET paused=0 WHERE session=?1", session.ID.String()); err != nil {
		return empty, nil, err
	}
	if guidance != nil {
		if _, err = db.ExecContext(ctx, "INSERT INTO agent_pending(turn,position,revision,request,caller) SELECT ?1,coalesce(max(p.position),0)+1,1,?2,?3 FROM agent_pending p JOIN turns t ON t.id=p.turn WHERE t.session=?4", turn.ID.String(), capture.Request.String(), caller, session.ID.String()); err != nil {
			return empty, nil, err
		}
		if err = tagGuidance(ctx, db, turn.ID, guidance.Turn); err != nil {
			return empty, nil, err
		}
	}
	inv := AgentInvocation{Session: session, Run: run, Turn: turn, Message: message, Provider: provider}
	inv.User, err = CurrentUser(ctx, db)
	if err != nil {
		return empty, nil, err
	}
	inv.StorageUser, err = CapturedUser(ctx, db)
	if err != nil {
		return empty, nil, err
	}
	if err = captureAssistant(ctx, db, &inv); err != nil {
		return empty, nil, err
	}
	originCopy := &origin
	inv.Session.Delegation = &originCopy
	events := []protocol.Event{}
	if created {
		events = append(events, protocol.Event{Kind: "session_changed", Data: inv.Session})
	} else if sessionChanged {
		// Session observers keep the founding delegation. Only the new
		// invocation belongs to the current call.
		events = append(events, protocol.Event{Kind: "session_changed", Data: session})
	}
	if guidance != nil {
		changed, err := activityEvent(ctx, db, parentRun.Session)
		return inv, append(events, changed...), err
	}
	changed, err := RegisterChildBackground(ctx, db, parentRun, run, func() string {
		if args.Title != nil {
			return *args.Title
		}
		return args.Task
	}(), now)
	events = append(events, changed...)
	return inv, events, err
}
func ReadChildRole(ctx context.Context, db *sql.Conn, turn protocol.TurnID) (*protocol.RoleProfile, error) {
	run, err := ReadAgentRun(ctx, db, turn)
	if err != nil {
		return nil, err
	}
	origin, err := foundingDelegation(ctx, db, run.Session)
	if err != nil || origin == nil {
		return nil, err
	}
	current, err := readDelegation(ctx, db, turn)
	if err != nil {
		return nil, err
	}
	if current == nil || current.Session != origin.Session || !sameAssistant(current.Role, origin.Role) {
		return nil, invalid("child ownership differs from its founding delegation")
	}
	if origin.Role == nil {
		return nil, nil
	}
	role, _, err := roleFromDelegation(ctx, db, *origin)
	return role, err
}

// The founding roster determines whether this child has an explicit model.
// A member override can pin even the same model the parent used at creation.
func roleFromDelegation(ctx context.Context, db *sql.Conn, origin protocol.Delegation) (*protocol.RoleProfile, bool, error) {
	if origin.Role == nil {
		return nil, false, nil
	}
	parent, err := readTurnCapture(ctx, db, origin.Turn)
	if err != nil {
		return nil, false, err
	}
	for _, role := range parent.Roles.Profiles {
		if role.ID == *origin.Role {
			_, override := parent.Roles.Models[role.ID]
			return &role, override || role.Model != nil, nil
		}
	}
	// A child whose role its parent's roster no longer names runs, and reads,
	// as a child of the turn's own model: a Bot is the only kind of role.
	return nil, false, nil
}
