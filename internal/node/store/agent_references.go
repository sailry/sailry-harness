package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/node/agent/operations"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type AgentHistorySource struct {
	Caller  protocol.NodeID
	Session protocol.SessionID
	Turn    protocol.TurnID
}
type agentReferenceList struct {
	Text           *string `json:"text"`
	Since          *int64  `json:"since_ms"`
	Until          *int64  `json:"until_ms"`
	Before         *uint64 `json:"before"`
	Revision       *string `json:"revision"`
	IncludeCurrent bool    `json:"include_current"`
	Limit          *uint16 `json:"limit"`
}
type agentReferenceRead struct {
	Session       protocol.SessionID `json:"session"`
	Mode          *string            `json:"mode"`
	IncludeTools  bool               `json:"include_tools"`
	Before        *protocol.TurnID   `json:"before"`
	Turn          *protocol.TurnID   `json:"turn"`
	Revision      *uint64            `json:"revision"`
	BeforeEntry   *uint64            `json:"before_entry"`
	EntrySequence *uint64            `json:"entry_sequence"`
	Limit         *uint64            `json:"limit"`
}
type agentReferenceSearch struct {
	Session       protocol.SessionID `json:"session"`
	Text          string             `json:"text"`
	CaseSensitive bool               `json:"case_sensitive"`
	Before        *uint64            `json:"before"`
	Revision      *uint64            `json:"revision"`
	Limit         *uint16            `json:"limit"`
}

func ReadAgentReference(ctx context.Context, db *sql.Conn, node protocol.NodeID, source AgentHistorySource, kind string, arguments json.RawMessage) (json.RawMessage, error) {
	run, err := activeAgentRun(ctx, db, source.Turn)
	if err != nil {
		return nil, err
	}
	var caller []byte
	if err = db.QueryRowContext(ctx, "SELECT caller FROM turns WHERE id=?1", source.Turn.String()).Scan(&caller); err != nil {
		return nil, err
	}
	if run.Session != source.Session || string(caller) != string(source.Caller[:]) {
		return nil, fault(protocol.ErrorCodePermissionDenied, "history read does not belong to this invocation")
	}
	session, err := ReadSession(ctx, db, source.Session)
	if err != nil {
		return nil, err
	}
	// A delegated worker is a separate session. Its history tools retain
	// the originating contact's scope even though the worker has no binding.
	if session.Project == nil && session.Delegation != nil && *session.Delegation != nil {
		parent, err := ReadSession(ctx, db, (*session.Delegation).Session)
		if err != nil {
			return nil, err
		}
		session.Association = parent.Association
	}
	visible := func(target protocol.SessionID) error {
		if err := CheckSessionAccess(ctx, db, target); err != nil {
			return err
		}
		other, err := ReadSession(ctx, db, target)
		if err != nil {
			return err
		}
		if !sameProject(other.Project, session.Project) {
			return fault(protocol.ErrorCodeWrongTarget, "conversation belongs to another project")
		}
		if sameHistoryContact(session, other) {
			return nil
		}
		// Only a structured reference in the admitted user input grants an
		// exception. A model-supplied ID or a mention on a past turn cannot.
		if run.TurnOrigin == nil && session.Delegation == nil {
			input, err := queuedInvocationInput(ctx, db, source.Turn)
			if err != nil {
				return err
			}
			if input.Message.ExternalSender == nil {
				for _, ref := range input.Message.References {
					if ref.Target.Kind == "session" && (ref.Node == nil || *ref.Node == node) {
						if id, ok := protocol.DataAs[protocol.SessionID](ref.Target.Data); ok && id == target {
							return nil
						}
					}
				}
			}
		}
		return fault(protocol.ErrorCodePermissionDenied, "conversation is outside this contact's history")
	}
	switch kind {
	case "list_sessions":
		var options agentReferenceList
		if err = protocol.DecodeObject(arguments, &options, []string{}, true); err != nil {
			return nil, invalid("invalid session directory arguments")
		}
		return readAgentDirectory(ctx, db, node, session, options)
	case "read_session":
		var options agentReferenceRead
		if err = protocol.DecodeObject(arguments, &options, []string{"session"}, true); err != nil {
			return nil, invalid("invalid session history arguments")
		}
		if err = visible(options.Session); err != nil {
			return nil, err
		}
		return readAgentReferenceHistory(ctx, db, options)
	case "search_session":
		var options agentReferenceSearch
		if err = protocol.DecodeObject(arguments, &options, []string{"session", "text"}, true); err != nil {
			return nil, invalid("invalid session search arguments")
		}
		if err = visible(options.Session); err != nil {
			return nil, err
		}
		if err = checkReferenceRevision(ctx, db, options.Session, options.Revision, options.Before != nil); err != nil {
			return nil, err
		}
		limit := uint16(20)
		if options.Limit != nil {
			limit = *options.Limit
		}
		page, e := searchAgentConversation(ctx, db, options.Session, protocol.ConversationSearchQuery{Text: options.Text, CaseSensitive: options.CaseSensitive, Before: options.Before, Limit: limit})
		if e != nil {
			return nil, e
		}
		return encode(page)
	}
	return nil, invalid("unknown session history query")
}

// Directory identity is stable across model and roster changes. Other
// conversations continue to use the ordinary user and project boundary.
func historyContact(source protocol.Session) protocol.ConversationAssociation {
	if source.Project == nil && source.Association.IsDirectoryDiscussion() {
		return *source.Association
	}
	return protocol.ConversationAssociation{}
}

func sameHistoryContact(source, target protocol.Session) bool {
	a := historyContact(source)
	return a.Directory == "" || source.ID == target.ID ||
		target.Association != nil && a.Directory == target.Association.Directory && a.SameIdentity(*target.Association)
}

func sameProject(a, b *protocol.ProjectID) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}
func checkReferenceRevision(ctx context.Context, db *sql.Conn, session protocol.SessionID, expected *uint64, required bool) error {
	if expected == nil && !required {
		return nil
	}
	_, err := readReferenceSnapshotRevision(ctx, db, session, expected, required)
	return err
}
func referenceCursorSession(ctx context.Context, db *sql.Conn, before uint64, source protocol.Session) error {
	if before == 0 || before > math.MaxInt64 {
		return invalid("session directory bounds are invalid")
	}
	var text string
	if err := db.QueryRowContext(ctx, "SELECT id FROM sessions WHERE rowid=?1 AND state!='removed'", before).Scan(&text); errors.Is(err, sql.ErrNoRows) {
		return fault(protocol.ErrorCodeNotFound, "session cursor is unavailable")
	} else if err != nil {
		return err
	}
	id, err := protocol.ParseSessionID(text)
	if err != nil {
		return err
	}
	if err := CheckSessionAccess(ctx, db, id); err != nil {
		return err
	}
	session, err := ReadSession(ctx, db, id)
	if err != nil {
		return err
	}
	if !sameProject(session.Project, source.Project) {
		return fault(protocol.ErrorCodeWrongTarget, "conversation belongs to another project")
	}
	if !sameHistoryContact(source, session) {
		return fault(protocol.ErrorCodePermissionDenied, "session cursor is outside this contact's history")
	}
	return nil
}

// ReadAgentProjectReferenceName resolves only mention metadata; the project's
// worktree and filesystem path are not part of a conversation reference.
func ReadAgentProjectReferenceName(ctx context.Context, db *sql.Conn, id protocol.ProjectID) (string, error) {
	if id == (protocol.ProjectID{}) {
		return "", invalid("project reference requires a project ID")
	}
	if err := CheckProjectAccess(ctx, db, id, false); err != nil {
		return "", err
	}
	var name string
	err := db.QueryRowContext(ctx, `SELECT name FROM projects WHERE id=?1 AND id NOT IN (SELECT project FROM removed_projects)`, id.String()).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fault(protocol.ErrorCodeNotFound, "referenced project is unavailable")
	}
	return name, err
}

// Project mention labels are resolved from the authenticated user's current
// catalog. A remote ID has meaning only together with its paired executor.
func ProjectMentionName(ctx context.Context, db *sql.Conn, peer *protocol.NodeID, id protocol.ProjectID) (string, error) {
	if peer == nil {
		return ReadAgentProjectReferenceName(ctx, db, id)
	}
	if id == (protocol.ProjectID{}) || *peer == (protocol.NodeID{}) {
		return "", invalid("invalid project reference")
	}
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return "", err
	}
	if !user.Local {
		return "", projectTaskDenied()
	}
	if _, err = SyncPeer(ctx, db, protocol.NodeID{}, *peer, "executor"); err != nil {
		return "", err
	}
	var name string
	err = db.QueryRowContext(ctx, `SELECT json_extract(p.value,'$.name') FROM resource_catalog_sources s, json_each(s.body,'$.projects') p WHERE s.user=? AND s.source=? AND json_extract(p.value,'$.id')=?`, user.ID.String(), peer[:], id.String()).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fault(protocol.ErrorCodeNotFound, "referenced executor project is unavailable")
	}
	return name, err
}

// validateAgentReferences checks every reference of an input before its turn
// is admitted. captured names the packages of an already admitted turn, whose
// config and roster the session then carries; a new turn resolves the current
// packages. A team recipient is valid only on the independent turn it routes.
func validateAgentReferences(ctx context.Context, db *sql.Conn, session protocol.Session, message protocol.ConversationInput, captured []protocol.PluginReference, team *protocol.TeamReference) error {
	var targets []string
	var recipient string
	var matchedTeam bool
	multiAgent := allowMultiAgentRecipients(session)
	agentIDs := map[protocol.RoleID]bool{}
	for _, reference := range message.References {
		kind := reference.Target.Kind
		if kind == "agent" || kind == "team" {
			if recipient == "agent" && kind == "agent" {
				if !multiAgent {
					return invalid(frozenRoleRecipientMessage)
				}
			} else if recipient != "" {
				return invalid("select at most one agent or team recipient")
			}
			recipient = kind
		}
		if kind == "team" {
			if team == nil {
				return fault(protocol.ErrorCodePermissionDenied, "a team recipient requires an independent turn in a native group chat")
			}
			if selected, ok := protocol.DataAs[protocol.TeamReference](reference.Target.Data); !ok || selected != *team {
				return invalid("queued input cannot change the team recipient")
			}
			matchedTeam = true
		}
		target, err := encode(reference.Target)
		if err != nil {
			return err
		}
		if reference.Node != nil {
			if kind != "project_ref" {
				return invalid("only project references can specify an executor")
			}
			target = append(target, reference.Node[:]...)
		}
		if strings.TrimSpace(reference.Label) == "" || len(reference.Label) > 512 || slices.Contains(targets, string(target)) {
			return invalid("references require distinct targets and bounded labels")
		}
		targets = append(targets, string(target))
		if session.Config.Resource != nil && session.Config.Assistant == nil && kind != "database" && kind != "ssh" && kind != "session" && kind != "attachment" {
			return fault(protocol.ErrorCodePermissionDenied, "connection conversations only accept connection references")
		}
		switch kind {
		case "plugin":
			name, _ := protocol.DataAs[string](reference.Target.Data)
			if err = validateReferencedPlugin(ctx, db, session, name, nil, captured); err != nil {
				return err
			}
		case "skill":
			skill, _ := protocol.DataAs[protocol.ConversationReferenceTargetSkillPayload](reference.Target.Data)
			if err = validateReferencedPlugin(ctx, db, session, skill.Package, &skill.Name, captured); err != nil {
				return err
			}
		case "ssh":
			id, _ := protocol.DataAs[protocol.SshID](reference.Target.Data)
			available, err := ReadConnectionCatalog(ctx, db, session.ID)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(available.Ssh, func(profile protocol.SshProfile) bool { return profile.ID == id }) {
				return fault(protocol.ErrorCodePermissionDenied, "referenced SSH connection is not available to this conversation")
			}
		case "database":
			selected, _ := protocol.DataAs[protocol.ConversationReferenceTargetDatabasePayload](reference.Target.Data)
			available, err := ReadConnectionCatalog(ctx, db, session.ID)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(available.Databases, func(profile protocol.DatabaseProfile) bool { return profile.ID == selected.Connection }) {
				return fault(protocol.ErrorCodePermissionDenied, "referenced database is not available to this conversation")
			}
			bounded := func(name string) bool { return name != "" && len(name) <= 256 }
			if selected.Database != nil && !bounded(*selected.Database) ||
				selected.Table != nil && (selected.Database == nil || !bounded(selected.Table.Schema) || !bounded(selected.Table.Name)) {
				return invalid("invalid database reference")
			}
		case "project_ref":
			id, _ := protocol.DataAs[protocol.ProjectID](reference.Target.Data)
			if _, err = ProjectMentionName(ctx, db, reference.Node, id); err != nil {
				return err
			}
		case "entity":
			entity, _ := protocol.DataAs[protocol.ConversationReferenceTargetEntityPayload](reference.Target.Data)
			if strings.TrimSpace(entity.Type) == "" || len(entity.Type) > 64 ||
				strings.TrimSpace(entity.ID) == "" || len(entity.ID) > 128 ||
				len(entity.Project) > 128 || len(entity.Summary) > 512 {
				return invalid("invalid entity reference")
			}
		case "file", "directory":
			path, _ := protocol.DataAs[string](reference.Target.Data)
			if err = core.CheckFilePath(path); err != nil {
				return err
			}
		case "agent":
			selected, _ := protocol.DataAs[protocol.RoleReference](reference.Target.Data)
			if agentIDs[selected.ID] {
				return invalid("references require distinct targets and bounded labels")
			}
			agentIDs[selected.ID] = true
			if !slices.ContainsFunc(session.Roles.Profiles, func(profile protocol.RoleProfile) bool {
				return profile.ID == selected.ID && profile.Revision == selected.Revision
			}) {
				return invalid(frozenRoleRecipientMessage)
			}
			directoryGroup := session.Association.IsDirectoryDiscussion() && session.Association.Directory == DirectoryTeam && session.Roles.SelectedRole != (protocol.RoleID{})
			if !session.Association.IsGroupChat() && !IsTeamBotDiscussion(session) && !directoryGroup && !DelegationAvailable(session, protocol.QueuedTurn{Roles: session.Roles, Config: session.Config}) {
				return fault(protocol.ErrorCodePermissionDenied, "selected agent cannot delegate in this conversation")
			}
		case "session":
			id, _ := protocol.DataAs[protocol.SessionID](reference.Target.Data)
			target, err := ReadSession(ctx, db, id)
			if err != nil {
				return err
			}
			if err := CheckSessionAccess(ctx, db, id); err != nil {
				return err
			}
			if !sameProject(target.Project, session.Project) {
				return fault(protocol.ErrorCodeWrongTarget, "conversation belongs to another project")
			}
		case "attachment":
			id, _ := protocol.DataAs[protocol.AttachmentID](reference.Target.Data)
			if !slices.Contains(message.Attachments, id) {
				return invalid("attachment references require an attachment of the same input")
			}
		}
	}
	if team != nil && !matchedTeam {
		return invalid("queued input cannot remove the team recipient")
	}
	return nil
}

// validateReferencedPlugin admits a plugin or skill reference only for a
// package the turn freezes that an agent can use, or a compile-time native
// module skill.
func validateReferencedPlugin(ctx context.Context, db *sql.Conn, session protocol.Session, name string, skill *string, captured []protocol.PluginReference) error {
	if skill != nil && !plugins.SkillsEnabled {
		return plugins.SkillsUnavailable()
	}
	if skill != nil && hasNativeSkill(ctx, name, *skill) {
		return nil
	}
	references := captured
	if captured == nil {
		var err error
		if references, err = captureTurnPlugins(ctx, db, session.Config.Assistant); err != nil {
			return err
		}
	}
	index := slices.IndexFunc(references, func(reference protocol.PluginReference) bool { return reference.Name == name })
	if index < 0 {
		return invalid("referenced plugin is disabled or unavailable")
	}
	var scope protocol.PluginScope
	var skills []protocol.PluginSkill
	if info, err := ReadPluginVersion(ctx, db, references[index]); err == nil {
		skills = info.Skills
		if info.Extension != nil {
			scope = info.Extension.Scope
		}
	} else {
		// Before the first inventory a turn freezes the bundled packages.
		catalog, e := operations.Bundled()
		if e != nil {
			return e
		}
		bundled := slices.IndexFunc(catalog.Packages, func(value operations.Package) bool {
			return value.Reference.Name == references[index].Name && value.Reference.Digest == references[index].Digest
		})
		if bundled < 0 {
			return err
		}
		if err := plugins.EnsureCompatible(plugins.InfoCompatibility(protocol.PluginInfo{Requirements: catalog.Packages[bundled].Requirements}, plugins.RuntimeFromContext(ctx))); err != nil {
			return err
		}
		scope, skills = catalog.Packages[bundled].Scope, catalog.Packages[bundled].Skills
	}
	if scope == protocol.PluginScopeDesktop {
		return invalid("desktop-only plugins cannot be referenced by an agent")
	}
	if skill != nil && !slices.ContainsFunc(skills, func(candidate protocol.PluginSkill) bool { return candidate.Name == *skill }) {
		return invalid("referenced skill is unavailable in this plugin version")
	}
	return nil
}
