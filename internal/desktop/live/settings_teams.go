package live

import (
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *Runtime) BindTeamSettings() settings.WindowBinding {
	return settings.WindowBinding{
		Blocked: func(string) { r.App.Settings.SetTeamChannels(nil) },
		Mount: func(target settings.PageTarget) settings.PageBinding {
			m := target.Model
			owner := r.runtimeFor(target.Node)
			if owner.teams == nil {
				owner.initTeams()
			}
			ownedCatalog := false
			if m.PackageActions == nil {
				m.PackageActions = &settings.PackageActions{
					Catalog: r.packageCatalogServiceFor(owner),
				}
				ownedCatalog = true
			}
			m.TeamActions = &settings.TeamActions{
				InstallTeamTemplate: func(key string, done func(kit.Outcome)) {
					if !target.Current() {
						done(kit.Failed)
						return
					}
					owner.teamCommand("install-template/"+key, protocol.Command{Kind: "install_team_template", Data: protocol.InstallTeamTemplate{Key: key}}, true, "team_saved", done)
				},
				SaveTeam: func(team viewmodel.Team, done func(kit.Outcome)) {
					if target.Current() {
						owner.saveTeam(team, done)
					} else {
						done(kit.Failed)
					}
				},
				SaveRole: func(role viewmodel.Role, done func(kit.Outcome)) {
					if target.Current() {
						owner.saveRole(role, done)
					} else {
						done(kit.Failed)
					}
				},
				RemoveTeam: func(team viewmodel.Team, done func(kit.Outcome)) {
					if target.Current() {
						owner.removeTeam(team, done)
					} else {
						done(kit.Failed)
					}
				},
				RemoveRole: func(role viewmodel.Role, done func(kit.Outcome)) {
					if target.Current() {
						owner.removeRole(role, done)
					} else {
						done(kit.Failed)
					}
				},
				ToggleRoleSkill: func(roleID, skillID string, enabled bool, done func(kit.Outcome)) {
					if !target.Current() {
						done(kit.Failed)
						return
					}
					var rid protocol.RoleID
					var rev uint64
					for _, role := range owner.snapshot().Roles {
						if role.ID.String() == roleID {
							rid, rev = role.ID, role.Revision
							break
						}
					}
					if rid == (protocol.RoleID{}) {
						done(kit.Failed)
						return
					}
					owner.teamCommand("toggle-role-skill/"+roleID+"/"+skillID, protocol.Command{
						Kind: "set_role_skill_enabled",
						Data: protocol.SetRoleSkillEnabled{Role: rid, SkillID: skillID, Enabled: enabled, ExpectedRevision: rev},
					}, true, "team_saved", done)
				},
				RemoveRoleSkill: func(roleID, skillID string, done func(kit.Outcome)) {
					if !target.Current() {
						done(kit.Failed)
						return
					}
					var rid protocol.RoleID
					var rev uint64
					for _, role := range owner.snapshot().Roles {
						if role.ID.String() == roleID {
							rid, rev = role.ID, role.Revision
							break
						}
					}
					if rid == (protocol.RoleID{}) {
						done(kit.Failed)
						return
					}
					owner.teamCommand("remove-role-skill/"+roleID+"/"+skillID, protocol.Command{
						Kind: "remove_role_skill",
						Data: protocol.RemoveRoleSkill{Role: rid, SkillID: skillID, ExpectedRevision: rev},
					}, true, "team_saved", done)
				},
				InstallRoleSkillFromGlobal: func(roleID, globalSkillID string, done func(kit.Outcome)) {
					if !target.Current() {
						done(kit.Failed)
						return
					}
					owner.installRoleSkill(roleID, globalSkillID, true, done)
				},
				InstallRoleSkillFromMarket: func(roleID, marketSkillID string, done func(kit.Outcome)) {
					if !target.Current() {
						done(kit.Failed)
						return
					}
					owner.installRoleSkill(roleID, marketSkillID, false, done)
				},
				OpenMarketBots: func() {
					r.App.Settings.MarketKind = 3
					r.App.Navigate(shell.MarketPage)
				},
			}
			var projected, skillsProjected bool
			var roster, providers, skillsRev, skillsProj uint64
			return settings.PageBinding{
				Follow: func() {
					revision := owner.controller.ProviderRevision()
					if !projected || providers != revision {
						m.SetTeamChannels(owner.modelChannels(owner.snapshot().Providers))
						providers = revision
					}
					rev := owner.controller.Revision()
					if !projected || roster != rev {
						owner.projectRoster(m)
						projected, roster = true, rev
					}
					if m != r.App.Settings.Model {
						if owner == r.packageOwner() {
							skillsProjected = false
							m.SkillList = r.App.Settings.SkillList
							if len(r.App.Settings.MarketSources) > 0 {
								m.MarketSources = r.App.Settings.MarketSources
							}
						} else {
							var proj uint64
							if owner.packages != nil {
								proj = owner.packages.catalogProjection
							}
							if !skillsProjected || skillsRev != rev || skillsProj != proj {
								m.SkillList = owner.projectedSkillList()
								skillsProjected = true
								skillsRev, skillsProj = rev, proj
							}
						}
					}
				},
				Close: func() {
					if page := m.TeamPageState; page != nil {
						page.CloseDialogs()
					}
					m.TeamActions, m.Roles, m.Teams = nil, nil, nil
					if ownedCatalog {
						m.PackageActions, m.SkillList = nil, nil
					}
					m.SetTeamChannels(nil)
				},
			}
		},
	}
}
