package client

import (
	"bytes"
	"cmp"
	"reflect"
	"slices"

	"github.com/sailry/sailry-harness/internal/protocol"
)

type Apply uint8

const (
	Applied Apply = iota
	Ignored
	Recover
)

// Projection reduces one Node's committed updates for one subscription generation.
type Projection struct {
	node       protocol.NodeID
	generation uint64
	snapshot   *protocol.Snapshot
	sessionIDs map[protocol.SessionID]struct{}
	recovery   bool
	changes    pluginChangeCursors
	admissions map[chan protocol.TurnSummary]protocol.RequestID
	resources  uint64
	directory  uint64
	credential uint64
	follow     uint64
	providers  uint64
	// A directory read can lead the event stream for providers and quotas only.
	providerCursor uint64
	// removed are the latest removedLimit sessions the Node's committed
	// sessions_removed events named, in order, and removals counts every one
	// named. A snapshot no longer listing a session adds nothing: a
	// permission withdrawn hides a session without removing it.
	removed  []protocol.SessionID
	removals uint64
}

// removedLimit bounds the removals kept for readers. One that falls further
// behind misses the oldest, and keeps whatever it would have forgotten.
const removedLimit = 1024

func NewProjection(node protocol.NodeID, generation uint64) *Projection {
	return &Projection{node: node, generation: generation, recovery: true}
}

func (projection *Projection) Snapshot() *protocol.Snapshot {
	if projection.snapshot == nil {
		return nil
	}
	snapshot := copyValue(*projection.snapshot)
	return &snapshot
}

func (projection *Projection) Reconnect(generation uint64) error {
	if generation <= projection.generation {
		return fault(protocol.ErrorCodeInvalidRequest, "connection generation must increase")
	}
	projection.generation, projection.recovery = generation, true
	return nil
}

// ReconnectResume advances the subscription generation while keeping the
// existing snapshot eligible for incremental event catch-up from its cursor.
func (projection *Projection) ReconnectResume(generation uint64) error {
	if generation <= projection.generation {
		return fault(protocol.ErrorCodeInvalidRequest, "connection generation must increase")
	}
	projection.generation = generation
	projection.recovery = projection.snapshot == nil
	return nil
}

// SeedSnapshot installs a locally persisted snapshot before the first live
// subscription so a client can attempt cursor-based resume on cold startup.
func (projection *Projection) SeedSnapshot(snapshot protocol.Snapshot) error {
	if projection.snapshot != nil {
		return nil
	}
	if snapshot.Node != projection.node {
		return fault(protocol.ErrorCodeWrongTarget, "snapshot belongs to another Node")
	}
	if snapshot.Cursor == 0 {
		return nil
	}
	cloned := copyValue(snapshot)
	cloned.ProjectTaskWorkCursor = cloned.Cursor
	cloned.Terminals = cowDeleteFunc(cloned.Terminals, terminalFinished)
	retainQuotas(&cloned)
	if err := projection.changes.reset(cloned); err != nil {
		return err
	}
	projection.providerCursor = cloned.Cursor
	projection.snapshot = &cloned
	projection.recovery = false
	projection.sessionIDs = make(map[protocol.SessionID]struct{}, len(cloned.Sessions))
	for _, session := range cloned.Sessions {
		projection.sessionIDs[session.ID] = struct{}{}
	}
	return nil
}

// ResumeState returns the snapshot cursor and user ID eligible for node_resume.
func (projection *Projection) ResumeState() (uint64, *protocol.UserID, bool) {
	if projection.snapshot == nil || projection.snapshot.Cursor == 0 {
		return 0, nil, false
	}
	var user *protocol.UserID
	if projection.snapshot.User != nil {
		id := projection.snapshot.User.ID
		user = &id
	}
	return projection.snapshot.Cursor, user, true
}

func (projection *Projection) Apply(generation uint64, update protocol.Update) (Apply, error) {
	if generation != projection.generation {
		return Ignored, nil
	}
	switch update.Kind {
	case "reset_required":
		projection.recovery = true
		return Recover, nil
	case "snapshot":
		snapshot, err := payload[protocol.Snapshot](update.Data)
		if err != nil {
			return Ignored, err
		}
		if snapshot.Node != projection.node {
			return Ignored, fault(protocol.ErrorCodeWrongTarget, "update belongs to another Node")
		}
		if !projection.recovery && projection.snapshot != nil && snapshot.Cursor < projection.snapshot.Cursor {
			return Ignored, nil
		}
		snapshot = copyValue(snapshot)
		snapshot.ProjectTaskWorkCursor = snapshot.Cursor
		if !projection.recovery && snapshot.Cursor < projection.providerCursor {
			snapshot.Providers = projection.snapshot.Providers
			snapshot.ProviderQuotas = projection.snapshot.ProviderQuotas
		} else {
			projection.providerCursor = snapshot.Cursor
		}
		snapshot.Terminals = cowDeleteFunc(snapshot.Terminals, terminalFinished)
		retainQuotas(&snapshot)
		if err := projection.changes.reset(snapshot); err != nil {
			return Ignored, err
		}
		projection.follow++
		if previous := projection.snapshot; previous == nil ||
			!reflect.DeepEqual(previous.Projects, snapshot.Projects) ||
			!reflect.DeepEqual(previous.Worktrees, snapshot.Worktrees) {
			projection.resources++
		}
		if previous := projection.snapshot; previous == nil || !reflect.DeepEqual(previous.Providers, snapshot.Providers) {
			projection.providers++
		}
		for _, turn := range snapshot.Turns {
			if len(projection.admissions) == 0 {
				break
			}
			projection.observeAdmission(turn)
		}
		projection.snapshot, projection.recovery = &snapshot, false
		projection.sessionIDs = make(map[protocol.SessionID]struct{}, len(snapshot.Sessions))
		for _, session := range snapshot.Sessions {
			projection.sessionIDs[session.ID] = struct{}{}
		}
		projection.credential++
		return Applied, nil
	case "event":
		envelope, err := payload[protocol.EventEnvelope](update.Data)
		if err != nil {
			return Ignored, err
		}
		return projection.applyEvent(envelope, projection.snapshot)
	case "events":
		batch, err := payload[protocol.UpdateEventsPayload](update.Data)
		if err != nil {
			return Ignored, err
		}
		if projection.snapshot == nil || projection.recovery {
			projection.recovery = true
			return Recover, nil
		}
		if len(batch.Events) == 0 {
			return Applied, nil
		}
		result := Ignored
		published := projection.snapshot
		for _, envelope := range batch.Events {
			applied, err := projection.applyEvent(envelope, published)
			if err != nil || applied == Recover {
				return applied, err
			}
			if applied == Applied {
				result = Applied
			}
		}
		return result, nil
	default:
		// A kind of update this build does not declare carries nothing it
		// projects.
		if _, undeclared := update.Data.(protocol.UnknownVariant); undeclared {
			return Ignored, nil
		}
		return Ignored, fault(protocol.ErrorCodeInvalidRequest, "resource update on Node subscription")
	}
}

func (projection *Projection) applyEvent(envelope protocol.EventEnvelope, published *protocol.Snapshot) (Apply, error) {
	if envelope.Node != projection.node {
		return Ignored, fault(protocol.ErrorCodeWrongTarget, "update belongs to another Node")
	}
	if projection.snapshot == nil {
		projection.recovery = true
		return Recover, nil
	}
	if envelope.Cursor <= projection.snapshot.Cursor {
		return Ignored, nil
	}
	if projection.recovery || projection.snapshot.Cursor == ^uint64(0) || projection.snapshot.Cursor+1 != envelope.Cursor {
		projection.recovery = true
		return Recover, nil
	}
	switch envelope.Event.Kind {
	case "provider_changed", "provider_removed", "provider_quota_changed":
		if envelope.Cursor <= projection.providerCursor {
			next := *projection.snapshot
			next.Cursor = envelope.Cursor
			projection.snapshot = &next
			return Applied, nil
		}
	}
	settled, removed, err := projection.settledChange(envelope.Event)
	if err != nil {
		return Ignored, err
	}
	next := *projection.snapshot
	event := envelope.Event
	if event.Kind == "project_task_work_changed" {
		next.ProjectTaskWorkCursor = envelope.Cursor
		event = protocol.Event{Kind: "cursor"}
	}
	recover, err := projection.reduce(&next, copyValue(event), published.Sessions)
	if err != nil {
		return Ignored, err
	}
	switch envelope.Event.Kind {
	case "projection_invalidated", "project_registered", "project_changed", "project_removed", "worktree_registered", "worktree_removed", "knowledge_collections_changed":
		projection.resources++
	case "resource_catalog_changed":
		projection.directory++
	case "configuration_follow_changed":
		projection.follow++
	}
	if recover {
		projection.recovery = true
		return Recover, nil
	}
	if err := projection.changes.observe(envelope.Event, envelope.Cursor, settled, removed); err != nil {
		projection.recovery = true
		return Ignored, err
	}
	next.Cursor = envelope.Cursor
	projection.snapshot = &next
	switch envelope.Event.Kind {
	case "credential_changed":
		projection.credential++
	case "provider_changed", "provider_removed":
		projection.providers++
	}
	return Applied, nil
}

func terminalFinished(terminal protocol.TerminalInfo) bool {
	switch terminal.Status.Kind {
	case "closed", "stopped", "exited", "failed":
		return true
	default:
		return false
	}
}

// reduce updates a copy-on-write Snapshot value without mutating any slice
// reachable from previously published snapshots, so read-only callers can share
// unchanged fields safely.
func (projection *Projection) reduce(snapshot *protocol.Snapshot, event protocol.Event, published []protocol.Session) (bool, error) {
	switch event.Kind {
	case "projection_invalidated":
		return true, nil
	case "cursor":
		return false, nil
	case "project_registered", "project_changed", "project_removed":
		// Registration also creates the main worktree in the same transaction.
		return true, nil
	case "session_changed":
		session, err := payload[protocol.Session](event.Data)
		if err != nil {
			return false, err
		}
		if session.Project == nil && !slices.ContainsFunc(snapshot.Worktrees, func(worktree protocol.Worktree) bool { return worktree.ID == session.Worktree }) {
			return true, nil
		}
		projection.updateSession(snapshot, session)
	case "sessions_removed":
		ids, err := payload[[]protocol.SessionID](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.Sessions = cowDeleteFunc(snapshot.Sessions, func(session protocol.Session) bool { return slices.Contains(ids, session.ID) })
		for _, id := range ids {
			delete(projection.sessionIDs, id)
		}
		snapshot.Turns = cowDeleteFunc(snapshot.Turns, func(turn protocol.TurnSummary) bool { return slices.Contains(ids, turn.Session) })
		projection.removals += uint64(len(ids))
		projection.removed = append(projection.removed, ids...)
		if over := len(projection.removed) - removedLimit; over > 0 {
			projection.removed = slices.Clone(projection.removed[over:])
		}
	case "sessions_reordered":
		ids, err := payload[[]protocol.SessionID](event.Data)
		if err != nil {
			return false, err
		}
		positions := make(map[protocol.SessionID]int, len(ids))
		for index, id := range ids {
			positions[id] = index
		}
		if len(positions) != len(ids) || len(positions) != len(snapshot.Sessions) {
			return true, nil
		}
		for _, session := range snapshot.Sessions {
			if _, exists := positions[session.ID]; !exists {
				return true, nil
			}
		}
		reordered := slices.Clone(snapshot.Sessions)
		slices.SortStableFunc(reordered, func(a, b protocol.Session) int { return cmp.Compare(positions[a.ID], positions[b.ID]) })
		snapshot.Sessions = reordered
	case "session_rewound":
		change, err := payload[protocol.EventSessionRewoundPayload](event.Data)
		if err != nil {
			return false, err
		}
		if change.Session == nil {
			return false, fault(protocol.ErrorCodeInvalidRequest, "session update is missing its session")
		}
		projection.updateSession(snapshot, *change.Session)
		if change.Backup != nil && *change.Backup != nil {
			projection.updateSession(snapshot, **change.Backup)
		}
	case "defaults_changed":
		defaults, err := payload[protocol.Defaults](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.Defaults = defaults
	case "worktree_registered":
		worktree, err := payload[protocol.Worktree](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.Worktrees = cowAppend(cowDeleteFunc(snapshot.Worktrees, func(item protocol.Worktree) bool { return item.ID == worktree.ID }), worktree)
	case "worktree_removed":
		change, err := payload[protocol.EventWorktreeRemovedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.Worktrees = cowDeleteFunc(snapshot.Worktrees, func(item protocol.Worktree) bool { return item.ID == change.ID })
		snapshot.Terminals = cowDeleteFunc(snapshot.Terminals, func(item protocol.TerminalInfo) bool { return item.Worktree != nil && *item.Worktree == change.ID })
	case "conversation_changed":
		change, err := payload[protocol.EventConversationChangedPayload](event.Data)
		if err != nil {
			return false, err
		}
		if change.Activity == nil {
			return false, fault(protocol.ErrorCodeInvalidRequest, "conversation update is missing its activity")
		}
		for index := range snapshot.Sessions {
			if snapshot.Sessions[index].ID == change.Session {
				// Tool events can repeat the same activity. Still advance the
				// cursor and prune turns, but copy the list only on the first
				// actual change in this batch. No intermediate state escapes Apply.
				if reflect.DeepEqual(&snapshot.Sessions[index].Activity, change.Activity) {
					break
				}
				if len(published) > 0 && &snapshot.Sessions[0] == &published[0] {
					snapshot.Sessions = slices.Clone(snapshot.Sessions)
				}
				snapshot.Sessions[index].Activity = *change.Activity
				break
			}
		}
		pruneSessionTurns(snapshot, change.Session, *change.Activity)
	case "task_started":
		change, err := payload[protocol.EventTaskStartedPayload](event.Data)
		if err != nil {
			return false, err
		}
		if change.Session == nil {
			return false, fault(protocol.ErrorCodeInvalidRequest, "task update is missing its session")
		}
		projection.observeAdmission(turnSummary(change.Turn))
		if !slices.ContainsFunc(snapshot.Worktrees, func(item protocol.Worktree) bool { return item.ID == change.Session.Worktree }) {
			return true, nil
		}
		projection.updateSession(snapshot, *change.Session)
		updateTurn(snapshot, change.Turn)
	case "turn_queued":
		change, err := payload[protocol.EventTurnQueuedPayload](event.Data)
		if err != nil {
			return false, err
		}
		if change.Activity == nil {
			return false, fault(protocol.ErrorCodeInvalidRequest, "queued turn update is missing its activity")
		}
		projection.observeAdmission(turnSummary(change.Turn))
		var sessions []protocol.Session
		for index := range snapshot.Sessions {
			if snapshot.Sessions[index].ID == change.Turn.Session {
				if sessions == nil {
					sessions = slices.Clone(snapshot.Sessions)
				}
				sessions[index].Activity = *change.Activity
			}
		}
		if sessions != nil {
			snapshot.Sessions = sessions
		}
		updateTurn(snapshot, change.Turn)
	case "plan_accepted":
		change, err := payload[protocol.ConversationQuestionAcceptedPlan](event.Data)
		if err != nil {
			return false, err
		}
		projection.observeAdmission(turnSummary(change.Turn))
		projection.updateSession(snapshot, change.Session)
		updateTurn(snapshot, change.Turn)
	case "notification_changed":
		notice, err := payload[protocol.NotificationNotice](event.Data)
		if err != nil {
			return false, err
		}
		notifications := cowAppend(cowDeleteFunc(snapshot.Notifications, func(item protocol.NotificationNotice) bool { return item.ID == notice.ID }), notice)
		slices.SortStableFunc(notifications, func(a, b protocol.NotificationNotice) int { return cmp.Compare(b.Sequence, a.Sequence) })
		if len(notifications) > protocol.NotificationLimit {
			notifications = notifications[:protocol.NotificationLimit]
		}
		snapshot.Notifications = notifications
	case "notifications_read":
		change, err := payload[protocol.EventNotificationsReadPayload](event.Data)
		if err != nil {
			return false, err
		}
		var notifications []protocol.NotificationNotice
		for index := range snapshot.Notifications {
			if !snapshot.Notifications[index].Read && slices.Contains(change.IDs, snapshot.Notifications[index].ID) {
				if notifications == nil {
					notifications = slices.Clone(snapshot.Notifications)
				}
				notifications[index].Read = true
			}
		}
		if notifications != nil {
			snapshot.Notifications = notifications
		}
	case "notifications_dismissed":
		change, err := payload[protocol.EventNotificationsDismissedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.Notifications = cowDeleteFunc(snapshot.Notifications, func(item protocol.NotificationNotice) bool { return slices.Contains(change.IDs, item.ID) })
	case "power_settings_changed":
		change, err := payload[protocol.EventPowerSettingsChangedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.PowerSettingsRevision = change.Revision
	case "terminal_settings_changed":
		change, err := payload[protocol.EventTerminalSettingsChangedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.TerminalSettingsRevision = change.Revision
	case "sandbox_settings_changed":
		change, err := payload[protocol.EventSandboxSettingsChangedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.SandboxSettingsRevision = change.Revision
	case "search_settings_changed":
		change, err := payload[protocol.EventSearchSettingsChangedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.SearchSettingsRevision = change.Revision
	case "computer_settings_changed":
		change, err := payload[protocol.EventComputerSettingsChangedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.ComputerSettingsRevision = change.Revision
	case "external_browser_settings_changed":
		change, err := payload[protocol.EventExternalBrowserSettingsChangedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.ExternalBrowserSettingsRevision = change.Revision
	case "memory_changed":
		change, err := payload[protocol.EventMemoryChangedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.MemoryRevision = max(snapshot.MemoryRevision+1, change.Revision)
	case "standing_approvals_changed":
		change, err := payload[protocol.EventStandingApprovalsChangedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.StandingApprovalsRevision = max(snapshot.StandingApprovalsRevision+1, change.Revision)
	case "compaction_settings_changed":
		change, err := payload[protocol.EventCompactionSettingsChangedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.CompactionSettingsRevision = change.Revision
	case "team_settings_changed":
		change, err := payload[protocol.EventTeamSettingsChangedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.TeamSettingsRevision = change.Revision
	case "media_settings_changed":
		settings, err := payload[protocol.MediaSettings](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.MediaSettings = settings
	case "terminal_changed":
		terminal, err := payload[protocol.TerminalInfo](event.Data)
		if err != nil {
			return false, err
		}
		if terminalFinished(terminal) {
			snapshot.Terminals = cowDeleteFunc(snapshot.Terminals, func(current protocol.TerminalInfo) bool {
				return current.ID == terminal.ID
			})
			break
		}
		found := false
		for index := range snapshot.Terminals {
			if snapshot.Terminals[index].ID == terminal.ID {
				snapshot.Terminals = cowSet(snapshot.Terminals, index, terminal)
				found = true
				break
			}
		}
		if !found {
			terminals := cowAppend(snapshot.Terminals, terminal)
			slices.SortFunc(terminals, func(a, b protocol.TerminalInfo) int { return bytes.Compare(a.ID[:], b.ID[:]) })
			snapshot.Terminals = terminals
		}
	case "plugin_changed":
		plugin, err := payload[protocol.PluginSummary](event.Data)
		if err != nil {
			return false, err
		}
		plugins := cowAppend(cowDeleteFunc(snapshot.Plugins, func(item protocol.PluginSummary) bool { return item.Name == plugin.Name }), plugin)
		slices.SortFunc(plugins, func(a, b protocol.PluginSummary) int { return cmp.Compare(a.Name, b.Name) })
		snapshot.Plugins = plugins
	case "plugin_removed":
		change, err := payload[protocol.EventPluginRemovedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.Plugins = cowDeleteFunc(snapshot.Plugins, func(item protocol.PluginSummary) bool { return item.Name == change.Name })
	case "role_changed":
		role, err := payload[protocol.RoleProfile](event.Data)
		if err != nil {
			return false, err
		}
		roles := cowAppend(cowDeleteFunc(snapshot.Roles, func(item protocol.RoleProfile) bool { return item.ID == role.ID }), role)
		slices.SortFunc(roles, func(a, b protocol.RoleProfile) int { return cmp.Compare(a.Key, b.Key) })
		snapshot.Roles = roles
	case "role_removed":
		change, err := payload[protocol.EventRoleRemovedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.Roles = cowDeleteFunc(snapshot.Roles, func(item protocol.RoleProfile) bool { return item.ID == change.ID })
		for _, team := range change.Teams {
			replaceTeam(snapshot, team)
		}
	case "team_changed":
		team, err := payload[protocol.TeamProfile](event.Data)
		if err != nil {
			return false, err
		}
		replaceTeam(snapshot, team)
	case "team_removed":
		change, err := payload[protocol.EventTeamRemovedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.Teams = cowDeleteFunc(snapshot.Teams, func(item protocol.TeamProfile) bool { return item.ID == change.ID })
	case "ssh_changed":
		profile, err := payload[protocol.SshProfile](event.Data)
		if err != nil {
			return false, err
		}
		profiles := cowAppend(cowDeleteFunc(snapshot.Ssh, func(item protocol.SshProfile) bool { return item.ID == profile.ID }), profile)
		slices.SortFunc(profiles, func(a, b protocol.SshProfile) int { return bytes.Compare(a.ID[:], b.ID[:]) })
		snapshot.Ssh = profiles
	case "ssh_removed":
		change, err := payload[protocol.EventSshRemovedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.Ssh = cowDeleteFunc(snapshot.Ssh, func(item protocol.SshProfile) bool { return item.ID == change.ID })
	case "database_changed":
		profile, err := payload[protocol.DatabaseProfile](event.Data)
		if err != nil {
			return false, err
		}
		profiles := cowAppend(cowDeleteFunc(snapshot.Databases, func(item protocol.DatabaseProfile) bool { return item.ID == profile.ID }), profile)
		slices.SortFunc(profiles, func(a, b protocol.DatabaseProfile) int { return bytes.Compare(a.ID[:], b.ID[:]) })
		snapshot.Databases = profiles
	case "database_removed":
		change, err := payload[protocol.EventDatabaseRemovedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.Databases = cowDeleteFunc(snapshot.Databases, func(item protocol.DatabaseProfile) bool { return item.ID == change.ID })
	case "provider_changed":
		provider, err := payload[protocol.ConversationProvider](event.Data)
		if err != nil {
			return false, err
		}
		if i := slices.IndexFunc(snapshot.Providers, func(item protocol.ConversationProvider) bool { return item.ID == provider.ID }); i >= 0 {
			snapshot.Providers = cowSet(snapshot.Providers, i, provider)
		} else {
			snapshot.Providers = cowAppend(snapshot.Providers, provider)
		}
		retainQuotas(snapshot)
	case "provider_removed":
		change, err := payload[protocol.EventProviderRemovedPayload](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.Providers = cowDeleteFunc(snapshot.Providers, func(item protocol.ConversationProvider) bool { return item.ID == change.ID })
		snapshot.ProviderQuotas = cowDeleteFunc(snapshot.ProviderQuotas, func(item protocol.ConversationQuotaSnapshot) bool { return item.Provider == change.ID })
	case "provider_quota_changed":
		change, err := payload[protocol.EventProviderQuotaChangedPayload](event.Data)
		if err != nil {
			return false, err
		}
		quotas := cowDeleteFunc(snapshot.ProviderQuotas, func(item protocol.ConversationQuotaSnapshot) bool { return item.Provider == change.Provider })
		if change.Quota != nil && change.Quota.Provider == change.Provider && selectedQuota(snapshot, *change.Quota) {
			quotas = cowAppend(quotas, *change.Quota)
			slices.SortFunc(quotas, func(a, b protocol.ConversationQuotaSnapshot) int { return bytes.Compare(a.Provider[:], b.Provider[:]) })
		}
		snapshot.ProviderQuotas = quotas
	case "model_catalog_changed":
		status, err := payload[protocol.ConversationCatalogStatus](event.Data)
		if err != nil {
			return false, err
		}
		snapshot.ModelCatalog = status
	case "credential_changed":
		if _, err := payload[protocol.EventCredentialChangedPayload](event.Data); err != nil {
			return false, err
		}
		// This authenticated Node may hold runtime credentials owned by its
		// controller. The event invalidates feature reads and carries no secret.
	case "plugin_values_changed":
		change, err := payload[protocol.EventPluginValuesChangedPayload](event.Data)
		if err != nil {
			return false, err
		}
		if change.Name == "memory" {
			snapshot.MemoryRevision++
		}
	case "local_models_changed", "local_model_settings_changed", "knowledge_collections_changed", "resource_catalog_changed",
		"telemetry_settings_changed", "backup_settings_changed", "python_settings_changed",
		"dispatch_changed", "tools_completed", "configuration_follow_changed", "connections_changed":
		// These invalidate feature reads; they do not replace a Snapshot field.
	default:
		// An event a newer Node of this protocol version declares and this
		// build does not belongs to a feature this build does not project.
		// It still takes its place in the sequence.
		if _, undeclared := event.Data.(protocol.UnknownVariant); !undeclared {
			return false, fault(protocol.ErrorCodeInvalidRequest, "unknown Node event")
		}
	}
	return false, nil
}

func (projection *Projection) updateSession(snapshot *protocol.Snapshot, session protocol.Session) {
	for index := range snapshot.Sessions {
		if snapshot.Sessions[index].ID == session.ID {
			snapshot.Sessions = cowSet(snapshot.Sessions, index, session)
			return
		}
	}
	snapshot.Sessions = cowPrepend(session, snapshot.Sessions)
	projection.sessionIDs[session.ID] = struct{}{}
}

func (projection *Projection) observeAdmission(turn protocol.TurnSummary) {
	for result, request := range projection.admissions {
		if request == turn.Request {
			result <- turn
			delete(projection.admissions, result)
		}
	}
}

func turnSummary(turn protocol.QueuedTurn) protocol.TurnSummary {
	return protocol.TurnSummary{ID: turn.ID, Session: turn.Session, Request: turn.Request}
}

func updateTurn(snapshot *protocol.Snapshot, turn protocol.QueuedTurn) {
	snapshot.Turns = cowAppend(cowDeleteFunc(snapshot.Turns, func(item protocol.TurnSummary) bool { return item.ID == turn.ID }), turnSummary(turn))
}

func pruneSessionTurns(snapshot *protocol.Snapshot, session protocol.SessionID, activity protocol.ActivitySummary) {
	if activity.Queued > 0 || len(snapshot.Turns) == 0 {
		return
	}
	activeTurn := protocol.TurnID{}
	keepActive := false
	if activity.Run != nil {
		switch activity.Run.Status {
		case protocol.ConversationStatusRunning, protocol.ConversationStatusStopping, protocol.ConversationStatusQueued:
			activeTurn = activity.Run.Turn
			keepActive = true
		}
	}
	snapshot.Turns = cowDeleteFunc(snapshot.Turns, func(item protocol.TurnSummary) bool {
		if item.Session != session {
			return false
		}
		return !keepActive || item.ID != activeTurn
	})
}

func replaceTeam(snapshot *protocol.Snapshot, team protocol.TeamProfile) {
	teams := cowAppend(cowDeleteFunc(snapshot.Teams, func(item protocol.TeamProfile) bool { return item.ID == team.ID }), team)
	slices.SortFunc(teams, func(a, b protocol.TeamProfile) int { return cmp.Compare(a.Key, b.Key) })
	snapshot.Teams = teams
}

func selectedQuota(snapshot *protocol.Snapshot, quota protocol.ConversationQuotaSnapshot) bool {
	return quota.Credential.Node == snapshot.Node && slices.ContainsFunc(snapshot.Providers, func(provider protocol.ConversationProvider) bool {
		return provider.ID == quota.Provider && provider.Credential != nil && *provider.Credential == quota.Credential
	})
}

func retainQuotas(snapshot *protocol.Snapshot) {
	snapshot.ProviderQuotas = cowDeleteFunc(snapshot.ProviderQuotas, func(quota protocol.ConversationQuotaSnapshot) bool { return !selectedQuota(snapshot, quota) })
}

func cowSet[T any](items []T, index int, value T) []T {
	out := slices.Clone(items)
	out[index] = value
	return out
}

func cowAppend[T any](items []T, value T) []T {
	out := make([]T, len(items)+1)
	copy(out, items)
	out[len(items)] = value
	return out
}

func cowPrepend[T any](value T, items []T) []T {
	out := make([]T, len(items)+1)
	out[0] = value
	copy(out[1:], items)
	return out
}

func cowDeleteFunc[T any](items []T, drop func(T) bool) []T {
	first := -1
	for i := range items {
		if drop(items[i]) {
			first = i
			break
		}
	}
	if first < 0 {
		return items
	}
	out := make([]T, first, len(items)-1)
	copy(out, items[:first])
	for i := first + 1; i < len(items); i++ {
		if !drop(items[i]) {
			out = append(out, items[i])
		}
	}
	return out
}
