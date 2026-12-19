package statisticsdesktop

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	breakdownVisible   = 6
	breakdownNameWidth = 200
	breakdownNameRoom  = breakdownNameWidth - 20
)

type scopedUsageGroup struct {
	Node  string
	Group protocol.UsageGroup
}

type usageCatalogNames struct {
	providers map[string]string
	projects  map[string]string
	hosts     map[string]string
}

type breakdownItem struct {
	breakdownIdentity
	responses    uint64
	reported     uint64
	tokens       *protocol.ConversationUsage
	hasTotal     bool
	total        uint64
	hasHit       bool
	missingCache bool
	hit          float64
	priced       uint64
	usdMicros    uint64
	costShare    float64
	hasCostShare bool
}

func estimateTextWidth(text string) int {
	total := 0
	for _, r := range text {
		if r > 0x2e7f {
			total += 15
		} else {
			total += 8
		}
	}
	return total
}

// breakdownAnnotated reports whether every row's name and note fit untruncated
// in the name column: notes show for all rows or none.
func breakdownAnnotated(rows []breakdownItem) bool {
	for _, r := range rows {
		if r.note != "" && estimateTextWidth(r.name)+6+estimateTextWidth(r.note) > breakdownNameRoom {
			return false
		}
	}
	return true
}

func extractModelKey(data any) (protocol.UsageKeyModelPayload, bool) {
	switch v := data.(type) {
	case protocol.UsageKeyModelPayload:
		return v, true
	case *protocol.UsageKeyModelPayload:
		if v != nil {
			return *v, true
		}
	}
	return protocol.UsageKeyModelPayload{}, false
}

func extractProjectID(data any) (protocol.ProjectID, bool) {
	switch v := data.(type) {
	case protocol.ProjectID:
		return v, true
	case *protocol.ProjectID:
		if v != nil {
			return *v, true
		}
	}
	return protocol.ProjectID{}, false
}

func extractProviderID(data any) (protocol.ProviderID, bool) {
	switch v := data.(type) {
	case protocol.ProviderID:
		return v, true
	case *protocol.ProviderID:
		if v != nil {
			return *v, true
		}
	}
	return protocol.ProviderID{}, false
}

func shortPrefix(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func lookupProviderName(group protocol.UsageGroup, prefix, provID string, names usageCatalogNames) string {
	if group.Name != nil && *group.Name != "" {
		return *group.Name
	}
	if prefix != "" {
		if v, ok := names.providers[prefix+provID]; ok && v != "" {
			return v
		}
	}
	if v, ok := names.providers[provID]; ok && v != "" {
		return v
	}
	return shortPrefix(provID)
}

func lookupProjectName(group protocol.UsageGroup, prefix, projID string, names usageCatalogNames) string {
	if group.Name != nil && *group.Name != "" {
		return *group.Name
	}
	if prefix != "" {
		if v, ok := names.projects[prefix+projID]; ok && v != "" {
			return v
		}
	}
	if v, ok := names.projects[projID]; ok && v != "" {
		return v
	}
	return shortPrefix(projID)
}

type breakdownIdentity struct {
	id       string
	name     string
	note     string
	node     string
	filterID string
}

// filterValue keeps the table's synthetic row keys out of the query. Only
// providers and projects use node-qualified UUIDs; models use the raw name.
func (id breakdownIdentity) filterValue(st *usagePageState, mode string) string {
	if strings.TrimSpace(id.filterID) == "" {
		return ""
	}
	if mode == "model" {
		return id.filterID
	}
	node := id.node
	if node == "" {
		node = st.node
	}
	if _, ok := parseNodeHex(node); !ok || (mode == "provider" && st.project != "" && node != st.node) {
		return ""
	}
	return makeResourceID(node, id.filterID)
}

func groupIdentity(sg scopedUsageGroup, mode string, names usageCatalogNames, t translateFunc) (breakdownIdentity, bool) {
	g := sg.Group
	prefix := ""
	host := ""
	if sg.Node != "" {
		prefix = sg.Node + ":"
		host = names.hosts[sg.Node]
	}
	switch g.Key.Kind {
	case "model":
		payload, ok := extractModelKey(g.Key.Data)
		if !ok {
			return breakdownIdentity{}, false
		}
		provID := payload.Provider.String()
		provName := lookupProviderName(g, prefix, provID, names)
		switch mode {
		case "model":
			var noteParts []string
			if provName != "" {
				noteParts = append(noteParts, provName)
			}
			if host != "" {
				noteParts = append(noteParts, host)
			}
			return breakdownIdentity{
				id:       prefix + provID + ":" + payload.Model,
				name:     payload.Model,
				note:     strings.Join(noteParts, ", "),
				node:     sg.Node,
				filterID: payload.Model,
			}, true
		case "provider":
			ident := breakdownIdentity{
				id:   prefix + provID,
				name: provName,
				note: host,
				node: sg.Node,
			}
			if payload.Provider != (protocol.ProviderID{}) {
				ident.filterID = provID
			}
			return ident, true
		default:
			return breakdownIdentity{}, false
		}
	case "session":
		if mode != "project" {
			return breakdownIdentity{}, false
		}
		// Conversations without a project, connection, or assistant merge into one Unassigned row.
		return breakdownIdentity{
			id:   "session",
			name: t("usage_unassigned"),
		}, true
	case "project":
		if mode != "project" {
			return breakdownIdentity{}, false
		}
		projID, ok := extractProjectID(g.Key.Data)
		if !ok {
			return breakdownIdentity{}, false
		}
		idStr := projID.String()
		ident := breakdownIdentity{
			id:   prefix + "project:" + idStr,
			name: lookupProjectName(g, prefix, idStr, names),
			note: host,
			node: sg.Node,
		}
		if projID != (protocol.ProjectID{}) {
			ident.filterID = idStr
		}
		return ident, true
	case "connection", "assistant":
		if mode != "project" {
			return breakdownIdentity{}, false
		}
		raw, _ := json.Marshal(g.Key.Data)
		name := t("usage_unassigned")
		if g.Name != nil && *g.Name != "" {
			name = *g.Name
		}
		return breakdownIdentity{
			id:   prefix + g.Key.Kind + ":" + string(raw),
			name: name,
			note: host,
		}, true
	default:
		return breakdownIdentity{}, false
	}
}

func buildBreakdown(groups []scopedUsageGroup, mode string, names usageCatalogNames, t translateFunc) []breakdownItem {
	byID := map[string]*breakdownItem{}
	var totalCost uint64
	for _, sg := range groups {
		ident, ok := groupIdentity(sg, mode, names, t)
		if !ok {
			continue
		}
		row := byID[ident.id]
		if row == nil {
			row = &breakdownItem{breakdownIdentity: ident}
			byID[ident.id] = row
		}
		cov := tokenCoverage(sg.Group.Metrics)
		if cov.responses > 0 && !cacheComplete(sg.Group.Metrics) {
			row.missingCache = true
		}
		row.responses += cov.responses
		row.reported += cov.reported
		if cov.reported > 0 {
			if row.tokens == nil {
				row.tokens = &protocol.ConversationUsage{}
			}
			row.tokens.Input += cov.tokens.Input
			row.tokens.Output += cov.tokens.Output
			row.tokens.CachedInput += cov.tokens.CachedInput
			row.tokens.Reasoning += cov.tokens.Reasoning
		}
		if cost := sg.Group.Metrics.Cost; cost != nil && cost.Responses > 0 && cost.Responses <= cov.responses {
			row.priced += cost.Responses
			row.usdMicros += cost.UsdMicros
			totalCost += cost.UsdMicros
		}
	}

	list := make([]breakdownItem, 0, len(byID))
	for _, row := range byID {
		if p, ok := tokenParts(row.tokens); ok {
			row.hasTotal = true
			row.total = p[0] + p[1] + p[2]
			if !row.missingCache && row.responses > 0 {
				row.hit, row.hasHit = conversation.CacheHitRate(&row.tokens.Input, &row.tokens.CachedInput)
			}
		}
		if row.priced > 0 {
			row.costShare, row.hasCostShare = ratioPercent(row.usdMicros, totalCost)
		}
		list = append(list, *row)
	}
	slices.SortFunc(list, func(a, b breakdownItem) int {
		if a.hasTotal != b.hasTotal {
			if a.hasTotal {
				return -1
			}
			return 1
		}
		if a.hasTotal && a.total != b.total {
			return cmp.Compare(b.total, a.total)
		}
		if c := cmp.Compare(a.name, b.name); c != 0 {
			return c
		}
		return cmp.Compare(a.id, b.id)
	})
	return list
}
