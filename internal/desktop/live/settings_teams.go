package live

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A skill write bumps the role once. Cache the exact acknowledged base for
// the next role save, even when its roster event has not arrived yet.
func (r *Runtime) roleSkillCommand(base protocol.RoleProfile, ref string, cmd protocol.Command, done settings.RoleSkillDone) {
	if cmd.Kind == "" {
		done(kit.Failed, viewmodel.Role{})
		return
	}
	finish := func(c *ui.Context, output protocol.Output, err error) {
		role, ok := decodeTeamOutput[protocol.RoleProfile](output.Data)
		if err == nil && (output.Kind != "role" || !ok || role.ID != base.ID || role.Revision != base.Revision+1) {
			err = fmt.Errorf("unexpected role skill response")
		}
		if err != nil {
			if cmd.Kind == "install_role_skill" {
				r.skillReport(c, err)
			} else {
				kit.Toast(c, teamOutcome(err), i18n.T(c, teamErrorKey(false, faultCode(err))))
			}
			if done != nil {
				done(teamOutcome(err), viewmodel.Role{})
			}
		} else {
			r.applyTeamOutput(output)
			key := "team_saved"
			if cmd.Kind == "install_role_skill" {
				key = "market_installed"
			}
			kit.Toast(c, kit.Done, i18n.T(c, key))
			done(kit.Done, roleView(role))
		}
		r.requestUpdate(c)
	}
	if cmd.Kind != "install_role_skill" {
		if request := r.executeScoped("teams/role-skill", cmd, finish); request == (protocol.RequestID{}) {
			// A duplicate has no callback. An offline rejection may still post
			// an error toast, but must not complete this editor action twice.
			done(kit.Failed, viewmodel.Role{})
			done = nil
		}
		return
	}
	if !r.installRoleSkill(ref, cmd, finish) {
		done(kit.Failed, viewmodel.Role{})
	}
}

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
			// Use the editing session's base, not a possibly newer roster snapshot.
			skill := func(draft viewmodel.Role, ref string, done settings.RoleSkillDone, makeCommand func(protocol.RoleID) protocol.Command) {
				if !target.Current() {
					done(kit.Failed, viewmodel.Role{})
					return
				}
				base, ok := owner.teams.roles[profileKey(draft.ID, draft.Revision)]
				if !ok {
					done(kit.Failed, viewmodel.Role{})
					return
				}
				owner.roleSkillCommand(base, ref, makeCommand(base.ID), done)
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
				ToggleRoleSkill: func(draft viewmodel.Role, id string, enabled bool, done settings.RoleSkillDone) {
					skill(draft, id, done, func(role protocol.RoleID) protocol.Command {
						return protocol.Command{Kind: "set_role_skill_enabled", Data: protocol.SetRoleSkillEnabled{Role: role, SkillID: id, Enabled: enabled, ExpectedRevision: draft.Revision}}
					})
				},
				RemoveRoleSkill: func(draft viewmodel.Role, id string, done settings.RoleSkillDone) {
					skill(draft, id, done, func(role protocol.RoleID) protocol.Command {
						return protocol.Command{Kind: "remove_role_skill", Data: protocol.RemoveRoleSkill{Role: role, SkillID: id, ExpectedRevision: draft.Revision}}
					})
				},
				InstallRoleSkillFromGlobal: func(draft viewmodel.Role, id string, done settings.RoleSkillDone) {
					skill(draft, id, done, func(role protocol.RoleID) protocol.Command {
						return protocol.Command{Kind: "install_role_skill", Data: protocol.InstallRoleSkill{Role: role, GlobalSkillID: id, ExpectedRevision: draft.Revision}}
					})
				},
				InstallRoleSkillFromMarket: func(draft viewmodel.Role, id string, done settings.RoleSkillDone) {
					skill(draft, id, done, func(role protocol.RoleID) protocol.Command {
						return owner.marketRoleSkillCommand(id, role, draft.Revision)
					})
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
