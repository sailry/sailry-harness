package kit

import (
	"slices"
	"strings"
)

// pickerItem represents a selectable result or a group of channels.
// A group's first visible entry owns the heading when grouped by brand.
type pickerItem struct {
	key, heading string
	inset        float32
	filtered     bool
	group        canonicalModelGroup
	role         *RoleOption
	team         *TeamOption
}

type modelResults struct {
	shown []ModelOption
	items []pickerItem
}

func pickerResults(o ModelPickerPanelProps, eligible []ModelOption, brands []brandTab, brand, query string) modelResults {
	var results modelResults
	switch brand {
	case ModelRailRoles:
		for i := range o.Roles {
			role := &o.Roles[i]
			if query == "" || strings.Contains(strings.ToLower(role.Name+" "+role.Summary), query) {
				results.items = append(results.items, pickerItem{key: "role-" + role.ID, role: role})
			}
		}
		return results
	case ModelRailTeams:
		for i := range o.Teams {
			team := &o.Teams[i]
			if query == "" || strings.Contains(strings.ToLower(team.Name+" "+team.Summary), query) {
				results.items = append(results.items, pickerItem{key: "team-" + team.ID, team: team})
			}
		}
		return results
	}
	if o.None != "" && query == "" {
		results.items = append(results.items, pickerItem{key: "none"})
	}
	for _, m := range eligible {
		if brand != "" && m.Brand != brand {
			continue
		}
		if query != "" {
			haystack := strings.ToLower(optionDisplayName(m) + " " + optionShortID(m) + " " + m.Name + " " + m.Provider + " " + m.ProviderTag)
			if !strings.Contains(haystack, query) {
				continue
			}
		}
		results.shown = append(results.shown, m)
	}
	groups := groupModelsByCanonical(results.shown)
	brandLabels := map[string]string{}
	brandRank := map[string]int{}
	for i, bt := range brands {
		brandLabels[bt.ID] = bt.Label
		brandRank[bt.ID] = i
	}
	groupedByBrand := brand == "" && len(brands) > 1
	slices.SortStableFunc(groups, func(a, b canonicalModelGroup) int {
		if groupedByBrand {
			ra, oka := brandRank[a.Brand]
			if !oka {
				ra = len(brands)
			}
			rb, okb := brandRank[b.Brand]
			if !okb {
				rb = len(brands)
			}
			if ra != rb {
				return ra - rb
			}
		}
		if a.Priority != b.Priority {
			return b.Priority - a.Priority
		}
		// Newer release dates first; undated models follow dated ones.
		if a.ReleaseDate != b.ReleaseDate {
			if a.ReleaseDate == "" {
				return 1
			}
			if b.ReleaseDate == "" {
				return -1
			}
			if a.ReleaseDate > b.ReleaseDate {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})

	for i, g := range groups {
		item := pickerItem{key: "group-" + g.Key, group: g}
		if len(g.Entries) == 1 {
			item.key = "model-" + g.Entries[0].ID
		} else {
			item.filtered = query != ""
		}
		if groupedByBrand && (i == 0 || groups[i-1].Brand != g.Brand) {
			item.heading = brandLabels[g.Brand]
			item.inset = 4
			if len(results.items) > 0 {
				item.inset = 8
			}
		}
		results.items = append(results.items, item)
	}
	return results
}
