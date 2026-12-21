package desktop

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestRoleSkillAcknowledgementOwnsOnlyItsDraft(t *testing.T) {
	m := pageFor(settings.New().Model)
	base := viewmodel.Role{ID: "reviewer", Revision: 3, Name: "Review", Key: "review"}
	m.Roles = []viewmodel.Role{base}
	if !m.openRosterEditor("bot", base.ID) {
		t.Fatal("could not open role")
	}
	ack := base
	ack.Revision++
	ack.BotSkills = []viewmodel.RoleSkillSummary{{ID: "lint", Enabled: true}}
	old := m.skillResult(nil)
	m.roleEdit.open = false
	if !m.openRosterEditor("bot", base.ID) {
		t.Fatal("could not reopen role")
	}
	old(kit.Done, ack)
	if m.roleEdit.role.Revision != base.Revision {
		t.Fatal("a late response advanced a reopened editor")
	}
	for _, result := range []struct {
		outcome kit.Outcome
		role    viewmodel.Role
	}{
		{kit.Conflict, ack}, {kit.Uncertain, ack},
		{kit.Done, viewmodel.Role{ID: "other", Revision: 4}},
		{kit.Done, viewmodel.Role{ID: base.ID, Revision: 5}},
	} {
		m.skillResult(nil)(result.outcome, result.role)
		if m.roleEdit.role.Revision != base.Revision {
			t.Fatal("advanced without confirming the next revision for this role")
		}
	}
	confirmed := m.skillResult(nil)
	m.roleEdit.role.Name = "Edited"
	m.roleEdit.role.Instructions = "Draft instructions"
	m.Roles[0].Revision = 5 // A later external write is already projected.
	confirmed(kit.Done, ack)
	var sent viewmodel.Role
	m.Live = true
	m.TeamActions = &settings.TeamActions{SaveRole: func(draft viewmodel.Role, done func(kit.Outcome)) { sent = draft }}
	m.submitRole(nil)
	if sent.Revision != 4 || sent.Name != "Edited" || sent.Instructions != "Draft instructions" || len(sent.BotSkills) != 1 {
		t.Fatalf("wrong save base or draft after skill write: %+v", sent)
	}
}
