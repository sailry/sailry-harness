package botdesktop

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

func catalogFixture(t testing.TB) (*controller, *protocol.Snapshot) {
	t.Helper()
	snap := &protocol.Snapshot{Node: protocol.NodeID{1}}
	for i := range 32 {
		r := protocol.RoleProfile{ID: protocol.RoleID{byte(i + 1)}, Name: fmt.Sprintf("Bot %02d", i), Skills: []string{"docs"}, Model: &protocol.RoleModel{Model: "provider/model"}}
		snap.Roles = append(snap.Roles, r)
		for j := range 6 {
			at := int64(i*10 + j)
			snap.Sessions = append(snap.Sessions, protocol.Session{
				ID: protocol.SessionID{byte(i + 1), byte(j + 1)}, CreationOrder: uint64(at + 1), Archived: j == 0,
				Association: &protocol.ConversationAssociation{Namespace: bot.DefaultAssociationNamespace, Kind: bot.BotDeskAssociation, ID: r.ID.String()},
				Roles:       protocol.RoleSnapshot{Profiles: []protocol.RoleProfile{r}},
				Activity:    protocol.ActivitySummary{Title: "Chat", Run: &protocol.ConversationRun{StartedMs: &at}},
			})
		}
	}
	for i := range 8 {
		team := protocol.TeamProfile{ID: protocol.TeamID{byte(i + 1)}, Name: fmt.Sprintf("Team %d", i)}
		for _, r := range snap.Roles[i*4:][:4] {
			team.Members = append(team.Members, r.ID)
		}
		snap.Teams = append(snap.Teams, team)
	}
	for i := range 256 {
		snap.Sessions = append(snap.Sessions, protocol.Session{ID: protocol.SessionID{99, byte(i)}, Project: &protocol.ProjectID{1}})
	}
	p := newController(t.Context(), viewapi.Services{
		Node:     snap.Node,
		Snapshot: func(protocol.NodeID) (*protocol.Snapshot, bool) { return snap, true },
		Unread:   func(string) int { return 0 },
	}, nil, defaultConfig(), nil)
	t.Cleanup(p.close)
	return p, snap
}

// Keep the shallow session comparison exhaustive when protocol structs grow.
func TestCatalogSessionFields(t *testing.T) {
	for _, tc := range []struct {
		typ    reflect.Type
		fields int
	}{
		{reflect.TypeFor[protocol.Session](), 14},
		{reflect.TypeFor[protocol.SessionConfig](), 11},
		{reflect.TypeFor[protocol.RoleSnapshot](), 10},
	} {
		if tc.typ.NumField() != tc.fields {
			t.Errorf("review sameSession for %s: got %d fields, expected %d", tc.typ, tc.typ.NumField(), tc.fields)
		}
	}
}

func TestCatalogSyncMatchesColdProjection(t *testing.T) {
	p, snap := catalogFixture(t)
	p.sync()
	available := true
	unread := 0
	p.services.Snapshot = func(protocol.NodeID) (*protocol.Snapshot, bool) {
		if !available {
			return nil, false
		}
		return snap, true
	}
	p.services.Unread = func(string) int { return unread }
	key := "role:" + snap.Roles[0].ID.String()
	other := "role:" + snap.Roles[1].ID.String()
	team := &snap.Teams[0]
	first, second := team.Members[0], team.Members[1]
	modelName := "Provider name"
	enabled := true
	check := func(name string) {
		t.Helper()
		p.sync()
		cold := newController(t.Context(), p.services, nil, defaultConfig(), nil)
		defer cold.close()
		cold.selectedKey, cold.selectedNode = p.selectedKey, p.selectedNode
		cold.stateNode = p.activeNode()
		cold.pinnedContacts = maps.Clone(p.pinnedContacts)
		cold.sync()
		for _, pair := range []struct {
			label     string
			got, want any
		}{
			{"contacts", p.contacts, cold.contacts}, {"by key", p.contactByKey, cold.contactByKey},
			{"sessions", p.sessions, cold.sessions}, {"roles", p.roleDetails, cold.roleDetails}, {"teams", p.teamDetails, cold.teamDetails},
			{"previews", p.previewWanted, cold.previewWanted}, {"memory", p.memoryRev, cold.memoryRev},
		} {
			if !reflect.DeepEqual(pair.got, pair.want) {
				t.Fatalf("%s: warm %s differs from cold projection", name, pair.label)
			}
		}
	}
	before, unchanged := p.contactByKey[key], p.contactByKey[other]
	check("unchanged")
	if &before.Sessions[0] != &p.contactByKey[key].Sessions[0] {
		t.Fatal("unchanged desk copied")
	}
	s := &snap.Sessions[5]
	s.Activity.Title = "Renamed"
	s.Config.Model = "new"
	check("rename and model without revision")
	if before.Sessions[0].Activity.Title != "Chat" || &unchanged.Sessions[0] != &p.contactByKey[other].Sessions[0] {
		t.Fatal("mutated published session or copied unrelated desk")
	}
	unread = 1
	check("external unread")
	if !p.contactByKey[key].Unread {
		t.Fatal("external unread ignored")
	}
	unread = 0
	s.Activity.Attention.Unread = true
	*snap.Sessions[1].Activity.Run.StartedMs = 5000
	snap.Sessions[1].Activity.Run.Status = protocol.ConversationStatusQueued
	check("in-place activity")
	if got := p.contactByKey[key]; got.Sessions[0].ID != snap.Sessions[1].ID || got.SessionID != s.ID || !got.Replying || !got.Unread || p.contacts[0].Key != key {
		t.Fatal("activity ordering, current or badge mismatch")
	}
	snap.Sessions[1].Archived = true
	check("archived activity")
	if got := p.contactByKey[key]; got.LastActivity != 5000 || got.Replying || got.ArchivedSessions[0].ID != snap.Sessions[1].ID {
		t.Fatal("archived activity semantics changed")
	}
	s.Archived = true
	check("archive current")
	s.Archived = false
	s.CreationOrder = 1
	check("restore and reorder")
	s.Roles.Profiles[0].ID = second
	check("association mismatch")
	s.Association.ID = second.String()
	check("move desk")
	s.Association.Namespace = "elsewhere"
	check("namespace")
	s.Association.Namespace = bot.DefaultAssociationNamespace
	s.Roles = protocol.RoleSnapshot{Team: &protocol.TeamReference{ID: team.ID}}
	s.Association.Kind, s.Association.ID = bot.SquadDeskAssociation, team.ID.String()
	check("team session")
	if p.contactByKey["team:"+team.ID.String()].SessionID != s.ID {
		t.Fatal("team association ignored")
	}
	s.Association.ID = bot.DefaultGroupID
	s.Roles = protocol.RoleSnapshot{Execution: protocol.ConversationExecutionTeam}
	check("default group")
	if p.contactByKey[bot.DefaultGroupContactKey].SessionID != s.ID {
		t.Fatal("default group association ignored")
	}
	snap.Sessions = append(snap.Sessions, protocol.Session{ID: protocol.SessionID{88}, Association: snap.Sessions[2].Association, Roles: snap.Sessions[2].Roles})
	check("add")
	snap.Sessions[0], snap.Sessions[4] = snap.Sessions[4], snap.Sessions[0]
	snap.Sessions = slices.Delete(snap.Sessions, 2, 3)
	check("delete and reorder")
	priorID := snap.Sessions[2].ID
	snap.Sessions[2].ID = protocol.SessionID{87}
	check("same length ID replacement")
	if p.sessions[priorID] != nil || p.sessions[snap.Sessions[2].ID] != &snap.Sessions[2] {
		t.Fatal("stale session index after ID replacement")
	}
	snap.Sessions = slices.Clone(snap.Sessions)
	check("replaced session inventory")
	if p.sessions[snap.Sessions[2].ID] != &snap.Sessions[2] {
		t.Fatal("index retained previous inventory")
	}
	snap.Roles[0].BotSkills = []protocol.RoleSkillSummary{{ID: "test", Enabled: &enabled}}
	snap.Roles[0].Appearance = &protocol.ProjectsAppearance{Icon: "new icon"}
	team.MemberModels = map[protocol.RoleID]protocol.RoleModel{first: {Model: "override"}}
	team.Lead = &first
	team.Model = &protocol.RoleModel{Model: "provider/model"}
	snap.Providers = []protocol.ConversationProvider{{Models: []protocol.ConversationModel{{ID: "provider/model", DisplayName: &modelName}}}}
	check("role and team metadata")
	teamKey := "team:" + team.ID.String()
	if p.teamDetails[teamKey].MemberModels[first] != "override" {
		t.Fatal("missing member override")
	}
	modelName = "Changed display"
	enabled = false
	snap.Roles[0].Appearance.Icon = "other icon"
	snap.Roles[0].Name = "Other"
	snap.Roles[0].Skills[0] = "new skill"
	team.Members[0], team.Members[1] = team.Members[1], team.Members[0]
	team.Lead = &second
	delete(team.MemberModels, first)
	check("in-place member, lead, provider and skill changes")
	if got := p.contactByKey["team:"+team.ID.String()]; got.ModelName != modelName || got.Members[1].Icon != "other icon" || !slices.Equal(p.roleDetails[key].Skills, []string{"new skill"}) {
		t.Fatal("stale metadata")
	}
	if p.teamDetails[teamKey].MemberModels[first] != "provider/model" {
		t.Fatal("member model did not fall back to role")
	}
	snap.Roles[0].Model.Model = "other"
	check("role model edited in place")
	if p.teamDetails[teamKey].MemberModels[first] != "other" || p.teamDetails[bot.DefaultGroupContactKey].MemberModels[first] != "other" {
		t.Fatal("role model did not propagate to both groups")
	}
	team.Members = team.Members[:1]
	check("member removal")
	p.pinnedContacts[other] = 100
	snap.MemoryRevision++
	check("pin and memory")
	p.selectedNode = protocol.NodeID{2}
	check("switch node with shared identities")
	if p.contactByKey[other].Pinned || p.contactByKey[other].Node != p.selectedNode {
		t.Fatal("prior node leaked")
	}
	closed := 0
	p.conversations[convKey{node: p.selectedNode, key: key}] = viewapi.Conversation{Close: func() { closed++ }}
	snap.Roles = snap.Roles[1:]
	check("removed role")
	if closed != 1 {
		t.Fatal("removed conversation not closed")
	}
	snap.Teams = nil
	check("removed teams")
	available = false
	check("snapshot unavailable")
	available = true
	check("snapshot restored")
}

func TestCatalogReplacedSessionReferences(t *testing.T) {
	p, snap := catalogFixture(t)
	s := &snap.Sessions[5]
	s.Config.Features = map[string]string{"f": "yes"}
	p.sync()
	key := "role:" + snap.Roles[0].ID.String()
	old := p.contactByKey[key].Sessions[0]
	s.Config.Features = maps.Clone(s.Config.Features)
	s.Roles.Profiles = slices.Clone(s.Roles.Profiles)
	run := *s.Activity.Run
	s.Activity.Run = &run
	p.sync()
	old.Config.Features["f"] = "no"
	old.Roles.Profiles[0].Name = "stale"
	old.Activity.Run.Status = protocol.ConversationStatusQueued
	p.sync()
	if got := p.contactByKey[key].Sessions[0]; !reflect.DeepEqual(got, *s) {
		t.Fatal("equal replacement kept stale snapshot references")
	}
}

// Include preview selection and unread checks, but not RPC or snapshot production.
func BenchmarkCatalogSync(b *testing.B) {
	for _, name := range []string{"Unchanged", "OneSession", "Archive", "ProjectOnly", "MemberModel"} {
		b.Run(name, func(b *testing.B) {
			p, snap := catalogFixture(b)
			p.sync()
			b.ReportAllocs()
			for b.Loop() {
				switch name {
				case "OneSession":
					snap.Sessions[5].Revision++
				case "Archive":
					snap.Sessions[5].Archived = !snap.Sessions[5].Archived
				case "ProjectOnly":
					snap.Sessions[len(snap.Sessions)-1].Revision++
				case "MemberModel":
					model := snap.Roles[0].Model
					if model.Model == "other" {
						model.Model = "provider/model"
					} else {
						model.Model = "other"
					}
				}
				p.sync()
			}
			if len(p.contacts) != 41 || len(p.sessions) != len(snap.Sessions) {
				b.Fatal("incomplete catalog")
			}
		})
	}
}
