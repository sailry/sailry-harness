package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSpawnGuidancePreservesSelectedTeamInstructions(t *testing.T) {
	t.Parallel()
	f, x := delegationFixture(t)
	x.inv.Turn.Config.Mode = protocol.WorkModeFlagship
	x.inv.Turn.Roles.Team = &protocol.TeamReference{}
	x.inv.Turn.Roles.Instructions = ""
	x.inv.Turn.Roles.Profiles = nil
	const teamPermission = "team instructions allow delegation without a role"
	const rolelessFallback = "only if no team is selected or the selected team's instructions allow delegation without a role"
	for _, test := range []struct {
		name, description string
		profiles          []protocol.RoleProfile
	}{
		{name: "no available roles", description: teamPermission},
		{name: "fitting role", description: rolelessFallback, profiles: []protocol.RoleProfile{{Key: "reviewer", Name: "Reviewer"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			x.inv.Turn.Roles.Profiles = test.profiles
			if err := f.r.captureTools(x); err != nil {
				t.Fatal(err)
			}
			spawn := findTool(x.tools, "spawn_agent")
			if spawn == nil || !strings.Contains(spawn.Definition.Description, test.description) {
				t.Fatal("spawn description did not preserve the selected team's permission")
			}
			if strings.Count(spawn.Definition.Description, spawnBrief) != 1 || !strings.Contains(spawnBrief, "acceptance criteria") {
				t.Fatal("expected one assignment brief with acceptance criteria")
			}
			if roster := f.r.delegationRoster(x, store.AgentState{}); !strings.Contains(roster, teamPermission) {
				t.Fatalf("roster did not preserve the selected team's permission: %s", roster)
			}
			var schema struct {
				Properties map[string]struct {
					Description string `json:"description"`
				} `json:"properties"`
			}
			if err := json.Unmarshal(spawn.SchemaJSON, &schema); err != nil {
				t.Fatal(err)
			}
			if got := schema.Properties["role"].Description; !strings.Contains(got, rolelessFallback) {
				t.Fatalf("role schema did not preserve the selected team's permission: %s", got)
			}
		})
	}
}

func TestDelegationGuidanceAndDeferredDiscovery(t *testing.T) {
	t.Parallel()
	f, x := delegationFixture(t)
	x.inv.Turn.Config.Mode = protocol.WorkModeFlagship
	x.contextLimit = smallToolSurfaceContextLimit
	if err := f.r.captureTools(x); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, query, restriction string
	}{
		{"spawn_agent", "delegate", "only when authorized"},
		{"guide_agent", "guidance", "Cannot restart queued or stopping children"},
		{"wait_agent", "response_truncated", "or poll pending receipts or running background children"},
		{"stop_agent", "cancel", "Do not stop user-requested work without a reason"},
		{"list_subagents", "stop_reason", "without an explicit request"},
	} {
		selected := builtinMatches(x.tools, "select:"+test.name, 1)
		if len(selected) != 1 || !strings.Contains(selected[0].Definition.Description, test.restriction) {
			t.Errorf("missing deferred tool or restriction: %s", test.name)
		}
		if findTool(builtinMatches(x.tools, test.query, 8), test.name) == nil {
			t.Errorf("%q did not find %s", test.query, test.name)
		}
	}
}

func TestFlagshipTeamRosterEncouragesImmediateDelegation(t *testing.T) {
	t.Parallel()
	f, x := delegationFixture(t)
	x.inv.Turn.Config.Mode = protocol.WorkModeFlagship
	x.inv.Turn.Roles.Team = &protocol.TeamReference{}
	x.inv.Turn.Roles.Profiles = []protocol.RoleProfile{{Key: "reviewer", Name: "Reviewer", Description: "Reviews changes"}}
	if err := f.r.captureTools(x); err != nil {
		t.Fatal(err)
	}
	roster := f.r.delegationRoster(x, store.AgentState{})
	if !strings.Contains(roster, "Flagship collaboration with an active team is enabled") || !strings.Contains(roster, "dispatch substantive work to the fitting role(s) above right away with spawn_agent") {
		t.Fatalf("expected direct Flagship+Team delegation trigger in roster, got: %s", roster)
	}
}
