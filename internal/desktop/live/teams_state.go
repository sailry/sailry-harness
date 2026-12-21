package live

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// teamState retains immutable editor bases and pending commands, not history.
type teamState struct {
	roles           map[string]protocol.RoleProfile
	teams           map[string]protocol.TeamProfile
	creates         map[string]protocol.Command
	observed        uint64
	reading         bool
	settingsSaving  map[protocol.TeamSettings]func() bool
	settingsUnknown *protocol.TeamSettings
	composers       map[string]*teamComposer
	childParents    map[string]protocol.SessionID
	childScopes     liveChildScopes
	skills          map[protocol.PluginReference]protocol.PluginInfo
	skillReads      map[protocol.PluginReference]bool
	skillFailures   map[protocol.PluginReference]bool
	locale          string
}

// initTeams starts the per-Node conversation and profile state.
func (r *Runtime) initTeams() {
	r.teams = newTeamState()
}

func newTeamState() *teamState {
	return &teamState{roles: map[string]protocol.RoleProfile{}, teams: map[string]protocol.TeamProfile{}, creates: map[string]protocol.Command{}, composers: map[string]*teamComposer{}, childParents: map[string]protocol.SessionID{}, skills: map[protocol.PluginReference]protocol.PluginInfo{}, skillReads: map[protocol.PluginReference]bool{}, skillFailures: map[protocol.PluginReference]bool{}}
}

func profileKey(id string, revision uint64) string { return fmt.Sprintf("%s/%d", id, revision) }

// activeRosterEditor returns this Node's independently mounted dialog.
func (r *Runtime) activeRosterEditor() *settings.FloatingEditor {
	if r.App != nil && r.App.Settings != nil {
		editor := r.App.Settings.Floating
		if editor != nil && editor.Section == settings.Teams && editor.Node == r.controller.Target().String() && editor.Current() {
			return editor
		}
	}
	return nil
}

// eachTeamModel runs fn on each mounted settings surface showing this Node's roster.
func (r *Runtime) eachTeamModel(fn func(*settings.Model)) {
	if r.currentSettingsPage(settings.Teams) != nil {
		fn(r.App.Settings.Model)
	}
	if editor := r.activeRosterEditor(); editor != nil {
		fn(editor.Model)
	}
}

// teamsFrame refreshes both surfaces that can show the Node's roster after a write.
func (r *Runtime) teamsFrame() {
	r.eachTeamModel(r.projectRoster)
}

func decodeTeamOutput[T any](data any) (T, bool) {
	if v, ok := data.(T); ok {
		return v, true
	}
	if p, ok := data.(*T); ok && p != nil {
		return *p, true
	}
	var zero T
	if data == nil {
		return zero, false
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return zero, false
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		return zero, false
	}
	return out, true
}

// applyTeamOutput updates mounted roster models from the command's own output
// so mutations (especially deletions) reflect immediately without waiting for
// the asynchronous event stream.
func (r *Runtime) applyTeamOutput(output protocol.Output) {
	switch output.Kind {
	case "teams":
		teams, ok := decodeTeamOutput[[]protocol.TeamProfile](output.Data)
		if !ok {
			r.teamsFrame()
			return
		}
		views := make([]viewmodel.Team, 0, len(teams))
		for _, team := range teams {
			r.teams.teams[profileKey(team.ID.String(), team.Revision)] = team
			views = append(views, teamView(team))
		}
		r.eachTeamModel(func(m *settings.Model) {
			m.Teams = slices.Clone(views)
		})
	case "roles":
		roles, ok := decodeTeamOutput[[]protocol.RoleProfile](output.Data)
		if !ok {
			r.teamsFrame()
			return
		}
		views := make([]viewmodel.Role, 0, len(roles))
		installed := make(map[string]bool, len(roles))
		for _, role := range roles {
			r.teams.roles[profileKey(role.ID.String(), role.Revision)] = role
			id := role.ID.String()
			installed[id] = true
			views = append(views, roleView(role))
		}
		r.eachTeamModel(func(m *settings.Model) {
			m.Roles = slices.Clone(views)
			for i := range m.Teams {
				m.Teams[i].Members = slices.DeleteFunc(m.Teams[i].Members, func(id string) bool { return !installed[id] })
				if m.Teams[i].GroupLead != "" && !installed[m.Teams[i].GroupLead] {
					m.Teams[i].GroupLead = ""
				}
				for id := range m.Teams[i].MemberModels {
					if !installed[id] {
						delete(m.Teams[i].MemberModels, id)
					}
				}
			}
		})
	case "team":
		team, ok := decodeTeamOutput[protocol.TeamProfile](output.Data)
		if !ok {
			r.teamsFrame()
			return
		}
		r.teams.teams[profileKey(team.ID.String(), team.Revision)] = team
		view := teamView(team)
		r.eachTeamModel(func(m *settings.Model) {
			if idx := slices.IndexFunc(m.Teams, func(x viewmodel.Team) bool { return x.ID == view.ID }); idx >= 0 {
				m.Teams[idx] = view
			} else {
				m.Teams = append(m.Teams, view)
			}
		})
	case "role":
		role, ok := decodeTeamOutput[protocol.RoleProfile](output.Data)
		if !ok {
			r.teamsFrame()
			return
		}
		r.teams.roles[profileKey(role.ID.String(), role.Revision)] = role
		view := roleView(role)
		r.eachTeamModel(func(m *settings.Model) {
			if idx := slices.IndexFunc(m.Roles, func(x viewmodel.Role) bool { return x.ID == view.ID }); idx >= 0 {
				// The event stream can be ahead of the command response.
				if m.Roles[idx].Revision <= view.Revision {
					m.Roles[idx] = view
				}
			} else {
				m.Roles = append(m.Roles, view)
			}
		})
	default:
		r.teamsFrame()
	}
}

func (r *Runtime) projectRoster(m *settings.Model) {
	snapshot := r.snapshot()
	m.Roles = nil
	for _, role := range snapshot.Roles {
		r.teams.roles[profileKey(role.ID.String(), role.Revision)] = role
		m.Roles = append(m.Roles, roleView(role))
	}
	m.Teams = nil
	for _, team := range snapshot.Teams {
		r.teams.teams[profileKey(team.ID.String(), team.Revision)] = team
		m.Teams = append(m.Teams, teamView(team))
	}
}

// followTeamSettings reads the team settings again when the Node reports
// newer ones, as another controller's save is. A save under way or in doubt
// waits. The Conversation page shows the child concurrency.
func (r *Runtime) followTeamSettings() {
	if r.teams == nil || r.currentSettingsPage(settings.Conversation) == nil {
		return
	}
	if r.snapshot().TeamSettingsRevision > r.teams.observed && !r.teams.reading && !r.App.Settings.Concurrency.Pending && r.teams.settingsUnknown == nil {
		r.readTeamSettings()
	}
}

func roleView(role protocol.RoleProfile) viewmodel.Role {
	model, effort := roleModelView(role.Model)
	view := viewmodel.Role{
		ID:                    role.ID.String(),
		Revision:              role.Revision,
		Key:                   role.Key,
		Name:                  role.Name,
		Description:           role.Description,
		Model:                 model,
		Effort:                effort,
		ReadOnly:              role.ReadOnly,
		ConfigurationReadOnly: role.Source != nil,
		Instructions:          role.Instructions,
		Features:              roleFeatures(role.Model),
		Avatar:                roleAvatar(role.Appearance),
	}
	if role.Catalog != nil {
		view.CatalogID = role.Catalog.ID
		view.CatalogVersion = role.Catalog.Version
	}
	if len(role.BotSkills) > 0 {
		view.BotSkills = make([]viewmodel.RoleSkillSummary, len(role.BotSkills))
		for i, sk := range role.BotSkills {
			origin := string(sk.Origin)
			if origin == "" {
				origin = string(protocol.RoleSkillOriginPreinstalled)
			}
			view.BotSkills[i] = viewmodel.RoleSkillSummary{
				ID:          sk.ID,
				Name:        sk.Name,
				Description: sk.Description,
				Origin:      origin,
				Enabled:     sk.IsEnabled(),
			}
		}
	}
	return view
}

// roleAvatar is the avatar a role's appearance names: its icon, when that
// is an avatar this build has the picture of. Any other icon, one a newer
// peer stored too, is "" and the role shows its mark.
func roleAvatar(appearance *protocol.ProjectsAppearance) string {
	if appearance == nil {
		return ""
	}
	if protocol.ValidBotAvatar(appearance.Icon) {
		return appearance.Icon
	}
	return teamAvatar(appearance)
}

// memberAvatars are the portraits of a squad's members that still exist,
// in member order, for kit.SquadAvatar.
func memberAvatars(roles []protocol.RoleProfile, members []protocol.RoleID) []string {
	var out []string
	for _, id := range members {
		if i := slices.IndexFunc(roles, func(r protocol.RoleProfile) bool { return r.ID == id }); i >= 0 {
			out = append(out, kit.MemberAvatar(id.String(), roleAvatar(roles[i].Appearance)))
		}
	}
	return out
}

// Squads retain their seeded marks.
func teamAvatar(appearance *protocol.ProjectsAppearance) string {
	if appearance != nil {
		if _, ok := protocol.RoleAvatarSeed(appearance.Icon); ok {
			return appearance.Icon
		}
	}
	return ""
}

// childAvatar is the avatar of the role a child was delegated to, "" for
// a child without a role or whose role the Node no longer has.
func childAvatar(roles []protocol.RoleProfile, child protocol.ConversationChild) string {
	if child.Origin.Role == nil {
		return ""
	}
	for _, role := range roles {
		if role.ID == *child.Origin.Role {
			if avatar := roleAvatar(role.Appearance); avatar != "" {
				return avatar
			}
			break
		}
	}
	return protocol.BotAvatarFor(child.Origin.Role.String())
}

// roleFeatures are the feature options a profile's model sets; nil when it
// follows.
func roleFeatures(model *protocol.RoleModel) map[string]string {
	if model == nil || model.Features == nil {
		return nil
	}
	features := maps.Clone(*model.Features)
	if features == nil {
		features = map[string]string{}
	}
	return features
}

func teamView(team protocol.TeamProfile) viewmodel.Team {
	model, effort := roleModelView(team.Model)
	view := viewmodel.Team{ConfigurationReadOnly: team.Source != nil, ID: team.ID.String(), Revision: team.Revision, Name: team.Name, Description: team.Description, Lead: model, Effort: effort, Instructions: team.Instructions, Features: roleFeatures(team.Model), Avatar: teamAvatar(team.Appearance)}
	if team.Lead != nil {
		view.GroupLead = team.Lead.String()
	}
	if len(team.MemberModels) > 0 {
		view.MemberModels = make(map[string]viewmodel.TeamMemberModel, len(team.MemberModels))
		for id, mm := range team.MemberModels {
			m, eff := roleModelView(&mm)
			view.MemberModels[id.String()] = viewmodel.TeamMemberModel{Model: m, Effort: eff, Features: roleFeatures(&mm)}
		}
	}
	for _, member := range team.Members {
		view.Members = append(view.Members, member.String())
	}
	view.Key = team.Key
	return view
}

func roleModelView(model *protocol.RoleModel) (string, string) {
	if model == nil {
		return "", ""
	}
	effort := ""
	if model.Effort != nil {
		effort = effortName(*model.Effort)
	}
	return model.Provider.String() + "/" + model.Model, effort
}

func (r *Runtime) readTeamSettings() {
	page := r.currentSettingsPage(settings.Conversation)
	if page == nil || r.teams == nil || r.teams.reading {
		return
	}
	r.teams.reading = true
	r.teams.observed = r.snapshot().TeamSettingsRevision
	r.async(func() {
		out, err := r.controller.Do(page.target.Context, protocol.Command{Kind: "read_team_settings"})
		r.enqueue(func(c *ui.Context) {
			r.teams.reading = false
			if !page.target.Current() {
				r.readTeamSettings()
				return
			}
			value, valid := detail[protocol.TeamSettings](out.Data)
			if err == nil && (out.Kind != "team_settings" || !valid) {
				err = fmt.Errorf("unexpected team settings response")
			}
			if err != nil {
				r.reportKeys(c, err, "teams_settings_failed", "teams_settings_conflict", "teams_settings_unknown")
				return
			}
			r.acceptTeamRead(value)
		})
	})
}

// acceptTeamRead takes a read's answer, unless a save is under way or in
// doubt, or the answer is older than the settings held: such a read was
// answered before a save whose result was accepted since.
func (r *Runtime) acceptTeamRead(value protocol.TeamSettings) {
	field := &r.App.Settings.Concurrency
	if r.currentSettingsPage(settings.Conversation) == nil || r.teams == nil || field.Pending || r.teams.settingsUnknown != nil || value.Revision < field.Revision {
		return
	}
	r.App.Settings.ConcurrencyReadOnly = value.Source != nil
	if field.Draft == field.Saved {
		field.Draft = float64(value.ChildConcurrency)
	}
	field.Saved, field.Revision = float64(value.ChildConcurrency), value.Revision
	r.teams.observed = value.Revision
}

func (r *Runtime) saveConcurrency() {
	m := &r.App.Settings.Concurrency
	page := r.currentSettingsPage(settings.Conversation)
	if page == nil || r.teams == nil || m.Pending || m.Saved == 0 || r.App.Settings.ConcurrencyReadOnly {
		return
	}
	value := protocol.TeamSettings{Revision: m.Revision, ChildConcurrency: uint64(m.Draft)}
	if r.teams.settingsUnknown != nil {
		value = *r.teams.settingsUnknown
		m.Draft = float64(value.ChildConcurrency)
	}
	m.Pending = true
	state := r.teams
	if state.settingsSaving == nil {
		state.settingsSaving = map[protocol.TeamSettings]func() bool{}
	}
	_, pending := state.settingsSaving[value]
	state.settingsSaving[value] = page.retained
	if pending {
		return
	}
	r.executeScoped("teams/settings", protocol.Command{Kind: "save_team_settings", Data: value}, func(c *ui.Context, out protocol.Output, err error) {
		current := state.settingsSaving[value]
		delete(state.settingsSaving, value)
		outcome := teamOutcome(err)
		settings.Report(c, outcome, settings.Messages{Failed: "teams_settings_failed", Conflict: "teams_settings_conflict", Uncertain: "teams_settings_unknown"})
		// The slider is this Node's only while the page shows it.
		if !current() {
			return
		}
		m.Pending = false
		if outcome == kit.Uncertain {
			r.teams.settingsUnknown = &value
		} else {
			r.teams.settingsUnknown = nil
		}
		if err == nil {
			if saved, ok := detail[protocol.TeamSettings](out.Data); ok && saved.Revision >= m.Revision {
				m.Saved, m.Draft, m.Revision = float64(saved.ChildConcurrency), float64(saved.ChildConcurrency), saved.Revision
				r.teams.observed = saved.Revision
			}
		}
	})
}

func draftKey(kind string, value any) string {
	encoded, _ := json.Marshal(value)
	return kind + "/" + string(encoded)
}

// speakerAvatar draws the avatar of the team or role an addressed reply
// names, its saved one or the one its ID generates. It reports false for a
// name no team or role has now: the transcript keeps the name's own face.
func (r *Runtime) speakerAvatar(c *ui.Context, speaker string, size float32) bool {
	return r.speakerRoleAvatar(c, speaker, "", size)
}

func (r *Runtime) speakerRoleAvatar(c *ui.Context, speaker, speakerRole string, size float32) bool {
	snapshot := r.snapshot()
	if speakerRole != "" {
		for _, role := range snapshot.Roles {
			if role.ID.String() == speakerRole {
				kit.RoleAvatar(c, role.ID.String(), roleAvatar(role.Appearance), size)
				return true
			}
		}
	}
	for _, team := range snapshot.Teams {
		if team.Name == speaker {
			kit.SquadAvatar(c, team.ID.String(), memberAvatars(snapshot.Roles, team.Members), size)
			return true
		}
	}
	for _, role := range snapshot.Roles {
		if role.Name == speaker {
			kit.RoleAvatar(c, role.ID.String(), roleAvatar(role.Appearance), size)
			return true
		}
	}
	return false
}
