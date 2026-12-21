package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
	teamsdesktop "github.com/sailry/sailry-harness/modules/teams/desktop"
)

func TestTeamSkillWritesFollowAcknowledgedRole(t *testing.T) {
	local, source, snapshot := settingsPageFixture(t, protocol.NodeID{1}, true)
	base := protocol.DefaultRoleProfile()
	base.ID, base.Revision, base.Name, base.Key = protocol.RoleID{3}, 3, "Reviewer", "reviewer"
	snapshot.Roles = []protocol.RoleProfile{base}
	publishSettingsPageSnapshot(t, local, source, snapshot)
	// Never publish the writes as roster events. The next edit must use the
	// response even while the client snapshot is still at revision 3.
	stored := base
	source.mu.Lock()
	previous := source.handle
	source.handle = func(req protocol.Request) (link.Response, bool) {
		var rev uint64
		switch req.Command.Kind {
		case "set_role_skill_enabled":
			input, _ := detail[protocol.SetRoleSkillEnabled](req.Command.Data)
			rev = input.ExpectedRevision
		case "remove_role_skill":
			input, _ := detail[protocol.RemoveRoleSkill](req.Command.Data)
			rev = input.ExpectedRevision
		case "install_role_skill":
			input, _ := detail[protocol.InstallRoleSkill](req.Command.Data)
			rev = input.ExpectedRevision
			if input.Role != base.ID || (rev == 3 && input.GlobalSkillID != "global") || (rev == 4 && (input.GlobalSkillID != "bundled:lint" || input.SkillName != "lint")) {
				return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid skill source"}}, true
			}
		case "put_role":
			input, _ := detail[protocol.CommandPutRolePayload](req.Command.Data)
			rev = input.ExpectedRevision
			if rev == stored.Revision {
				stored = input.Role
			}
		default:
			return previous(req)
		}
		if rev != stored.Revision {
			return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict, Message: "changed role"}}, true
		}
		stored.Revision++
		return link.Response{Output: protocol.Output{Kind: "role", Data: stored}}, true
	}
	source.mu.Unlock()
	assembly := shell.Assemble(teamsdesktop.Register)
	assembly.EnableProjects = true
	r, settle := mountSettingsPageFixture(t, local, assembly)
	h := &windowViewHost{runtime: r}
	if !h.openRosterEditor(local.Target(), "bot", base.ID.String()) {
		t.Fatal("open bot")
	}
	settle()
	actions := r.App.Settings.Floating.Model.TeamActions
	draft := roleView(base)
	draft.Name = "Local draft"
	advance := func(outcome kit.Outcome, role viewmodel.Role) {
		if outcome != kit.Done || role.ID != draft.ID || role.Revision != draft.Revision+1 {
			t.Fatalf("unexpected acknowledgement: %v %+v", outcome, role)
		}
		draft.Revision = role.Revision
	}
	actions.InstallRoleSkillFromGlobal(draft, "global", advance)
	settle()
	pkg := "bundled"
	r.packages.skillCatalog["market"] = protocol.PluginSkillcatalogEntry{Name: "lint", Package: &pkg, Bundled: true}
	actions.InstallRoleSkillFromMarket(draft, "market", advance)
	settle()
	actions.ToggleRoleSkill(draft, "lint", true, advance)
	var rejected int
	actions.ToggleRoleSkill(draft, "lint", true, func(outcome kit.Outcome, role viewmodel.Role) {
		if outcome == kit.Failed && role.Revision == 0 {
			rejected++
		}
	})
	settle()
	if rejected != 1 || draft.Revision != 6 || len(r.packages.working) != 0 {
		t.Fatalf("duplicate or package work left pending: rejected=%d revision=%d work=%v", rejected, draft.Revision, r.packages.working)
	}
	actions.RemoveRoleSkill(draft, "lint", advance)
	settle()
	if draft.Revision != 7 {
		t.Fatalf("skill acknowledgements left revision %d", draft.Revision)
	}
	var saved bool
	actions.SaveRole(draft, func(outcome kit.Outcome) { saved = outcome == kit.Done })
	settle()
	if !saved || stored.Name != draft.Name || stored.Revision != 8 {
		t.Fatalf("save lost the acknowledged base: %+v", stored)
	}
	// The stale editor cannot follow another writer simply because its newer
	// revision has been published to the roster.
	snapshot.Cursor = local.Snapshot().Cursor
	snapshot.Roles = []protocol.RoleProfile{stored}
	publishSettingsPageSnapshot(t, local, source, snapshot)
	settle()
	var conflict bool
	actions.ToggleRoleSkill(draft, "lint", false, func(outcome kit.Outcome, role viewmodel.Role) {
		conflict = outcome == kit.Conflict && role.Revision == 0
	})
	settle()
	if !conflict || stored.Revision != 8 {
		t.Fatal("an intervening write was silently accepted as the editor base")
	}
}
