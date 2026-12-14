//go:build sailry_no_skills

package node

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSkillsDisabledNode(t *testing.T) {
	n, err := Start(t.Context(), filepath.Join(t.TempDir(), "profile"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = n.Stop(context.Background()) })
	for _, kind := range []string{"search_skill_catalog", "read_skill_document", "discover_skills", "install_skill", "discover_local_skills", "install_registry_skill", "install_skill_upload", "read_role_skills", "install_role_skill", "put_role_skill", "remove_role_skill", "set_role_skill_enabled"} {
		if !skillCommand(kind) || pluginCommand(kind) || store.SupportsTeamRead(kind) || store.SupportsTeamCommand(kind) {
			t.Errorf("unexpected command classification for %q", kind)
		}
	}
	if !pluginCommand("install_plugin") || !store.SupportsTeamCommand("put_role") {
		t.Fatal("regular plugin or role commands are missing")
	}
	checkDisabled := func(err error) {
		t.Helper()
		var fault *protocol.Fault
		if !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeNotConfigured {
			t.Fatalf("expected skills to be unavailable, got %v", err)
		}
	}
	request := protocol.NewRequest(n.ID(), protocol.Command{Kind: "read_role_skills", Data: &protocol.ReadRoleSkills{Role: protocol.RoleID{1}}})
	_, err = n.Dispatch(t.Context(), n.ID(), request)
	checkDisabled(err)
	_, _, _, err = plugins.NewManager(t.TempDir()).SnapshotSkills(t.Context(), "missing", "")
	checkDisabled(err)
	if got := n.marketSourceRegistry().List(protocol.MarketKindSkills); len(got) != 0 {
		t.Fatalf("unexpected skill sources: %v", got)
	}
	tools, err := n.agentTools(&store.AgentInvocation{Caller: n.ID()})
	if err != nil {
		t.Fatal(err)
	}
	present := map[string]bool{}
	for _, tool := range tools {
		name := tool.Definition.Name
		present[name] = true
		if strings.Contains(name, "skill") || strings.Contains(tool.Definition.Description, "skill") || strings.Contains(string(tool.SchemaJSON), `"skills"`) {
			t.Errorf("unexpected skill reference in %s", name)
		}
		if name == "manage_plugins" && !tool.Approval {
			t.Fatal("plugin manager lost approval requirement")
		}
	}
	for _, name := range []string{"manage_plugins", "manage_mcp", "add_agent"} {
		if !present[name] {
			t.Errorf("missing tool %s", name)
		}
	}
}
