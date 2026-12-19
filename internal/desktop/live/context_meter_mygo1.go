//go:build mygo1

package live

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type peerStatsEntry struct {
	statistics *protocol.ConversationStatistics
	fetchedAt  time.Time
	loading    bool
}

// The composer's context meter is the core's: the window's occupancy and the
// session's usage, read from the statistics the Node records for the
// session. Packages keep the composer's indicator slot for rings of their
// own (Context.Indicators).

type contextMeterCache struct {
	valid       bool
	statistics  *protocol.ConversationStatistics
	model       string
	limit       uint32
	compacting  bool
	revision    uint64
	hasChildren bool
	peerKey     uint64
	comp        *composer.State
	stats       *conversation.ContextStats
	indicator   func(*ui.Context)
}

// projectContextMeter gives a session's composer its context meter. A draft
// has no session and no meter.
func (r *Runtime) projectContextMeter(cv *viewmodel.Conversation, comp *composer.State, config protocol.SessionConfig) {
	comp.Indicator = nil
	session, exists := r.session(cv.ID)
	if !exists {
		if catalog := r.composerCatalogs[cv.ID]; catalog != nil {
			catalog.meter = contextMeterCache{}
		}
		return
	}
	history, loaded := r.conversationState(session.ID)
	if !loaded {
		if catalog := r.composerCatalogs[cv.ID]; catalog != nil {
			catalog.meter = contextMeterCache{}
		}
		return
	}
	compacting := slices.ContainsFunc(history.Snapshot.Drafts, func(draft protocol.ConversationDraft) bool {
		return draftPhase(draft.Parts) == conversation.Compacting
	}) || slices.ContainsFunc(history.Snapshot.Page.Runs, func(run protocol.ConversationRun) bool {
		return run.Kind == protocol.ConversationRunKindCompaction &&
			(run.Status == protocol.ConversationStatusQueued || run.Status == protocol.ConversationStatusRunning || run.Status == protocol.ConversationStatusStopping)
	})
	limit := uint32(0)
	for _, provider := range r.snapshot().Providers {
		if provider.ID != config.Provider {
			continue
		}
		for _, model := range provider.Models {
			if model.ID == config.Model {
				limit = model.Context
			}
		}
	}
	statistics := history.Snapshot.Statistics
	revision := history.Snapshot.Page.Revision
	catalog := r.composerCatalog(cv.ID)
	cache := &catalog.meter
	hasChildren, peerKey := r.contextPeersCacheKey(session)
	if cache.valid && cache.model == config.Model && cache.limit == limit && cache.compacting == compacting && cache.revision == revision && cache.comp == comp && cache.hasChildren == hasChildren && (!hasChildren || cache.peerKey == peerKey) {
		if cache.statistics == statistics {
			comp.Indicator = cache.indicator
			return
		}
		if sameComposerStatistics(cache.statistics, statistics) {
			cache.statistics = statistics
			comp.Indicator = cache.indicator
			return
		}
	}
	stats := contextStats(statistics, config.Model, limit, compacting)
	if hasChildren {
		stats.Peers = r.buildContextPeers(session, stats)
	}
	if statistics != nil && statistics.LastCompaction != nil && stats.LastCompaction != nil {
		sessionID := cv.ID
		target := *statistics.LastCompaction
		stats.LastCompaction.Reveal = func() {
			comp.Meter.Open = false
			if r.App.Messages.Reveal == nil {
				return
			}
			r.App.Messages.Reveal(sessionID, conversation.Match{
				Turn: -1, Target: target.Turn.String(), TurnSequence: target.TurnSequence, Entry: target.ID, Revision: revision,
			}, func(index int, found bool) {
				if found {
					r.App.Messages.List(sessionID).ScrollTo(index, style.Center)
				}
			})
		}
	}
	indicator := func(c *ui.Context) { conversation.ContextMeter(c, &comp.Meter, stats) }
	*cache = contextMeterCache{
		valid:       true,
		statistics:  statistics,
		model:       config.Model,
		limit:       limit,
		compacting:  compacting,
		revision:    revision,
		hasChildren: hasChildren,
		peerKey:     peerKey,
		comp:        comp,
		stats:       stats,
		indicator:   indicator,
	}
	comp.Indicator = indicator
}

func (r *Runtime) modelWindowLimit(providerID protocol.ProviderID, modelID string) uint32 {
	for _, provider := range r.snapshot().Providers {
		if provider.ID != providerID {
			continue
		}
		for _, m := range provider.Models {
			if m.ID == modelID {
				return m.Context
			}
		}
	}
	return 0
}

func (r *Runtime) lookupRoleMeta(roleID protocol.RoleID, fallbacks ...protocol.RoleProfile) (id, avatar, name string, found bool) {
	if roleID == (protocol.RoleID{}) {
		return "", "", "", false
	}
	for _, role := range r.snapshot().Roles {
		if role.ID == roleID {
			return role.ID.String(), roleAvatar(role.Appearance), strings.TrimSpace(role.Name), true
		}
	}
	for _, role := range fallbacks {
		if role.ID == roleID {
			return role.ID.String(), roleAvatar(role.Appearance), strings.TrimSpace(role.Name), true
		}
	}
	return roleID.String(), protocol.BotAvatarFor(roleID.String()), "", true
}

func sessionDelegatedRole(s protocol.Session) protocol.RoleID {
	if s.Delegation != nil && *s.Delegation != nil && (**s.Delegation).Role != nil {
		return *(**s.Delegation).Role
	}
	return s.Roles.SelectedRole
}

func (r *Runtime) sessionRoleMeta(s protocol.Session) (roleID, avatar, name, taskTitle string) {
	snap := r.snapshot()
	taskTitle = strings.TrimSpace(s.Activity.Title)
	if rid := sessionDelegatedRole(s); rid != (protocol.RoleID{}) {
		if id, av, rn, ok := r.lookupRoleMeta(rid, s.Roles.Profiles...); ok {
			roleID, avatar, name = id, av, rn
		}
	}
	if name == "" && s.Roles.Team != nil {
		for _, team := range snap.Teams {
			if team.ID == s.Roles.Team.ID {
				if roleID == "" {
					roleID = team.ID.String()
				}
				if team.Lead != nil {
					if id, av, rn, ok := r.lookupRoleMeta(*team.Lead, s.Roles.Profiles...); ok {
						roleID = id
						if av != "" {
							avatar = av
						}
						if rn != "" {
							name = rn
						}
					}
				}
				if name == "" && strings.TrimSpace(team.Name) != "" {
					name = strings.TrimSpace(team.Name)
				}
				break
			}
		}
	}
	if name == "" {
		if taskTitle != "" {
			name = taskTitle
			taskTitle = ""
		} else {
			name = "Session"
		}
	}
	if taskTitle == name {
		taskTitle = ""
	}
	if roleID == "" {
		roleID = s.ID.String()
	}
	return roleID, avatar, name, taskTitle
}

func (r *Runtime) sessionRoleDisplayName(s protocol.Session) string {
	_, _, name, _ := r.sessionRoleMeta(s)
	return name
}

func sessionPeerStatus(s protocol.Session) string {
	if s.Activity.Waiting != nil {
		return "waiting"
	}
	if run := s.Activity.Run; run != nil {
		switch run.Status {
		case protocol.ConversationStatusRunning, protocol.ConversationStatusQueued, protocol.ConversationStatusStopping:
			return "running"
		case protocol.ConversationStatusFailed, protocol.ConversationStatusInterrupted:
			return "failed"
		case protocol.ConversationStatusCompleted:
			return "completed"
		}
	}
	return "idle"
}

func (r *Runtime) requestPeerStats(childID protocol.SessionID) {
	if r == nil || r.controller == nil || !r.controller.Connected() || r.ctx == nil || r.ctx.Err() != nil {
		return
	}
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	if r.peerStats == nil {
		r.peerStats = map[protocol.SessionID]*peerStatsEntry{}
	}
	entry := r.peerStats[childID]
	if entry != nil && (entry.loading || (!entry.fetchedAt.IsZero() && time.Since(entry.fetchedAt) < 15*time.Second)) {
		r.mu.Unlock()
		return
	}
	if entry == nil {
		entry = &peerStatsEntry{}
		r.peerStats[childID] = entry
	}
	entry.loading = true
	r.peerStatsRev++
	r.mu.Unlock()
	r.localRuntime().wake()

	clearLoading := func() {
		r.mu.Lock()
		entry.loading = false
		r.peerStatsRev++
		r.mu.Unlock()
	}

	if !r.async(func() {
		if r.ctx == nil || r.ctx.Err() != nil {
			clearLoading()
			return
		}
		ctx, cancel := context.WithTimeout(r.ctx, 10*time.Second)
		defer cancel()
		done := make(chan struct{})
		var closeOnce bool
		var stop func()
		capture := func() bool {
			if hist, ok := r.controller.Conversation(childID); ok && hist.Snapshot.Statistics != nil {
				copied := *hist.Snapshot.Statistics
				r.mu.Lock()
				entry.statistics = &copied
				entry.fetchedAt = time.Now()
				entry.loading = false
				r.peerStatsRev++
				r.mu.Unlock()
				r.localRuntime().wake()
				return true
			}
			return false
		}
		if capture() {
			return
		}
		var err error
		stop, err = r.controller.WatchRecentConversation(ctx, childID, func() {
			if capture() {
				r.mu.Lock()
				if !closeOnce {
					closeOnce = true
					close(done)
				}
				r.mu.Unlock()
			}
		})
		if err != nil {
			clearLoading()
			r.localRuntime().wake()
			return
		}
		defer stop()
		if capture() {
			return
		}
		select {
		case <-done:
		case <-ctx.Done():
			clearLoading()
			r.localRuntime().wake()
		}
	}) {
		clearLoading()
	}
}

func (r *Runtime) contextPeersCacheKey(parent protocol.Session) (bool, uint64) {
	snap := r.snapshot()
	found := false
	h := uint64(14695981039346656037)
	for i := range snap.Sessions {
		s := &snap.Sessions[i]
		if s.Delegation == nil || *s.Delegation == nil || (**s.Delegation).Session != parent.ID {
			continue
		}
		if !found {
			found = true
			r.mu.Lock()
			rev := r.peerStatsRev
			r.mu.Unlock()
			h = catalogMixU64(h, rev)
			h = catalogMixString(h, parent.Config.Model)
			h = catalogMixString(h, sessionPeerStatus(parent))
			parentRole := sessionDelegatedRole(parent)
			h = catalogMixBytes(h, parentRole[:])
			h = catalogMixU64(h, hashRoleProfiles(snap.Roles))
		}
		h = catalogMixBytes(h, s.ID[:])
		h = catalogMixU64(h, s.CreationOrder)
		h = catalogMixString(h, s.Config.Model)
		h = catalogMixString(h, sessionPeerStatus(*s))
		rid := sessionDelegatedRole(*s)
		h = catalogMixBytes(h, rid[:])
		if r.controller != nil {
			if pageRev, statsVer, ok := r.controller.ConversationStatisticsVersion(s.ID); ok {
				h = catalogMixBool(h, true)
				h = catalogMixU64(h, pageRev)
				h = catalogMixU64(h, statsVer)
			} else {
				h = catalogMixBool(h, false)
			}
		}
	}
	if !found {
		return false, 0
	}
	return true, h
}

func peerStatusPriority(status string) int {
	switch status {
	case "running":
		return 4
	case "waiting":
		return 3
	case "failed":
		return 2
	case "completed":
		return 1
	default:
		return 0
	}
}

func (r *Runtime) buildContextPeers(parent protocol.Session, primaryStats *conversation.ContextStats) []conversation.ContextMeterPeer {
	snap := r.snapshot()
	// Sort and group references into the immutable snapshot, not copies of
	// entire sessions. Only child IDs escape into the selection callbacks.
	var children []*protocol.Session
	for i := range snap.Sessions {
		s := &snap.Sessions[i]
		if s.Delegation != nil && *s.Delegation != nil && (**s.Delegation).Session == parent.ID {
			children = append(children, s)
		}
	}
	if len(children) == 0 {
		return nil
	}
	slices.SortStableFunc(children, func(a, b *protocol.Session) int {
		return cmp.Compare(a.CreationOrder, b.CreationOrder)
	})
	pRoleID, pAvatar, pName, _ := r.sessionRoleMeta(parent)
	type botGroup struct {
		key      string
		roleID   string
		avatar   string
		name     string
		primary  bool
		sessions []*protocol.Session
	}
	primaryGroup := &botGroup{
		key:     "primary",
		roleID:  pRoleID,
		avatar:  pAvatar,
		name:    pName,
		primary: true,
	}
	groups := make([]*botGroup, 0, 6)
	byRole := make(map[string]*botGroup, 6)
	for _, child := range children {
		rid := sessionDelegatedRole(*child)
		// Ad-hoc subagents without a role (or delegated to the parent's own role)
		// belong to the parent Bot rather than spawning extra phantom avatars.
		if rid == (protocol.RoleID{}) || rid.String() == pRoleID {
			primaryGroup.sessions = append(primaryGroup.sessions, child)
			continue
		}
		key := rid.String()
		g := byRole[key]
		if g == nil {
			id, av, rn, _ := r.lookupRoleMeta(rid, parent.Roles.Profiles...)
			if rn == "" {
				rn = pName
			}
			g = &botGroup{
				key:    key,
				roleID: id,
				avatar: av,
				name:   rn,
			}
			byRole[key] = g
			groups = append(groups, g)
		}
		g.sessions = append(g.sessions, child)
	}
	// If every child belonged to the parent Bot (no distinct specialist Bot was used),
	// there is only 1 Bot — no avatar switcher is needed.
	if len(groups) == 0 {
		return nil
	}

	collectChildProtos := func(sessions []*protocol.Session) (loadedSess []protocol.Session, loadedProtos []*protocol.ConversationStatistics, allIDs []protocol.SessionID, status string, anyLoading bool, latestModel string) {
		status = "idle"
		for _, child := range sessions {
			childID := child.ID
			allIDs = append(allIDs, childID)
			if st := sessionPeerStatus(*child); peerStatusPriority(st) > peerStatusPriority(status) {
				status = st
			}
			if child.Config.Model != "" {
				latestModel = child.Config.Model
			}
			var protoStat *protocol.ConversationStatistics
			if r.controller != nil {
				if _, stats, ok := r.controller.ConversationStatistics(childID); ok && stats != nil {
					protoStat = stats
				}
			}
			if protoStat == nil {
				r.mu.Lock()
				if entry := r.peerStats[childID]; entry != nil {
					protoStat = entry.statistics
					if entry.loading {
						anyLoading = true
					}
				}
				r.mu.Unlock()
			}
			if protoStat != nil {
				loadedProtos = append(loadedProtos, protoStat)
				loadedSess = append(loadedSess, *child)
			}
		}
		return
	}

	// Build Primary Bot entry (parent session + any role-less ad-hoc child sessions).
	primaryStatus := sessionPeerStatus(parent)
	primaryMerged := primaryStats
	var primaryChildIDs []protocol.SessionID
	if len(primaryGroup.sessions) > 0 {
		pChildSess, pChildProtos, ids, st, _, _ := collectChildProtos(primaryGroup.sessions)
		primaryChildIDs = ids
		if peerStatusPriority(st) > peerStatusPriority(primaryStatus) {
			primaryStatus = st
		}
		if hist, ok := r.conversationState(parent.ID); ok && hist.Snapshot.Statistics != nil && len(pChildProtos) > 0 {
			allSess := append([]protocol.Session{parent}, pChildSess...)
			allProtos := append([]*protocol.ConversationStatistics{hist.Snapshot.Statistics}, pChildProtos...)
			merged := r.aggregateBotContextStats(allSess, allProtos, len(primaryGroup.sessions)+1)
			// Keep the parent conversation's own context window and active model on the primary Bot.
			if merged != nil && primaryStats != nil {
				merged.Model = primaryStats.Model
				merged.Tokens = primaryStats.Tokens
				merged.Estimated = primaryStats.Estimated
				merged.Limit = primaryStats.Limit
				merged.Threshold = primaryStats.Threshold
				merged.Reserve = primaryStats.Reserve
				merged.Compacting = primaryStats.Compacting
				merged.Compactions = primaryStats.Compactions
				merged.Parts = primaryStats.Parts
				merged.Complete = primaryStats.Complete
				merged.CurrentInput = primaryStats.CurrentInput
				merged.CurrentCached = primaryStats.CurrentCached
				merged.PreviousCacheRate = primaryStats.PreviousCacheRate
				merged.LastCompaction = primaryStats.LastCompaction
				primaryMerged = merged
			}
		}
	}
	var primarySelect func()
	if len(primaryChildIDs) > 0 {
		ids := primaryChildIDs
		primarySelect = func() {
			for _, cid := range ids {
				r.requestPeerStats(cid)
			}
		}
	}
	primaryModel := parent.Config.Model
	if primaryStats != nil && primaryStats.Model != "" {
		primaryModel = primaryStats.Model
	}
	peers := make([]conversation.ContextMeterPeer, 0, len(groups)+1)
	peers = append(peers, conversation.ContextMeterPeer{
		ID:       "primary",
		RoleID:   primaryGroup.roleID,
		Avatar:   primaryGroup.avatar,
		Name:     primaryGroup.name,
		Model:    primaryModel,
		Status:   primaryStatus,
		Primary:  true,
		RunCount: len(primaryGroup.sessions) + 1,
		Stats:    primaryMerged,
		OnSelect: primarySelect,
	})
	for _, g := range groups {
		childSessions, childProtos, childIDs, status, anyLoading, latestModel := collectChildProtos(g.sessions)
		var groupedStats *conversation.ContextStats
		if len(childProtos) > 0 {
			groupedStats = r.aggregateBotContextStats(childSessions, childProtos, len(g.sessions))
		}
		fetchIDs := childIDs
		peers = append(peers, conversation.ContextMeterPeer{
			ID:       "bot:" + g.key,
			RoleID:   g.roleID,
			Avatar:   g.avatar,
			Name:     g.name,
			Model:    latestModel,
			Status:   status,
			RunCount: len(g.sessions),
			Stats:    groupedStats,
			Loading:  groupedStats == nil && anyLoading,
			OnSelect: func() {
				for _, cid := range fetchIDs {
					r.requestPeerStats(cid)
				}
			},
		})
	}
	return peers
}

func (r *Runtime) aggregateBotContextStats(sessions []protocol.Session, protos []*protocol.ConversationStatistics, runCount int) *conversation.ContextStats {
	if len(protos) == 0 {
		return nil
	}
	// Prefer the newest running session for the per-session context window;
	// otherwise use the newest loaded session in this Bot group.
	latestIdx := len(protos) - 1
	for i := len(sessions) - 1; i >= 0; i-- {
		if sessionPeerStatus(sessions[i]) == "running" {
			latestIdx = i
			break
		}
	}
	latestSess := sessions[latestIdx]
	base := contextStats(protos[latestIdx], latestSess.Config.Model, r.modelWindowLimit(latestSess.Config.Provider, latestSess.Config.Model), false)
	if runCount < len(protos) {
		runCount = len(protos)
	}
	base.RunCount = runCount
	cacheComplete := runCount == len(protos)
	if !cacheComplete {
		base.PartialTokens = true
		base.Cached = nil
	}
	if len(protos) == 1 {
		return base
	}

	var totalTurns uint64
	var totalInput, totalOutput, totalCached, totalReasoning uint64
	var hasInput, hasOutput, hasCached, hasReasoning bool
	var totalCostMicros uint64
	costComplete := true
	hasCost := false
	var totalToolCalls uint64
	toolCounts := map[string]uint64{}
	var totalOutTok, totalOutElapsedUs uint64
	var stepSpeedSum float64
	var stepSpeedCount int
	var ttftSum uint64
	var ttftCount uint64
	var recentSpeed *float64
	var recentTTFT *uint64
	var recentTurns uint64
	var allSteps []conversation.ContextStep

	for i, s := range protos {
		if s == nil {
			base.PartialTokens = true
			cacheComplete = false
			continue
		}
		sess := sessions[i]
		cs := contextStats(s, sess.Config.Model, r.modelWindowLimit(sess.Config.Provider, sess.Config.Model), false)
		base.PartialTokens = base.PartialTokens || cs.PartialTokens
		totalTurns += s.Turns
		recentTurns = s.Turns
		if s.Cost != nil && s.Cost.Responses == s.Responses {
			totalCostMicros += s.Cost.UsdMicros
			hasCost = true
		} else if s.Responses > 0 {
			costComplete = false
		}
		if cs.Input != nil {
			totalInput += *cs.Input
			hasInput = true
		}
		if cs.Output != nil {
			totalOutput += *cs.Output
			hasOutput = true
		}
		if cs.Cached != nil {
			totalCached += *cs.Cached
			hasCached = true
		} else if s.Responses > 0 || cs.Input != nil {
			cacheComplete = false
		}
		if cs.Reasoning != nil {
			totalReasoning += *cs.Reasoning
			hasReasoning = true
		}
		if cs.ToolCalls != nil {
			totalToolCalls += *cs.ToolCalls
		}
		for _, tool := range cs.Tools {
			toolCounts[tool.Name] += tool.Count
		}
		if s.Throughput != nil && s.Throughput.ElapsedUs > 0 {
			totalOutTok += s.Throughput.OutputTokens
			totalOutElapsedUs += s.Throughput.ElapsedUs
		}
		if cs.RecentSpeed != nil {
			v := *cs.RecentSpeed
			recentSpeed = &v
		}
		if cs.RecentFirstToken != nil {
			v := *cs.RecentFirstToken
			recentTTFT = &v
		}
		stepAddedTTFT := false
		for _, step := range cs.Steps {
			if step.Speed != nil && *step.Speed > 0 {
				stepSpeedSum += *step.Speed
				stepSpeedCount++
			}
			if step.FirstTokenUs != nil {
				ttftSum += *step.FirstTokenUs
				ttftCount++
				stepAddedTTFT = true
			}
			allSteps = append(allSteps, step)
		}
		if !stepAddedTTFT && cs.FirstToken != nil {
			ttftSum += *cs.FirstToken
			ttftCount++
		}
	}

	base.Turns = &totalTurns
	base.RecentTurns = &recentTurns
	avgTurns := float64(totalTurns) / float64(len(protos))
	base.AvgTurns = &avgTurns
	if hasCost && costComplete {
		base.Cost = fmt.Sprintf("%d.%02d", totalCostMicros/1_000_000, totalCostMicros%1_000_000/10_000)
	}
	if hasInput {
		base.Input = &totalInput
	}
	if hasOutput {
		base.Output = &totalOutput
	}
	base.Cached = nil
	if hasCached && cacheComplete {
		base.Cached = &totalCached
	}
	if hasReasoning {
		base.Reasoning = &totalReasoning
	}
	base.ToolCalls = &totalToolCalls
	if len(toolCounts) > 0 {
		tools := make([]conversation.ContextTool, 0, len(toolCounts))
		for name, count := range toolCounts {
			tools = append(tools, conversation.ContextTool{Name: name, Count: count})
		}
		slices.SortFunc(tools, func(a, b conversation.ContextTool) int {
			return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Name, b.Name))
		})
		base.Tools = tools
	}
	if totalOutElapsedUs > 0 {
		avgSp := modelTPS(totalOutTok, totalOutElapsedUs)
		base.AvgSpeed = &avgSp
	} else if stepSpeedCount > 0 {
		avgSp := stepSpeedSum / float64(stepSpeedCount)
		base.AvgSpeed = &avgSp
	}
	if recentSpeed != nil {
		base.RecentSpeed = recentSpeed
		base.Speed = recentSpeed
	} else if base.AvgSpeed != nil {
		base.RecentSpeed = base.AvgSpeed
		base.Speed = base.AvgSpeed
	}
	if ttftCount > 0 {
		avgTTFT := ttftSum / ttftCount
		base.AvgFirstToken = &avgTTFT
	}
	if recentTTFT != nil {
		base.RecentFirstToken = recentTTFT
		base.FirstToken = recentTTFT
	} else if base.AvgFirstToken != nil {
		base.RecentFirstToken = base.AvgFirstToken
		base.FirstToken = base.AvgFirstToken
	}
	if len(allSteps) > 0 {
		for idx := range allSteps {
			allSteps[idx].Step = uint64(idx + 1)
		}
		base.Steps = allSteps
	}
	return base
}

// contextStats are a session's statistics as the meter shows them. model and
// limit are the composer's selection: where the session's last request ran
// another model, its occupancy no longer applies and the meter shows the
// selected model's window unmeasured.
func contextStats(s *protocol.ConversationStatistics, model string, limit uint32, compacting bool) *conversation.ContextStats {
	d := &conversation.ContextStats{Model: model, Limit: uint64(limit), Compacting: compacting}
	if s == nil {
		return d
	}
	changed := model != "" && s.ContextModel != nil && model != *s.ContextModel
	if !changed {
		d.Tokens = s.ContextTokens
		if d.Tokens == nil {
			d.Tokens = s.ContextEstimate
		}
		d.Estimated = s.ContextTokens == nil && d.Tokens != nil
		if s.ContextModel != nil {
			d.Model = *s.ContextModel
		}
		if s.ContextLimit != nil {
			d.Limit = uint64(*s.ContextLimit)
		} else if d.Tokens != nil {
			d.Limit = 0
		}
	}
	if b := s.Budget; b != nil && b.Model == d.Model && uint64(b.ContextLimit) == d.Limit {
		d.Threshold, d.Reserve = b.TriggerTokens, uint64(b.OutputReserve)
	}
	o := s.Observations
	d.Compactions = o.Compactions
	d.Steps = contextSteps(o.Recent)
	d.Parts, d.Complete = contextAggregate(d.Steps)
	if r := s.LastCompaction; r != nil && r.ID != "" && r.TurnSequence > 0 {
		d.LastCompaction = &conversation.ContextCompaction{Succeeded: r.Outcome.Kind == "succeeded"}
	}

	turns := s.Turns
	d.Turns = &turns
	if s.Cost != nil && s.Cost.Responses == s.Responses {
		d.Cost = fmt.Sprintf("%d.%02d", s.Cost.UsdMicros/1_000_000, s.Cost.UsdMicros%1_000_000/10_000)
	}
	d.PartialTokens = s.IncompleteTokenResponses > 0 || (s.Responses > 0 && s.Usage == nil)
	if u := s.Usage; u != nil {
		d.Input, d.Output = &u.Input, &u.Output
		if o.CacheRead != nil && *o.CacheRead <= u.Input && !d.PartialTokens {
			d.Cached = o.CacheRead
		}
	}
	if n := len(o.Recent); n > 0 {
		d.CurrentInput, d.CurrentCached = requestCache(o.Recent[n-1].Attempts)
		if n > 1 && d.CurrentCached != nil {
			if rate, ok := conversation.CacheHitRate(requestCache(o.Recent[n-2].Attempts)); ok {
				d.PreviousCacheRate = &rate
			}
		}
	}
	d.Reasoning = o.Reasoning
	grouped := make(map[string]uint64, len(o.Tools))
	var calls uint64
	for name, count := range o.Tools {
		grouped[contextToolName(name)] += count
		calls += count
	}
	if len(grouped) > 0 {
		d.Tools = make([]conversation.ContextTool, 0, len(grouped))
		for name, count := range grouped {
			d.Tools = append(d.Tools, conversation.ContextTool{Name: name, Count: count})
		}
		slices.SortFunc(d.Tools, func(a, b conversation.ContextTool) int {
			return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Name, b.Name))
		})
	}
	d.ToolCalls = &calls
	d.Children = o.Children
	if t := s.Delegated.Tokens; t != nil {
		d.Delegated = t.Input + t.Output
	}

	d.Active = o.Phases.ActiveUs
	d.Phases = make([]conversation.ContextPhase, 0, 4)
	for _, phase := range [4]struct {
		key   string
		value *uint64
		chart int
	}{
		{"meter_wait", o.Phases.WaitingUs, 2}, {"meter_reply", o.Phases.OutputUs, 5},
		{"meter_tools_time", o.Phases.ToolsUs, 3}, {"meter_other", o.Phases.OtherUs, -1},
	} {
		if phase.value != nil {
			d.Phases = append(d.Phases, conversation.ContextPhase{Key: phase.key, Micros: *phase.value, Chart: phase.chart})
		}
	}
	if len(d.Phases) == 0 {
		d.Phases = nil
	}
	if throughput := s.Throughput; throughput != nil && throughput.ElapsedUs > 0 {
		speed := modelTPS(throughput.OutputTokens, throughput.ElapsedUs)
		d.Speed = &speed
		avgSp := speed
		d.AvgSpeed = &avgSp
	}
	d.PairedResponse, d.WaitingAfterResponse = o.Latency.PairedResponseUs, o.Latency.WaitingUs
	d.Response, d.FirstToken, d.Elapsed = o.Latency.ResponseUs, o.Latency.FirstTokenUs, o.Latency.ElapsedUs
	d.RunCount = 1
	if d.Turns != nil {
		rt := *d.Turns
		d.RecentTurns = &rt
		at := float64(*d.Turns)
		d.AvgTurns = &at
	}
	// Populate Recent/Average TPS and TTFT from observed steps when available.
	var stepSpeedSum float64
	var stepSpeedCount int
	var stepTTFTSum uint64
	var stepTTFTCount uint64
	for _, step := range d.Steps {
		if step.Speed != nil && *step.Speed > 0 {
			v := *step.Speed
			d.RecentSpeed = &v
			stepSpeedSum += v
			stepSpeedCount++
		}
		if step.FirstTokenUs != nil {
			v := *step.FirstTokenUs
			d.RecentFirstToken = &v
			stepTTFTSum += v
			stepTTFTCount++
		}
	}
	if d.AvgSpeed == nil && stepSpeedCount > 0 {
		avg := stepSpeedSum / float64(stepSpeedCount)
		d.AvgSpeed = &avg
	}
	if d.RecentSpeed == nil && d.Speed != nil {
		v := *d.Speed
		d.RecentSpeed = &v
	}
	if d.FirstToken != nil {
		v := *d.FirstToken
		d.AvgFirstToken = &v
	} else if stepTTFTCount > 0 {
		avg := stepTTFTSum / stepTTFTCount
		d.AvgFirstToken = &avg
	}
	if d.RecentFirstToken == nil && d.AvgFirstToken != nil {
		v := *d.AvgFirstToken
		d.RecentFirstToken = &v
	}
	return d
}

// requestCache only uses the last attempt of this request, not a retry's
// predecessor or the last request that happened to report a cache read.
func requestCache(attempts []protocol.ConversationObservationAttempt) (input, cached *uint64) {
	if len(attempts) == 0 {
		return nil, nil
	}
	last := &attempts[len(attempts)-1]
	if u := last.Usage; u != nil {
		input = &u.Input
		if last.CacheReported && u.CachedInput <= u.Input {
			cached = &u.CachedInput
		}
	}
	return input, cached
}

func modelTPS(outputTokens, elapsedUs uint64) float64 {
	return float64(outputTokens) * 1_000_000 / float64(elapsedUs)
}

// contextCategories are the context's categories in the meter's order, with
// their label keys and chart colors.
var contextCategories = []struct {
	kind  protocol.ConversationObservationCategoryKind
	key   string
	chart int
}{
	{"system", "meter_system", 4}, {"tools", "meter_tools", 1}, {"user", "meter_user", 3}, {"skills", "meter_skills", 5},
	{"injected", "meter_injected", 7}, {"assistant", "meter_assistant", 2}, {"results", "meter_results", 6},
}

// identifiedMethod is the estimate of the source text a category's content
// was identified as, which the details note.
const identifiedMethod = "identified_source_characters_quarter"

// contextSteps keeps each turn's latest request, never a sum of its
// requests, in the turns' order. A request without its turn or its place in
// it is left out rather than shown as an invented step.
func contextSteps(recent []protocol.ConversationObservationRequest) []conversation.ContextStep {
	if len(recent) == 0 {
		return nil
	}
	turns := make(map[protocol.TurnID]int, len(recent))
	steps := make([]conversation.ContextStep, 0, len(recent))
	for _, request := range recent {
		if request.Turn == (protocol.TurnID{}) || request.TurnIndex == nil || *request.TurnIndex < 1 {
			continue
		}
		at, seen := turns[request.Turn]
		id := ""
		if seen {
			id = steps[at].ID
		} else {
			id = request.Turn.String()
		}
		step := conversation.ContextStep{ID: id, Step: *request.TurnIndex, Model: request.Model}
		if request.ContextLimit != nil {
			step.Limit = uint64(*request.ContextLimit)
		}
		if len(request.Attempts) > 0 {
			attempt := request.Attempts[len(request.Attempts)-1]
			step.Complete = attempt.CompleteContext
			step.FirstTokenUs = attempt.FirstTokenUs
			step.Parts = make([]conversation.ContextPart, len(contextCategories))
			whole, known := uint64(0), true
			for i, category := range contextCategories {
				part := conversation.ContextPart{Key: category.key, Chart: category.chart}
				for _, value := range attempt.Categories {
					if value.Kind == category.kind {
						part.Tokens = value.Tokens
						part.Identified = value.Method != nil && *value.Method == identifiedMethod
					}
				}
				if part.Tokens == nil {
					known = false
				} else {
					whole += *part.Tokens
				}
				step.Parts[i] = part
			}
			if u := attempt.Usage; u != nil {
				total := u.Input + u.Output
				step.Tokens = &total
				if elapsed := attempt.ElapsedUs; elapsed != nil && *elapsed > 0 &&
					(step.FirstTokenUs == nil || *step.FirstTokenUs <= *elapsed) {
					speed := modelTPS(u.Output, *elapsed)
					step.Speed = &speed
				}
			} else if attempt.CompleteContext && known {
				step.Tokens, step.Estimated = &whole, true
			}
		}
		if seen {
			steps[at] = step
			continue
		}
		turns[request.Turn] = len(steps)
		steps = append(steps, step)
	}
	if len(steps) == 0 {
		return nil
	}
	slices.SortStableFunc(steps, func(a, b conversation.ContextStep) int { return cmp.Compare(a.Step, b.Step) })
	return steps
}

// contextAggregate sums the steps' categories, a category unknown where a
// step does not know it, and reports whether every step saw its whole
// context.
func contextAggregate(steps []conversation.ContextStep) ([]conversation.ContextPart, bool) {
	if len(steps) == 0 {
		return nil, false
	}
	complete := true
	parts := make([]conversation.ContextPart, len(contextCategories))
	for i, category := range contextCategories {
		parts[i] = conversation.ContextPart{Key: category.key, Chart: category.chart, Identified: true}
		var sum uint64
		known := true
		for _, step := range steps {
			if i >= len(step.Parts) || step.Parts[i].Tokens == nil {
				known = false
				continue
			}
			sum += *step.Parts[i].Tokens
			parts[i].Identified = parts[i].Identified && step.Parts[i].Identified
		}
		if known {
			parts[i].Tokens = &sum
		}
	}
	for _, step := range steps {
		complete = complete && step.Complete
	}
	return parts, complete
}

// Model-facing tool aliases carry package and MCP digests; the meter counts
// a tool by its own name, an MCP tool's as its calls show it.
var pluginToolAlias = regexp.MustCompile(`^plugin_[0-9a-f]{16}_(.+)$`)

func contextToolName(name string) string {
	if strings.HasPrefix(name, "plugin_") {
		if m := pluginToolAlias.FindStringSubmatch(name); m != nil {
			return m[1]
		}
	}
	if display, ok := mcp.AliasDisplay(name); ok {
		return display.Label
	}
	return name
}
