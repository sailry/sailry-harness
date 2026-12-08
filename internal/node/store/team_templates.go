package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// The Node transaction covers the entire installation, including catalog events.
// Existing Bots with matching keys keep their configuration and identities.
func installTeamTemplate(ctx context.Context, db *sql.Conn, key string) (protocol.Output, []protocol.Event, error) {
	templates := protocol.TeamTemplates()
	idx := slices.IndexFunc(templates, func(t protocol.TeamTemplate) bool { return t.Key == key })
	if idx < 0 {
		return protocol.Output{}, nil, invalid("unknown Squad template")
	}
	teams, err := ReadTeams(ctx, db)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	for _, t := range teams {
		if t.Key == key {
			return protocol.Output{Kind: "team", Data: t}, nil, nil
		}
	}
	roles, err := ReadRoles(ctx, db)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	ids := make(map[string]protocol.RoleID, len(roles))
	for _, r := range roles {
		ids[r.Key] = r.ID
	}
	t := templates[idx]
	var members []protocol.RoleID
	var events []protocol.Event
	for _, r := range t.Roles {
		id, found := ids[r.Key]
		if !found {
			r.ID = protocol.NewRoleID()
			saved, err := putRole(ctx, db, r, 0)
			if err != nil {
				return protocol.Output{}, nil, err
			}
			id = saved.ID
			events = append(events, protocol.Event{Kind: "role_changed", Data: saved})
		}
		members = append(members, id)
	}
	saved, err := putTeam(ctx, db, t.Profile(members), 0)
	if err != nil {
		return protocol.Output{}, nil, err
	}
	return protocol.Output{Kind: "team", Data: saved}, append(events, protocol.Event{Kind: "team_changed", Data: saved}), nil
}

// EnsureDefaultRoster seeds a single starter Bot once on a brand-new profile.
// Existing profiles or profiles where the user later deleted the starter Bot
// are left untouched.
func EnsureDefaultRoster(ctx context.Context, db *sql.Conn) error {
	return EnsureDefaultRosterForLocale(ctx, db, "")
}

// EnsureDefaultRosterForLocale seeds the starter Bot in the requested UI locale
// on a brand-new profile, and keeps an unmodified built-in starter Bot aligned
// with the current app locale on subsequent launches without touching
// user-edited or deleted Bots.
func EnsureDefaultRosterForLocale(ctx context.Context, db *sql.Conn, locale string) error {
	settings, err := ReadTeamSettings(ctx, db)
	if err != nil {
		return err
	}
	if settings.DefaultRosterSeeded {
		if strings.TrimSpace(locale) == "" {
			return nil
		}
		roles, err := ReadRoles(ctx, db)
		if err != nil {
			return err
		}
		target := protocol.DefaultBotTemplateForLocale(locale)
		for _, role := range roles {
			if !protocol.IsUnmodifiedDefaultBot(role) {
				continue
			}
			if role.Name == target.Name && role.Description == target.Description && role.Instructions == target.Instructions {
				continue
			}
			updated := role
			updated.Name = target.Name
			updated.Description = target.Description
			updated.Instructions = target.Instructions
			if _, err := putRole(ctx, db, updated, role.Revision); err != nil {
				return err
			}
		}
		return nil
	}
	roles, err := ReadRoles(ctx, db)
	if err != nil {
		return err
	}
	teams, err := ReadTeams(ctx, db)
	if err != nil {
		return err
	}
	if len(roles) == 0 && len(teams) == 0 {
		r := protocol.DefaultBotTemplateForLocale(locale)
		r.ID = protocol.NewRoleID()
		if _, err := putRole(ctx, db, r, 0); err != nil {
			return err
		}
	}
	settings.DefaultRosterSeeded = true
	body, err := encode(settings)
	if err != nil {
		return err
	}
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return err
	}
	if user.Local {
		_, err = db.ExecContext(ctx, "INSERT INTO team_settings(singleton,body) VALUES(1,?1) ON CONFLICT(singleton) DO UPDATE SET body=excluded.body", body)
	} else {
		_, err = db.ExecContext(ctx, "INSERT INTO user_team_settings(user,body) VALUES(?1,?2) ON CONFLICT(user) DO UPDATE SET body=excluded.body", user.ID.String(), body)
	}
	return err
}
