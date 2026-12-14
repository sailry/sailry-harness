package store

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func ReadTeamSettings(ctx context.Context, db *sql.Conn) (protocol.TeamSettings, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return protocol.TeamSettings{}, err
	}
	var stored *protocol.TeamSettings
	if user.Local {
		stored, err = readBody[protocol.TeamSettings](ctx, db, "SELECT body FROM team_settings WHERE singleton=1")
	} else {
		stored, err = readBody[protocol.TeamSettings](ctx, db, "SELECT body FROM user_team_settings WHERE user=?1", user.ID.String())
	}
	if err != nil {
		return protocol.TeamSettings{}, err
	}
	if stored == nil {
		return protocol.DefaultTeamSettings(), nil
	}
	return *stored, nil
}
func SupportsTeamRead(kind string) bool {
	return kind == "list_roles" || kind == "list_teams" || kind == "read_team_settings" || plugins.SkillsEnabled && kind == "read_role_skills"
}
func SupportsTeamCommand(kind string) bool {
	return kind == "install_team_template" || kind == "put_role" || kind == "remove_role" || kind == "put_team" || kind == "remove_team" || kind == "save_team_settings" || plugins.SkillsEnabled && (kind == "put_role_skill" || kind == "remove_role_skill" || kind == "set_role_skill_enabled")
}
func ReadTeamCommand(ctx context.Context, db *sql.Conn, command protocol.Command) (protocol.Output, error) {
	switch command.Kind {
	case "list_roles":
		value, err := ReadRoles(ctx, db)
		return protocol.Output{Kind: "roles", Data: value}, err
	case "list_teams":
		value, err := ReadTeams(ctx, db)
		return protocol.Output{Kind: "teams", Data: value}, err
	case "read_team_settings":
		value, err := ReadTeamSettings(ctx, db)
		return protocol.Output{Kind: "team_settings", Data: value}, err
	case "read_role_skills":
		if !plugins.SkillsEnabled {
			return protocol.Output{}, plugins.SkillsUnavailable()
		}
		input := command.Data.(*protocol.ReadRoleSkills)
		value, err := ReadRoleSkills(ctx, db, input.Role)
		return protocol.Output{Kind: "role_skills", Data: value}, err
	}
	return protocol.Output{}, invalid("unsupported team read")
}
func ExecuteTeamCommand(ctx context.Context, db *sql.Conn, command protocol.Command) (protocol.Output, []protocol.Event, error) {
	return ExecuteTeamCommandAt(ctx, db, command, time.Now())
}

// ExecuteTeamCommandAt applies a command and its discussion cancellations at
// the same Node time.
func ExecuteTeamCommandAt(ctx context.Context, db *sql.Conn, command protocol.Command, now time.Time) (protocol.Output, []protocol.Event, error) {
	switch v := command.Data.(type) {
	case *protocol.InstallTeamTemplate:
		return installTeamTemplate(ctx, db, v.Key)
	case *protocol.CommandPutRolePayload:
		value, err := putRole(ctx, db, v.Role, v.ExpectedRevision)
		return protocol.Output{Kind: "role", Data: value}, []protocol.Event{{Kind: "role_changed", Data: value}}, err
	case *protocol.PutRoleSkill:
		if !plugins.SkillsEnabled {
			return protocol.Output{}, nil, plugins.SkillsUnavailable()
		}
		value, err := putRoleSkill(ctx, db, v, now)
		return protocol.Output{Kind: "role", Data: value}, []protocol.Event{{Kind: "role_changed", Data: value}}, err
	case *protocol.RemoveRoleSkill:
		if !plugins.SkillsEnabled {
			return protocol.Output{}, nil, plugins.SkillsUnavailable()
		}
		value, err := removeRoleSkill(ctx, db, v)
		return protocol.Output{Kind: "role", Data: value}, []protocol.Event{{Kind: "role_changed", Data: value}}, err
	case *protocol.SetRoleSkillEnabled:
		if !plugins.SkillsEnabled {
			return protocol.Output{}, nil, plugins.SkillsUnavailable()
		}
		value, err := setRoleSkillEnabled(ctx, db, v)
		return protocol.Output{Kind: "role", Data: value}, []protocol.Event{{Kind: "role_changed", Data: value}}, err
	case *protocol.CommandPutTeamPayload:
		value, err := putTeam(ctx, db, v.Team, v.ExpectedRevision)
		return protocol.Output{Kind: "team", Data: value}, []protocol.Event{{Kind: "team_changed", Data: value}}, err
	case *protocol.CommandRemoveRolePayload:
		current, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", v.Role.String())
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if current == nil {
			return protocol.Output{}, nil, fault(protocol.ErrorCodeNotFound, "role does not exist")
		}
		if err = checkRevision(current.Revision, v.ExpectedRevision); err != nil {
			return protocol.Output{}, nil, err
		}
		if _, err = db.ExecContext(ctx, "DELETE FROM roles WHERE id=?1", v.Role.String()); err != nil {
			return protocol.Output{}, nil, err
		}
		teams, err := ReadTeams(ctx, db)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		remaining, err := ReadRoles(ctx, db)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		installed := make(map[protocol.RoleID]bool, len(remaining))
		for _, role := range remaining {
			installed[role.ID] = true
		}
		changed := []protocol.TeamProfile{}
		for _, team := range teams {
			if !referencesTeamRole(team, v.Role) {
				continue
			}
			// Drop every member already gone along with the one removed now.
			team.Members = slices.DeleteFunc(team.Members, func(id protocol.RoleID) bool { return !installed[id] })
			if team.Lead != nil && !installed[*team.Lead] {
				team.Lead = nil
			}
			for id := range team.MemberModels {
				if !installed[id] {
					delete(team.MemberModels, id)
				}
			}
			if len(team.MemberModels) == 0 {
				team.MemberModels = nil
			}
			if err := ValidateTeam(team); err != nil {
				return protocol.Output{}, nil, err
			}
			team.Revision, err = nextRevision(team.Revision)
			if err != nil {
				return protocol.Output{}, nil, err
			}
			if err = writeTeam(ctx, db, team); err != nil {
				return protocol.Output{}, nil, err
			}
			changed = append(changed, team)
		}
		changes, err := archiveDeletedContacts(ctx, db, DirectoryRole, v.Role.String(), now)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		return protocol.Output{Kind: "roles", Data: remaining}, append([]protocol.Event{{Kind: "role_removed", Data: protocol.EventRoleRemovedPayload{ID: v.Role, Teams: changed}}}, changes...), nil
	case *protocol.CommandRemoveTeamPayload:
		current, err := readUserConfiguration[protocol.TeamProfile](ctx, db, "teams", v.Team.String())
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if current == nil {
			return protocol.Output{}, nil, fault(protocol.ErrorCodeNotFound, "team does not exist")
		}
		if err = checkRevision(current.Revision, v.ExpectedRevision); err != nil {
			return protocol.Output{}, nil, err
		}
		_, err = db.ExecContext(ctx, "DELETE FROM teams WHERE id=?1", v.Team.String())
		if err != nil {
			return protocol.Output{}, nil, err
		}
		changes, err := archiveDeletedContacts(ctx, db, DirectoryTeam, v.Team.String(), now)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		remaining, err := ReadTeams(ctx, db)
		return protocol.Output{Kind: "teams", Data: remaining}, append([]protocol.Event{{Kind: "team_removed", Data: protocol.EventTeamRemovedPayload{ID: v.Team}}}, changes...), err
	case *protocol.TeamSettings:
		if v.ChildConcurrency == 0 {
			return protocol.Output{}, nil, invalid("child concurrency must be a positive integer")
		}
		current, err := ReadTeamSettings(ctx, db)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if err = checkRevision(current.Revision, v.Revision); err != nil {
			return protocol.Output{}, nil, err
		}
		value := *v
		value.DefaultRosterSeeded = value.DefaultRosterSeeded || current.DefaultRosterSeeded
		value.Revision, err = nextRevision(current.Revision)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		body, err := encode(value)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		user, err := CurrentUser(ctx, db)
		if err != nil {
			return protocol.Output{}, nil, err
		}
		if user.Local {
			_, err = db.ExecContext(ctx, "INSERT INTO team_settings(singleton,body) VALUES(1,?1) ON CONFLICT(singleton) DO UPDATE SET body=excluded.body", body)
		} else {
			_, err = db.ExecContext(ctx, "INSERT INTO user_team_settings(user,body) VALUES(?1,?2) ON CONFLICT(user) DO UPDATE SET body=excluded.body", user.ID.String(), body)
		}
		return protocol.Output{Kind: "team_settings", Data: value}, []protocol.Event{{Kind: "team_settings_changed", Data: protocol.EventTeamSettingsChangedPayload{Revision: value.Revision}}}, err
	}
	return protocol.Output{}, nil, invalid("unsupported team command")
}

func referencesTeamRole(team protocol.TeamProfile, id protocol.RoleID) bool {
	if slices.Contains(team.Members, id) {
		return true
	}
	if team.Lead != nil && *team.Lead == id {
		return true
	}
	_, hasModel := team.MemberModels[id]
	return hasModel
}
