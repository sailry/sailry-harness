package node

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestAgentRoleStoresExactCapturedSkillKeys(t *testing.T) {
	if !plugins.SkillsEnabled {
		t.Skip("skills disabled")
	}
	t.Parallel()
	const key = "skill-0123456789abcdef0123456789abcdef:animation"
	keys := map[string]string{"animation": key, key: key, "game-dev:inspect": "game-dev:inspect"}
	base := protocol.RoleProfile{ID: protocol.NewRoleID(), Key: "fixture", Name: "Fixture", Instructions: "Review", Skills: []string{"offline:inspect"}}
	var role protocol.RoleProfile
	if err := mergeAgentRole(base, map[string]json.RawMessage{"name": json.RawMessage(`"New name"`)}, keys, &role); err != nil || !slices.Equal(role.Skills, base.Skills) {
		t.Fatalf("unrelated edit changed stored skills: %v, %v", role.Skills, err)
	}
	change := func(list string) error {
		return mergeAgentRole(base, map[string]json.RawMessage{"skills": json.RawMessage(list)}, keys, &role)
	}
	if err := change(`["animation","game-dev:inspect"]`); err != nil || !slices.Equal(role.Skills, []string{key, "game-dev:inspect"}) {
		t.Fatalf("stored keys: %v, %v", role.Skills, err)
	}
	for _, invalid := range []string{`["inspect"]`, `["skill-00000000000000000000000000000000:animation"]`, `["animation","` + key + `"]`} {
		if err := change(invalid); err == nil {
			t.Errorf("accepted %s", invalid)
		}
	}
	if err := change("[]"); err != nil || len(role.Skills) != 0 {
		t.Fatalf("clear skills: %v, %v", role.Skills, err)
	}
}

func TestAgentToolsOmitSessionApplyOnFixedRosterSessions(t *testing.T) {
	t.Parallel()

	n := &Node{}
	projID := protocol.NewProjectID()
	hasTool := func(tools []string, want string) bool {
		for _, name := range tools {
			if name == want {
				return true
			}
		}
		return false
	}
	toolNames := func(t *testing.T, assoc *protocol.ConversationAssociation) []string {
		t.Helper()
		inv := &store.AgentInvocation{
			Worktree: protocol.Worktree{Project: &projID},
			Session: protocol.Session{
				ID:          protocol.NewSessionID(),
				Association: assoc,
			},
		}
		tools, err := n.agentTools(inv)
		if err != nil {
			t.Fatalf("agentTools: %v", err)
		}
		names := make([]string, len(tools))
		for i, tool := range tools {
			names[i] = tool.Definition.Name
		}
		return names
	}

	// Ordinary project session keeps apply_agents and apply_team.
	plain := toolNames(t, nil)
	if !hasTool(plain, "apply_agents") || !hasTool(plain, "apply_team") {
		t.Fatalf("ordinary project session missing apply tools: %v", plain)
	}

	// Fixed-roster sessions (directory discussions and named group chats) must NOT offer apply_agents/apply_team.
	for _, tc := range []struct {
		name  string
		assoc *protocol.ConversationAssociation
	}{
		{"named_group_chat", &protocol.ConversationAssociation{Kind: protocol.NamedGroupChatAssociationKind, ID: "grp-1"}},
		{"directory_role", &protocol.ConversationAssociation{Kind: "directory", Directory: store.DirectoryRole, ID: protocol.NewRoleID().String()}},
		{"directory_team", &protocol.ConversationAssociation{Kind: "directory", Directory: store.DirectoryTeam, ID: protocol.NewTeamID().String()}},
	} {
		names := toolNames(t, tc.assoc)
		if hasTool(names, "apply_agents") || hasTool(names, "apply_team") {
			t.Fatalf("%s must omit apply_agents/apply_team, got %v", tc.name, names)
		}
	}
}
