package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
	teamsdesktop "github.com/sailry/sailry-harness/modules/teams/desktop"
)

func TestRosterEditorValidatesTheTargetBeforeNavigating(t *testing.T) {
	local, _, _ := settingsPageFixture(t, protocol.NodeID{1}, true)
	remote, source, snapshot := settingsPageFixture(t, protocol.NodeID{2}, true)
	mutable := protocol.RoleID{3}
	managed := protocol.RoleID{4}
	squad := protocol.TeamID{5}
	snapshot.Roles = []protocol.RoleProfile{
		{ID: mutable, Revision: 1, Name: "Remote Bot"},
		{ID: managed, Revision: 1, Name: "Configured Bot", Source: &protocol.ConfigurationOrigin{}},
	}
	snapshot.Teams = []protocol.TeamProfile{{ID: squad, Revision: 1, Source: &protocol.ConfigurationOrigin{}}}
	source.mu.Lock()
	source.snapshot = snapshot
	source.mu.Unlock()
	if err := remote.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	r, settle := mountSettingsPageFixture(t, local, shell.Assemble(teamsdesktop.Register))
	r.bindings = map[string]*Runtime{remote.Target().String(): r.newBinding(remote)}
	h := &windowViewHost{runtime: r}
	app := r.App
	app.Navigate(shell.ConversationPage)
	app.Settings.Open(settings.General)
	app.Settings.ManagedNode = local.Target().String()
	for _, target := range []struct{ kind, id string }{
		{"bot", "deleted"}, {"bot", (protocol.RoleID{}).String()}, {"bot", managed.String()},
		{"squad", squad.String()}, {"memory", ""}, {"memory", mutable.String()}, {"templates", "unexpected"}, {"unknown", ""},
	} {
		if h.openRosterEditor(remote.Target(), target.kind, target.id) ||
			app.Page != shell.ConversationPage || app.Settings.Section != settings.General ||
			app.Settings.ManagedNode != local.Target().String() || app.Settings.TeamPageState != nil {
			t.Fatalf("rejected %s/%q changed the window destination or its editor", target.kind, target.id)
		}
	}
	if !h.openRosterEditor(remote.Target(), "bot", mutable.String()) || app.Page != shell.SettingsPage ||
		app.Settings.ManagedNode != remote.Target().String() || app.Settings.Section != settings.Teams {
		t.Fatal("the remote Bot editor did not open on its owning Node")
	}
	settle()
	target := r.bindings[remote.Target().String()].currentSettingsPage(settings.Teams)
	draft := app.Settings.TeamPageState
	if target == nil || draft == nil || h.openRosterEditor(local.Target(), "bot", mutable.String()) ||
		app.Settings.TeamPageState != draft || !target.target.Current() {
		t.Fatal("a missing Bot on another Node displaced the open editor")
	}
}
