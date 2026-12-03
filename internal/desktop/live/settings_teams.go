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
				OpenMarketBots: func() {
					r.App.Settings.MarketKind = 3
					r.App.Navigate(shell.MarketPage)
				},
			}
			var projected bool
			var roster, providers, scores uint64
			return settings.PageBinding{
				Follow: func() {
					revision := owner.controller.ProviderRevision()
					if !projected || providers != revision || scores != owner.modelScores.revision {
						m.SetTeamChannels(owner.modelChannels(owner.snapshot().Providers))
						providers, scores = revision, owner.modelScores.revision
					}
					if revision := owner.controller.Revision(); !projected || roster != revision {
						owner.projectRoster(m)
						projected, roster = true, revision
					}
				},
				Close: func() {
					if page := m.TeamPageState; page != nil {
						page.CloseDialogs()
					}
					m.TeamActions, m.Roles, m.Teams = nil, nil, nil
					m.SetTeamChannels(nil)
				},
			}
		},
	}
}
