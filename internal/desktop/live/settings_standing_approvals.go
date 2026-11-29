package live

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type standingApprovalsState struct {
	ctx              context.Context
	cancel           context.CancelFunc
	readCancel       context.CancelFunc
	visible          bool
	owner            *Runtime
	connected        bool
	loaded           bool
	reading          bool
	loadFailed       bool
	failedRevision   uint64
	pending          bool
	observedRevision uint64
	scopeGen         uint64
	readGen          uint64
	grants           []protocol.StandingApproval
	grantsVersion    uint64

	// Frame-cached projections reused across unchanged frames.
	actionsBound            bool
	actions                 settings.StandingApprovalActions
	projectsCached          bool
	projectsCursor          uint64
	cachedProjects          []settings.StandingApprovalProject
	cachedProjectNames      map[string]string
	rowsCached              bool
	projectedGrantsVersion  uint64
	projectedProjectsCursor uint64
	nextExpiryMs            int64
	cachedRows              []settings.StandingApprovalRow
}

func (state *standingApprovalsState) cancelRead() {
	if state.readCancel != nil {
		state.readCancel()
		state.readCancel = nil
	}
	state.reading = false
	state.readGen++
}

func (state *standingApprovalsState) end() {
	state.cancelRead()
	if state.cancel != nil {
		state.cancel()
		state.cancel = nil
	}
	state.ctx = nil
	state.visible = false
	state.owner = nil
	state.connected = false
	state.loaded = false
	state.loadFailed = false
	state.failedRevision = 0
	state.pending = false
	state.observedRevision = 0
	state.grants = nil
	state.grantsVersion++
	state.actionsBound = false
	state.actions = settings.StandingApprovalActions{}
	state.projectsCached = false
	state.projectsCursor = 0
	state.cachedProjects = nil
	state.cachedProjectNames = nil
	state.rowsCached = false
	state.projectedGrantsVersion = 0
	state.projectedProjectsCursor = 0
	state.nextExpiryMs = 0
	state.cachedRows = nil
	state.scopeGen++
}

func (r *Runtime) standingApprovalsFrame() {
	root := r.localRuntime()
	state := &root.standingApprovals
	m := root.App.Settings
	if !root.permissionsVisible() {
		if state.visible {
			state.end()
			m.StandingApprovals = settings.StandingApprovalsState{}
			m.StandingApprovalActions = nil
		}
		return
	}
	owner := root.managedSettingsNode()
	connected := owner != nil && owner.controller.Connected()
	if !state.visible || state.owner != owner || state.connected != connected {
		state.end()
		state.visible = true
		state.owner = owner
		state.connected = connected
		state.ctx, state.cancel = context.WithCancel(root.ctx)
	}
	s := &m.StandingApprovals
	s.Unavailable = owner == nil || !connected
	s.LocalOnly = owner != nil && owner != root
	s.Pending = state.pending
	s.Loading = state.reading
	s.LoadFailed = state.loadFailed
	if s.Unavailable || s.LocalOnly {
		s.Loaded = false
		s.Grants = nil
		s.Projects = nil
		s.DialogOpen = false
		m.StandingApprovalActions = nil
		return
	}
	snap, revProjects := owner.snapshotAt()
	if !state.projectsCached || state.projectsCursor != revProjects {
		projects := make([]settings.StandingApprovalProject, 0, len(snap.Projects))
		projectNames := make(map[string]string, len(snap.Projects))
		for _, proj := range snap.Projects {
			id := proj.ID.String()
			projects = append(projects, settings.StandingApprovalProject{ID: id, Name: proj.Name})
			projectNames[id] = proj.Name
		}
		slices.SortFunc(projects, func(a, b settings.StandingApprovalProject) int {
			if c := cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
				return c
			}
			return cmp.Compare(a.ID, b.ID)
		})
		state.cachedProjects = projects
		state.cachedProjectNames = projectNames
		state.projectsCursor = revProjects
		state.projectsCached = true
	}
	s.Projects = state.cachedProjects

	rev := snap.StandingApprovalsRevision
	if rev == 0 && !state.loaded && !state.reading {
		// StandingApprovalsRevision is 0 iff the local user has no stored grants,
		// so we can settle immediately without issuing an unnecessary RPC.
		state.loaded = true
		state.loadFailed = false
		state.observedRevision = 0
		if len(state.grants) != 0 {
			state.grants = nil
			state.grantsVersion++
		}
	} else if !state.reading && (!state.loaded || state.observedRevision != rev) && !(state.loadFailed && state.failedRevision == rev) {
		root.readStandingApprovals(owner, rev, false)
	}

	nowMs := time.Now().UnixMilli()
	if !state.rowsCached || state.projectedGrantsVersion != state.grantsVersion || state.projectedProjectsCursor != state.projectsCursor || (state.nextExpiryMs > 0 && nowMs >= state.nextExpiryMs) {
		state.cachedRows, state.nextExpiryMs = projectStandingApprovalRows(state.grants, state.cachedProjectNames, nowMs)
		state.projectedGrantsVersion = state.grantsVersion
		state.projectedProjectsCursor = state.projectsCursor
		state.rowsCached = true
	}

	s.Loaded = state.loaded
	s.Grants = state.cachedRows
	if !state.actionsBound {
		state.actions = settings.StandingApprovalActions{
			Create: func(draft settings.StandingApprovalDraft) { root.createStandingApproval(owner, draft) },
			Revoke: func(id string, revision uint64) { root.revokeStandingApproval(owner, id, revision) },
			Refresh: func() {
				state.loadFailed = false
				root.readStandingApprovals(owner, owner.snapshot().StandingApprovalsRevision, true)
			},
		}
		state.actionsBound = true
	}
	m.StandingApprovalActions = &state.actions
}

func projectStandingApprovalRows(grants []protocol.StandingApproval, projectNames map[string]string, nowMs int64) ([]settings.StandingApprovalRow, int64) {
	if len(grants) == 0 {
		return nil, 0
	}
	rows := make([]settings.StandingApprovalRow, 0, len(grants))
	var nextExpiry int64
	for _, g := range grants {
		active := g.Active(nowMs)
		row := settings.StandingApprovalRow{
			ID:          g.ID.String(),
			Revision:    g.Revision,
			Module:      g.Module,
			Operation:   string(g.Operation),
			Uses:        g.Uses,
			CreatedAtMs: g.CreatedAtMs,
			Note:        g.Note,
			Active:      active,
			Status:      "active",
		}
		if g.Scope.Project != nil {
			row.ProjectID = g.Scope.Project.String()
			row.ProjectName = projectNames[row.ProjectID]
		}
		if g.MaxUses != nil {
			row.MaxUses = *g.MaxUses
		}
		if g.ExpiresAtMs != nil {
			row.ExpiresAtMs = *g.ExpiresAtMs
			if active && (nextExpiry == 0 || *g.ExpiresAtMs < nextExpiry) {
				nextExpiry = *g.ExpiresAtMs
			}
		}
		if g.RevokedAtMs != nil {
			row.RevokedAtMs = *g.RevokedAtMs
			row.Status = "revoked"
		} else if g.ExpiresAtMs != nil && *g.ExpiresAtMs <= nowMs {
			row.Status = "expired"
		} else if g.MaxUses != nil && g.Uses >= *g.MaxUses {
			row.Status = "exhausted"
		}
		rows = append(rows, row)
	}
	return rows, nextExpiry
}

func (r *Runtime) readStandingApprovals(owner *Runtime, rev uint64, supersede bool) {
	state := &r.standingApprovals
	if state.ctx == nil {
		return
	}
	if state.reading {
		if !supersede {
			return
		}
		// Cancel any earlier pre-mutation read so its stale response can neither
		// block the post-mutation fetch nor overwrite fresher state.
		state.cancelRead()
	}
	readCtx, readCancel := context.WithCancel(state.ctx)
	state.readCancel = readCancel
	state.reading = true
	state.loadFailed = false
	state.observedRevision = rev
	scopeGen := state.scopeGen
	readGen := state.readGen
	if !r.async(func() {
		output, err := owner.controller.Do(readCtx, protocol.Command{
			Kind: "list_standing_approvals",
			Data: protocol.CommandListStandingApprovalsPayload{IncludeHistory: true},
		})
		r.enqueue(func(c *ui.Context) {
			if state.scopeGen != scopeGen || state.readGen != readGen || !state.visible || state.owner != owner {
				readCancel()
				return
			}
			state.readCancel = nil
			readCancel()
			state.reading = false
			if err != nil {
				state.loadFailed = true
				state.failedRevision = rev
				return
			}
			grants, ok := detail[[]protocol.StandingApproval](output.Data)
			if !ok || output.Kind != "standing_approvals" {
				state.loadFailed = true
				state.failedRevision = rev
				return
			}
			state.grants = grants
			state.grantsVersion++
			state.loaded = true
			state.loadFailed = false
		})
	}) {
		state.cancelRead()
	}
}

func standingApprovalDraftToProtocol(draft settings.StandingApprovalDraft, now time.Time) (protocol.StandingApprovalDraft, error) {
	out := protocol.DefaultStandingApprovalDraft()
	out.Module = strings.TrimSpace(draft.Module)
	var op protocol.ToolOperation
	if err := op.UnmarshalText([]byte(strings.TrimSpace(draft.Operation))); err != nil {
		return out, fileActionFault(protocol.ErrorCodeInvalidRequest, "standing approval operation is invalid")
	}
	out.Operation = op
	if pid := strings.TrimSpace(draft.ProjectID); pid != "" {
		parsed, err := protocol.ParseProjectID(pid)
		if err != nil {
			return out, fileActionFault(protocol.ErrorCodeInvalidRequest, "standing approval project is invalid")
		}
		out.Scope.Project = &parsed
	}
	switch draft.ExpiryIndex {
	case 0:
		exp := now.Add(24 * time.Hour).UnixMilli()
		out.ExpiresAtMs = &exp
	case 1:
		exp := now.Add(7 * 24 * time.Hour).UnixMilli()
		out.ExpiresAtMs = &exp
	case 2:
		exp := now.Add(30 * 24 * time.Hour).UnixMilli()
		out.ExpiresAtMs = &exp
	default:
		out.ExpiresAtMs = nil
	}
	switch draft.MaxUsesIdx {
	case 0:
		v := uint64(10)
		out.MaxUses = &v
	case 1:
		v := uint64(50)
		out.MaxUses = &v
	default:
		out.MaxUses = nil
	}
	out.Note = strings.TrimSpace(draft.Note)
	return out, nil
}

func (r *Runtime) createStandingApproval(owner *Runtime, draft settings.StandingApprovalDraft) {
	state := &r.standingApprovals
	if state.pending || owner != r {
		return
	}
	payload, err := standingApprovalDraftToProtocol(draft, time.Now())
	if err != nil {
		r.reportSetting(nil, kit.Failed, settings.Messages{Failed: "standing_approvals_create_failed"})
		return
	}
	state.pending = true
	scopeGen := state.scopeGen
	messages := settings.Messages{
		Done:      "standing_approvals_created",
		Failed:    "standing_approvals_create_failed",
		Conflict:  "standing_approvals_conflict",
		Uncertain: "standing_approvals_unknown",
	}
	owner.saveSetting(protocol.Command{Kind: "create_standing_approval", Data: payload}, messages, func(output protocol.Output, ok bool) {
		if state.scopeGen != scopeGen {
			return
		}
		state.pending = false
		if !ok {
			// Failed or uncertain saves retain the dialog and its draft.
			return
		}
		r.App.Settings.StandingApprovals.DialogOpen = false
		state.loaded = false
		state.loadFailed = false
		r.readStandingApprovals(owner, owner.snapshot().StandingApprovalsRevision, true)
	})
}

func (r *Runtime) revokeStandingApproval(owner *Runtime, id string, revision uint64) {
	state := &r.standingApprovals
	if state.pending || owner != r {
		return
	}
	parsed, err := protocol.ParseStandingApprovalID(id)
	if err != nil {
		r.reportSetting(nil, kit.Failed, settings.Messages{Failed: "standing_approvals_revoke_failed"})
		return
	}
	state.pending = true
	scopeGen := state.scopeGen
	messages := settings.Messages{
		Done:      "standing_approvals_revoked",
		Failed:    "standing_approvals_revoke_failed",
		Conflict:  "standing_approvals_conflict",
		Uncertain: "standing_approvals_unknown",
	}
	owner.saveSetting(protocol.Command{
		Kind: "revoke_standing_approval",
		Data: protocol.CommandRevokeStandingApprovalPayload{ID: parsed, ExpectedRevision: revision},
	}, messages, func(output protocol.Output, ok bool) {
		if state.scopeGen != scopeGen {
			return
		}
		state.pending = false
		state.loaded = false
		state.loadFailed = false
		r.readStandingApprovals(owner, owner.snapshot().StandingApprovalsRevision, true)
	})
}
