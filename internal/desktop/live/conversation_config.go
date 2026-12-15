package live

import (
	"bytes"
	"encoding/json"
	"maps"
	"reflect"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	nodeproviders "github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func sameSessionConfig(a, b protocol.SessionConfig) bool {
	if a.Provider != b.Provider || a.Model != b.Model || a.Mode != b.Mode || a.Permission != b.Permission || a.Effort != b.Effort {
		return false
	}
	if !maps.Equal(a.Features, b.Features) || len(a.Options) != len(b.Options) {
		return false
	}
	for pkg, optsA := range a.Options {
		optsB, ok := b.Options[pkg]
		if !ok || len(optsA) != len(optsB) {
			return false
		}
		for k, vA := range optsA {
			if vB, ok := optsB[k]; !ok || !bytes.Equal(vA, vB) {
				return false
			}
		}
	}
	return reflect.DeepEqual(a.Assistant, b.Assistant) &&
		reflect.DeepEqual(a.Resource, b.Resource) &&
		reflect.DeepEqual(a.Credential, b.Credential)
}

func cloneSessionConfig(cfg protocol.SessionConfig) protocol.SessionConfig {
	cfg.Features = maps.Clone(cfg.Features)
	if cfg.Options != nil {
		cloned := make(map[string]map[string]json.RawMessage, len(cfg.Options))
		for pkg, opts := range cfg.Options {
			cloned[pkg] = maps.Clone(opts)
		}
		cfg.Options = cloned
	}
	return cfg
}

func (r *Runtime) composerKey(c *composer.State) string {
	effort := ""
	if chosen := c.Chosen(r.models()); chosen.Reasoning {
		effort = c.EffortName(nil, chosen)
	}
	config, _, err := r.composerConfig(c, composer.Message{Model: c.Model, Mode: c.Mode, Permission: c.Permission, Features: c.Features, Effort: effort})
	if err != nil {
		return ""
	}
	value, _ := json.Marshal(config)
	return string(value)
}

func (r *Runtime) effectiveComposerKey(c *composer.State, session protocol.Session, exists bool, hideModeControls bool) string {
	effort := ""
	if chosen := c.Chosen(r.models()); chosen.Reasoning {
		effort = c.EffortName(nil, chosen)
	}
	effective := r.effectiveComposerMessage(c, session, exists, protocol.RoleID{}, hideModeControls, composer.Message{
		Model: c.Model, Mode: c.Mode, Permission: c.Permission, Features: c.Features, Effort: effort,
	})
	config, _, err := r.composerConfig(c, effective)
	if err != nil {
		return ""
	}
	value, _ := json.Marshal(config)
	return string(value)
}

// Apply the picker classification only when seeding a draft. Existing
// sessions keep their captured model even if a later catalog reclassifies it.
func composerChatModel(m protocol.ConversationModel) bool {
	return nodeproviders.ClassifyModelKind(m.ID, m.Outputs) == "chat"
}

func offersChatModel(p protocol.ConversationProvider, id string) bool {
	return slices.ContainsFunc(p.Models, func(m protocol.ConversationModel) bool {
		return m.ID == id && composerChatModel(m)
	})
}

func (r *Runtime) fallbackComposerModel(c *composer.State, providers []protocol.ConversationProvider) {
	for _, p := range providers {
		if !p.Enabled || !r.hasLocalProviderCredential(p) {
			continue
		}
		index := slices.IndexFunc(p.Models, func(m protocol.ConversationModel) bool {
			return m.ID == p.DefaultModel && composerChatModel(m)
		})
		if index < 0 {
			index = slices.IndexFunc(p.Models, composerChatModel)
		}
		if index < 0 {
			continue
		}
		model := p.Models[index]
		c.Model = modelKey(p.ID, model.ID)
		c.Effort = 0
		c.Features = nil
		for _, display := range r.models() {
			if display.ID == c.Model {
				if i := slices.Index(display.Efforts, effortName(model.DefaultEffort)); i >= 0 {
					c.Effort = float64(i)
				}
				break
			}
		}
		return
	}
}

func (r *Runtime) defaultComposer(c *composer.State) {
	snapshot := r.snapshot()
	if config := snapshot.Defaults.Config; config != nil {
		for _, p := range snapshot.Providers {
			if p.Enabled && r.hasLocalProviderCredential(p) && p.ID == config.Provider && offersChatModel(p, config.Model) {
				r.applyComposer(c, *config)
				return
			}
		}
	}
	r.fallbackComposerModel(c, snapshot.Providers)
}

// defaultComposerModel replaces only the selected model, effort, and features
// with the current default model without overwriting Mode, Permission, or the
// session's preserved composerBases (Options/Resource/Assistant).
func (r *Runtime) defaultComposerModel(c *composer.State) {
	snapshot := r.snapshot()
	if config := snapshot.Defaults.Config; config != nil {
		for _, p := range snapshot.Providers {
			if p.Enabled && r.hasLocalProviderCredential(p) && p.ID == config.Provider && offersChatModel(p, config.Model) {
				c.Model = modelKey(config.Provider, config.Model)
				c.Effort = 0
				c.Features = map[string]string{}
				for k, v := range config.Features {
					c.Features[k] = v
				}
				for _, display := range r.models() {
					if display.ID == c.Model {
						if i := slices.Index(display.Efforts, effortName(config.Effort)); i >= 0 {
							c.Effort = float64(i)
						}
						break
					}
				}
				return
			}
		}
	}
	r.fallbackComposerModel(c, snapshot.Providers)
}

// The controller remembers a selection, not a provider capture. Resolve it only
// against the authenticated user's listed channels on this execution Node.
func (r *Runtime) initializeDraftComposer(comp *composer.State) {
	comp.Model, comp.Effort, comp.Team = "", 0, ""
	comp.Features, comp.MemberModels = nil, nil
	r.clearComposerBase(comp)
	root := r.localRuntime()
	if root.Preferences != nil && root.Preferences.Data.Composer != nil {
		saved := root.Preferences.Data.Composer
		comp.Mode, comp.Permission = modeChoice(saved.Mode), permissionChoice(saved.Permission)
		if model := saved.Model; model != nil && model.Source == r.controller.Target() {
			snapshot := r.snapshot()
			for _, provider := range snapshot.Providers {
				if provider.ID != model.Provider || !provider.Enabled || !r.hasLocalProviderCredential(provider) ||
					!offersChatModel(provider, model.Model) {
					continue
				}
				config := protocol.DefaultSessionConfig()
				config.Provider, config.Model, config.Effort, config.Features = model.Provider, model.Model, model.Effort, model.Features
				config.Mode, config.Permission = saved.Mode, saved.Permission
				r.applyComposer(comp, config)
				if saved.Team == defaultTeamID && len(snapshot.Roles) != 0 || slices.ContainsFunc(snapshot.Teams, func(team protocol.TeamProfile) bool { return team.ID.String() == saved.Team }) {
					comp.Team = saved.Team
				}
				return
			}
		}
	}
	r.defaultComposer(comp)
}

func (r *Runtime) resetDraftComposer(id string, comp *composer.State) {
	delete(r.composerInitialized, id)
	delete(r.composerObserved, id)
	delete(r.composerObservedConfig, id)
	delete(r.composerCatalogs, id)
	r.clearComposerBase(comp)
	if r.teams != nil {
		delete(r.teams.composers, id)
	}
}

// Controls mutate the draft after its projection. Capture those edits before
// the frame saves preferences, including a team change with the same lead model.
func (r *Runtime) rememberDraftComposers() {
	root := r.localRuntime()
	root.rememberOwnerDraftComposers(root)
	for _, bound := range root.bindings {
		bound.rememberOwnerDraftComposers(root)
	}
}

func (owner *Runtime) rememberOwnerDraftComposers(root *Runtime) {
	if owner.teams == nil {
		return
	}
	for id, state := range owner.teams.composers {
		cv := root.App.Data.Find(id)
		if cv == nil || !unsentDraft(cv) || cv.Node != owner.controller.Target().String() || owner.draftSubmitted(cv) {
			continue
		}
		comp := state.composer
		if comp.Host != "" && comp.Host != cv.Node {
			continue
		}
		ownerCursor := owner.snapshot().Cursor
		if comp.Role == "" && len(comp.MemberModels) == 0 &&
			state.draftSnapValid &&
			state.draftSnap.rootDelivered == root.delivered &&
			state.draftSnap.ownerCursor == ownerCursor &&
			state.draftSnap.baseRevision == owner.composerBaseRevision &&
			state.draftSnap.project == comp.Project &&
			state.draftSnap.role == comp.Role &&
			state.draftSnap.model == comp.Model &&
			state.draftSnap.mode == comp.Mode &&
			state.draftSnap.permission == comp.Permission &&
			state.draftSnap.team == comp.Team &&
			state.draftSnap.effort == comp.Effort &&
			maps.Equal(state.draftSnap.features, comp.Features) {
			continue
		}
		if comp.Role == "" && len(comp.MemberModels) == 0 {
			state.draftSnap = draftComposerSnap{
				model:         comp.Model,
				mode:          comp.Mode,
				permission:    comp.Permission,
				team:          comp.Team,
				project:       comp.Project,
				role:          comp.Role,
				effort:        comp.Effort,
				rootDelivered: root.delivered,
				ownerCursor:   ownerCursor,
				baseRevision:  owner.composerBaseRevision,
				features:      maps.Clone(comp.Features),
			}
			state.draftSnapValid = true
		} else {
			state.draftSnapValid = false
		}
		key := owner.composerKey(comp) + "\x00" + comp.Team
		if key == state.draftConfig {
			continue
		}
		state.draftConfig = key
		effort := ""
		if chosen := comp.Chosen(owner.models()); chosen.Reasoning {
			effort = comp.EffortName(nil, chosen)
		}
		config, _, err := owner.composerConfig(comp, composer.Message{Model: comp.Model, Mode: comp.Mode, Permission: comp.Permission, Features: comp.Features, Effort: effort})
		if _, executionErr := owner.composerExecution(comp); err == nil && executionErr == nil && config.Assistant == nil {
			owner.rememberConfig(config, comp.Team)
		}
	}
}

// A send waits for this controller's in-flight configuration save. A failed or
// uncertain save preserves the draft and never admits the captured message.
func (r *Runtime) withComposerConfig(session protocol.Session, config protocol.SessionConfig, next func(protocol.Session), failed func()) {
	id := session.ID.String()
	if r.teams != nil {
		if state := r.teams.composers[id]; state != nil {
			if state.pending != nil || state.saving {
				before := state.baseConfig
				resume := func(current protocol.Session) {
					r.withComposerConfig(current, composerConfigAfterTeam(before, config, current.Config), next, failed)
				}
				if state.pending != nil {
					r.withComposerTeam(session, state.composer, resume, failed)
				} else {
					state.waiters = append(state.waiters, r.afterComposerSave(id, resume, failed))
				}
				return
			}
		}
	}
	if r.composerSaving[id] {
		r.composerWaiters[id] = append(r.composerWaiters[id], r.afterComposerSave(id, func(current protocol.Session) {
			r.withComposerConfig(current, config, next, failed)
		}, failed))
		return
	}
	before, _ := json.Marshal(session.Config)
	after, _ := json.Marshal(config)
	if string(before) == string(after) {
		next(session)
		return
	}
	r.saveComposerConfig(session, config, r.afterComposerSave(id, next, failed))
}

func (r *Runtime) afterComposerSave(id string, next func(protocol.Session), failed func()) func(bool) {
	return func(ok bool) {
		if ok {
			if current, yes := r.session(id); yes {
				next(current)
				return
			}
		}
		failed()
	}
}

func composerConfigAfterTeam(before, selected, current protocol.SessionConfig) protocol.SessionConfig {
	if selected.Provider == before.Provider && selected.Model == before.Model {
		selected.Provider, selected.Model, selected.Credential = current.Provider, current.Model, current.Credential
		if reflect.DeepEqual(selected.Effort, before.Effort) {
			selected.Effort = current.Effort
		}
		if maps.Equal(selected.Features, before.Features) {
			selected.Features = current.Features
		}
	}
	return selected
}

func (r *Runtime) saveComposerConfig(session protocol.Session, config protocol.SessionConfig, done func(bool)) {
	id := session.ID.String()
	r.composerSaving[id] = true
	value, _ := json.Marshal(config)
	r.composerObserved[id] = string(value)
	if r.composerObservedConfig == nil {
		r.composerObservedConfig = map[string]protocol.SessionConfig{}
	}
	r.composerObservedConfig[id] = cloneSessionConfig(config)
	r.execute(protocol.Command{Kind: "set_session_config", Data: protocol.CommandSetSessionConfigPayload{Session: session.ID, ExpectedRevision: session.Revision, Config: config}}, func(c *ui.Context, output protocol.Output, err error) {
		ok := err == nil
		if ok {
			updated, valid := detail[protocol.Session](output.Data)
			ok = valid && updated.ID == session.ID && updated.Revision > session.Revision
			if ok {
				r.admittedSessions[id] = updated
				r.composerRevisions[id] = updated.Revision
			} else {
				err = fileActionFault(protocol.ErrorCodeOutcomeUnknown, "session configuration result is unavailable")
			}
		}
		if !ok {
			if !r.failUnsubmitted(c, id, err) {
				r.report(c, err, "session_changed")
			}
		}
		r.composerSaving[id] = false
		waiters := r.composerWaiters[id]
		delete(r.composerWaiters, id)
		if done != nil {
			done(ok)
		}
		for _, f := range waiters {
			f(ok)
		}
	})
}
