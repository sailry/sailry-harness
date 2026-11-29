package store

import (
	"context"
	"database/sql"
	"slices"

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
