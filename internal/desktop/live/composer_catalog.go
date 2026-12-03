package live

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// composerCatalog is what a conversation's composer offers: its model lists,
// its reference and command pages, and its memoized context meter. Building
// them on every frame or streaming turn allocated them again while the catalog
// inputs were unchanged, so each part is kept until the key it was derived
// from changes. The slices are shared by frames and clipped, so a frame's
// additions reallocate instead of writing into them.
type composerCatalog struct {
	seen                 bool
	modelsKey            composerModelsKey
	modelsGen            uint64
	models, members      []composer.Model
	families             []composer.Family
	referencesKey        composerReferencesKey
	referencesGen        uint64
	references, commands []composer.Reference
	groupTeams           []composer.Reference
	modelCommands        []composer.Reference
	filesRefKey          composerFilesReferencesKey
	filesRefGen          uint64
	filesReferences      []composer.Reference
	connRefKey           composerConnectionReferencesKey
	connReferences       []composer.Reference
	meter                contextMeterCache
}

type composerFilesReferencesKey struct {
	valid               bool
	referencesGen       uint64
	hasFiles, hasAttach bool
}

type composerConnectionReferencesKey struct {
	valid                bool
	filesRefGen          uint64
	hasDatabases, hasSSH bool
}

func sameReferenceSlice(a, b []composer.Reference) bool {
	if len(a) != len(b) {
		return false
	}
	return len(a) == 0 || &a[0] == &b[0]
}

// composerModelsKey tracks only the inputs projectComposerModels reads, so
// unrelated snapshot or turn activity does not rebuild the model lists.
type composerModelsKey struct {
	valid            bool
	providerRevision uint64
	scoresRevision   uint64
	models           *composer.Model
	modelCount       int
	sessionExists    bool
	hasProfile       bool
	profileSource    protocol.NodeID
	profileProvider  protocol.ProviderID
	profileLocalCred bool
	locale           string
	hostLabel        string
	model            string
	effort           float64
}

// composerReferencesKey tracks only the inputs catalogReferences reads, so
// active turn streaming and unrelated callbacks keep the reference pages warm.
type composerReferencesKey struct {
	valid                bool
	modelsGen            uint64
	sessionExists        bool
	model                string
	project              string
	worktree             string
	packageLocale        string
	teamLocale           string
	snapshotHash         uint64
	rolesHash            uint64
	recipientGroup       bool
	recipientTeam        string
	recipientRole        protocol.RoleID
	recipientMembersHash uint64
	projectMentions      bool
	projectCatalog       *protocol.ResourceCatalog
	pluginsHash          uint64
	skillsHash           uint64
}

func (r *Runtime) composerModelsKey(c *ui.Context, cv *viewmodel.Conversation, comp *composer.State, models []composer.Model) composerModelsKey {
	key := composerModelsKey{
		valid:            true,
		providerRevision: r.controller.ProviderRevision(),
		scoresRevision:   r.modelScores.revision,
		modelCount:       len(models),
		locale:           c.Locale(),
		model:            comp.Model,
		effort:           comp.Effort,
	}
	if len(models) > 0 {
		key.models = &models[0]
	}
	if session, ok := r.session(cv.ID); ok {
		key.sessionExists = true
		if session.Profile != nil {
			key.hasProfile = true
			key.profileSource = session.Profile.Source
			key.profileProvider = session.Profile.Provider.ID
			key.profileLocalCred = r.hasLocalProviderCredential(session.Profile.Provider)
		}
	}
	if key.hasProfile || !key.sessionExists && r.parent != nil {
		key.hostLabel = r.hostLabel(c, r.controller.Target())
	}
	return key
}

func (r *Runtime) composerReferencesKey(cv *viewmodel.Conversation, comp *composer.State, modelsGen uint64) composerReferencesKey {
	snapshot, revision := r.snapshotAt()
	key := composerReferencesKey{
		valid:         true,
		modelsGen:     modelsGen,
		model:         comp.Model,
		project:       comp.Project,
		worktree:      comp.Worktree,
		packageLocale: r.packageLocale(),
		snapshotHash:  r.referencesSnapshotHash(snapshot, revision),
		pluginsHash:   r.pluginReferencesHash(snapshot),
		skillsHash:    r.skillReferencesHash(snapshot),
	}
	if r.teams != nil {
		key.teamLocale = r.teams.locale
	}
	if session, ok := r.session(cv.ID); ok {
		key.sessionExists = true
		key.rolesHash = hashRoleProfiles(session.Roles.Profiles)
	}
	return key
}

const (
	catalogHashOffset = 14695981039346656037
	catalogHashPrime  = 1099511628211
)

func catalogMixU64(h, v uint64) uint64 {
	return (h ^ v) * catalogHashPrime
}

func catalogMixBool(h uint64, v bool) uint64 {
	if v {
		return catalogMixU64(h, 1)
	}
	return catalogMixU64(h, 0)
}

func catalogMixBytes(h uint64, b []byte) uint64 {
	h = catalogMixU64(h, uint64(len(b)))
	for _, c := range b {
		h = (h ^ uint64(c)) * catalogHashPrime
	}
	return h
}

func catalogMixString(h uint64, s string) uint64 {
	h = catalogMixU64(h, uint64(len(s)))
	for i := range len(s) {
		h = (h ^ uint64(s[i])) * catalogHashPrime
	}
	return h
}

func hashGroupChatMembers(members *protocol.GroupChatMembers) uint64 {
	h := uint64(catalogHashOffset)
	if members == nil {
		return catalogMixBool(h, false)
	}
	h = catalogMixBool(h, true)
	h = catalogMixU64(h, uint64(len(members.Teams)))
	for i := range members.Teams {
		h = catalogMixBytes(h, members.Teams[i][:])
	}
	h = catalogMixU64(h, uint64(len(members.Roles)))
	for i := range members.Roles {
		h = catalogMixBytes(h, members.Roles[i][:])
	}
	return h
}

func hashRoleProfiles(roles []protocol.RoleProfile) uint64 {
	h := uint64(catalogHashOffset)
	h = catalogMixU64(h, uint64(len(roles)))
	for i := range roles {
		role := &roles[i]
		h = catalogMixBytes(h, role.ID[:])
		h = catalogMixU64(h, role.Revision)
		h = catalogMixString(h, role.Name)
		h = catalogMixString(h, role.Description)
		h = catalogMixString(h, role.Key)
		h = catalogMixString(h, roleAvatar(role.Appearance))
	}
	return h
}

func (r *Runtime) referencesSnapshotHash(snapshot protocol.Snapshot, revision uint64) uint64 {
	root, host := r.localRuntime(), r.controller.Target()
	hidden := len(root.confirmedRemovals[host])
	for key, pending := range root.sessionRemovals {
		if key.host == host {
			hidden += len(pending.hidden)
		}
	}
	if hidden == 0 && r.refSnapshotValid && r.refSnapshotRev == revision {
		return r.refSnapshotHash
	}
	h := uint64(catalogHashOffset)
	h = catalogMixU64(h, uint64(len(snapshot.Projects)))
	for i := range snapshot.Projects {
		p := &snapshot.Projects[i]
		h = catalogMixBytes(h, p.ID[:])
		h = catalogMixString(h, p.Name)
	}
	h = catalogMixU64(h, uint64(len(snapshot.Worktrees)))
	for i := range snapshot.Worktrees {
		w := &snapshot.Worktrees[i]
		h = catalogMixBytes(h, w.ID[:])
		if w.Project != nil {
			h = catalogMixBool(h, true)
			h = catalogMixBytes(h, w.Project[:])
		} else {
			h = catalogMixBool(h, false)
		}
		h = catalogMixBool(h, w.Main)
		h = catalogMixString(h, w.Path)
	}
	for i := range snapshot.Sessions {
		s := &snapshot.Sessions[i]
		if s.Archived || (hidden > 0 && r.sessionHidden(s.ID)) {
			continue
		}
		h = catalogMixBytes(h, s.ID[:])
		if s.Project != nil {
			h = catalogMixBool(h, true)
			h = catalogMixBytes(h, s.Project[:])
		} else {
			h = catalogMixBool(h, false)
		}
		h = catalogMixString(h, s.Activity.Title)
	}
	h = catalogMixU64(h, hashRoleProfiles(snapshot.Roles))
	for _, team := range snapshot.Teams {
		h = catalogMixBytes(h, team.ID[:])
		h = catalogMixU64(h, team.Revision)
		h = catalogMixString(h, teamAvatar(team.Appearance))
		h = catalogMixU64(h, uint64(len(team.Members)))
		for i := range team.Members {
			h = catalogMixBytes(h, team.Members[i][:])
		}
	}
	h = catalogMixU64(h, uint64(len(snapshot.Plugins)))
	for i := range snapshot.Plugins {
		p := &snapshot.Plugins[i]
		h = catalogMixString(h, p.Name)
		h = catalogMixBool(h, p.Enabled)
		h = catalogMixString(h, string(p.Compatibility.Kind))
		h = catalogMixString(h, p.Digest)
		h = catalogMixU64(h, p.SettingsRevision)
	}
	h = catalogMixU64(h, uint64(len(snapshot.NativeSkills)))
	for i := range snapshot.NativeSkills {
		ns := &snapshot.NativeSkills[i]
		h = catalogMixString(h, ns.Package)
		h = catalogMixString(h, ns.Skill.Name)
		h = catalogMixString(h, ns.Skill.Description)
	}
	if hidden == 0 {
		r.refSnapshotRev = revision
		r.refSnapshotHash = h
		r.refSnapshotValid = true
	}
	return h
}

func (r *Runtime) pluginReferencesHash(snapshot protocol.Snapshot) uint64 {
	if r.packages == nil {
		return 0
	}
	h := uint64(catalogHashOffset)
	for i := range snapshot.Plugins {
		summary := &snapshot.Plugins[i]
		if !summary.Enabled || summary.Compatibility.Kind != "compatible" {
			continue
		}
		info, exists := r.packages.infos[summary.Name]
		h = catalogMixBool(h, exists)
		if !exists {
			continue
		}
		h = catalogMixString(h, info.Summary.Name)
		h = catalogMixString(h, info.Summary.Digest)
		h = catalogMixU64(h, info.Summary.SettingsRevision)
		h = catalogMixString(h, stringValue(info.Summary.Description))
		if info.Extension != nil {
			h = catalogMixBool(h, true)
			h = catalogMixString(h, string(info.Extension.Scope))
			if info.Extension.Display != nil {
				h = catalogMixString(h, info.Extension.Display.Label)
			}
			if info.Extension.Description != nil {
				h = catalogMixString(h, info.Extension.Description.Label)
			}
		} else {
			h = catalogMixBool(h, false)
		}
	}
	return h
}

func (r *Runtime) skillReferencesHash(snapshot protocol.Snapshot) uint64 {
	if r.teams == nil {
		return 0
	}
	h := uint64(catalogHashOffset)
	for i := range snapshot.Plugins {
		installed := &snapshot.Plugins[i]
		if !installed.Enabled {
			continue
		}
		ref := protocol.PluginReference{Name: installed.Name, Digest: installed.Digest, SettingsRevision: installed.SettingsRevision}
		info, ok := r.teams.skills[ref]
		h = catalogMixBool(h, ok)
		if !ok {
			continue
		}
		h = catalogMixString(h, info.Summary.Name)
		h = catalogMixString(h, info.Summary.Digest)
		h = catalogMixU64(h, info.Summary.SettingsRevision)
		if info.Extension != nil {
			h = catalogMixBool(h, true)
			h = catalogMixString(h, string(info.Extension.Scope))
		} else {
			h = catalogMixBool(h, false)
		}
		h = catalogMixU64(h, uint64(len(info.Skills)))
		for j := range info.Skills {
			h = catalogMixString(h, info.Skills[j].Name)
			h = catalogMixString(h, info.Skills[j].Description)
		}
	}
	return h
}

func (r *Runtime) composerCatalog(id string) *composerCatalog {
	if r.composerCatalogs == nil {
		r.composerCatalogs = map[string]*composerCatalog{}
	}
	catalog := r.composerCatalogs[id]
	if catalog == nil {
		catalog = &composerCatalog{}
		r.composerCatalogs[id] = catalog
	}
	catalog.seen = true
	return catalog
}

func (r *Runtime) releaseComposerCatalogs() {
	for id, catalog := range r.composerCatalogs {
		if !catalog.seen {
			delete(r.composerCatalogs, id)
		} else {
			catalog.seen = false
		}
	}
}

// projectComposerModels offers the conversation's models, named by their
// configuration's source, with the chosen model's measured score.
func (r *Runtime) projectComposerModels(c *ui.Context, cv *viewmodel.Conversation, comp *composer.State, ctx *composer.Context) {
	catalog := r.composerCatalog(cv.ID)
	if key := r.composerModelsKey(c, cv, comp, ctx.Models); catalog.modelsKey != key {
		catalog.modelsKey = key
		catalog.modelsGen++
		models := r.offeredModels(cv.ID, ctx.Models)
		// Slash commands show the provider's original name. The model picker
		// below also identifies the host that supplied a forwarded model.
		catalog.modelCommands = make([]composer.Reference, len(models))
		for i, model := range models {
			catalog.modelCommands[i] = composer.Reference{ID: model.ID, Kind: composer.ModelCommand, Label: model.Name, Insert: model.ID, Description: model.Provider, Icon: icons.Bot}
		}
		r.nameModelSources(c, cv.ID, models)
		members := r.memberModels(models)
		for i := range models {
			model := &models[i]
			if model.ID == comp.Model && model.Reasoning {
				model.Score = r.measuredScore(model.ID, parseEffort(comp.EffortName(nil, *model)))
			}
		}
		var families []composer.Family
		for _, family := range composerFamilies {
			if slices.ContainsFunc(models, func(m composer.Model) bool { return m.Family == family.ID }) {
				families = append(families, family)
			}
		}
		catalog.models, catalog.members, catalog.families = slices.Clip(models), slices.Clip(members), slices.Clip(families)
	}
	ctx.Models, ctx.MemberModels, ctx.Families = catalog.models, catalog.members, catalog.families
}

func (r *Runtime) scopedCatalogReferences(cv *viewmodel.Conversation, comp *composer.State, draft *viewapi.ConversationDraft, projectMentions bool) ([]composer.Reference, []composer.Reference) {
	catalog := r.composerCatalog(cv.ID)
	key := r.composerReferencesKey(cv, comp, catalog.modelsGen)
	session, exists := r.session(cv.ID)
	recipients := mentionScope(session, exists, comp.Team, draft)
	if isDirectoryTeamSession(session) || draft != nil && draft.Association != nil && draft.Association.RequestedDirectory == "team" {
		if !r.groupMemberMentions(session, draft) {
			// A group with no lead has no individually addressable speakers.
			recipients.members = &protocol.GroupChatMembers{}
		}
	}
	key.recipientGroup = recipients.group
	key.recipientTeam = recipients.team
	key.recipientRole = recipients.role
	key.recipientMembersHash = hashGroupChatMembers(recipients.members)
	key.projectMentions = projectMentions
	if projectMentions && r.parent == nil {
		key.projectCatalog = r.resourceCatalog
	}
	if catalog.referencesKey != key {
		catalog.referencesKey = key
		catalog.referencesGen++
		references, commands := r.references(cv, comp, catalog.models, catalog.modelCommands, recipients, projectMentions)
		catalog.groupTeams = nil
		if recipients.group && r.teams != nil {
			catalog.groupTeams = groupTeamReferences(r.snapshot().Teams, r.snapshot().Roles, recipients.members)
		}
		catalog.references, catalog.commands = slices.Clip(references), slices.Clip(commands)
	}
	entities := r.entityMentionPages()
	if len(entities) == 0 {
		return catalog.references, catalog.commands
	}
	return mergeEntityReferences(catalog.references, entities), catalog.commands
}

func mergeEntityReferences(base, entities []composer.Reference) []composer.Reference {
	if len(entities) == 0 {
		return base
	}
	var contextEntities, otherEntities []composer.Reference
	for _, ref := range entities {
		if ref.Group == "reference_group_context" {
			contextEntities = append(contextEntities, ref)
		} else {
			otherEntities = append(otherEntities, ref)
		}
	}
	if len(contextEntities) == 0 {
		refs := make([]composer.Reference, 0, len(base)+len(otherEntities))
		refs = append(refs, base...)
		refs = append(refs, otherEntities...)
		return refs
	}
	insertAt := 0
	for i, ref := range base {
		if ref.Group == "reference_group_context" {
			insertAt = i + 1
		}
	}
	refs := make([]composer.Reference, 0, len(base)+len(entities))
	refs = append(refs, base[:insertAt]...)
	refs = append(refs, contextEntities...)
	refs = append(refs, base[insertAt:]...)
	refs = append(refs, otherEntities...)
	return refs
}
