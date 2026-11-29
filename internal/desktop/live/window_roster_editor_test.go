package live

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
	teamsdesktop "github.com/sailry/sailry-harness/modules/teams/desktop"
)

func TestRosterEditorValidatesTheTargetAndFloatsOverThePage(t *testing.T) {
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
	publishSettingsPageSnapshot(t, remote, source, snapshot)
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
			app.Settings.ManagedNode != local.Target().String() || app.Settings.TeamPageState != nil || app.Settings.Floating != nil {
			t.Fatalf("rejected %s/%q changed the window destination or its editor", target.kind, target.id)
		}
	}
	if !h.openRosterEditor(remote.Target(), "bot", mutable.String()) || app.Page != shell.ConversationPage ||
		app.Settings.ManagedNode != local.Target().String() || app.Settings.Section != settings.General {
		t.Fatal("opening the remote Bot changed the underlying page or selected Node")
	}
	settle()
	editor := app.Settings.Floating
	if editor == nil || !editor.Current() || editor.Node != remote.Target().String() || editor.Model.TeamPageState == nil ||
		app.Settings.TeamPageState != nil || r.settingsPage(settings.Teams) != nil {
		t.Fatal("the remote dialog did not acquire its own roster projection")
	}
	if h.openRosterEditor(local.Target(), "bot", mutable.String()) || app.Settings.Floating != editor || !editor.Current() {
		t.Fatal("a missing Bot on another Node displaced the open editor")
	}
	w := ui.NewTesterWith(app.View, 1120, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	w.SetLocale("en")
	w.Frame()
	w.Advance(time.Second)
	if name, ok := w.AccessByRole(ui.RoleTextField, "Name"); !ok || name.Value != "Remote Bot" {
		t.Fatalf("the shell did not display the selected Bot: %v, %q", ok, name.Value)
	}
	cancel, ok := w.AccessByRole(ui.RoleButton, "Cancel")
	if !ok {
		t.Fatal("the displayed editor has no Cancel button")
	}
	w.ClickAt(cancel.Bounds.X+cancel.Bounds.W/2, cancel.Bounds.Y+cancel.Bounds.H/2)
	w.Frame()
	w.Frame()
	if app.Settings.Floating != nil || editor.Context.Err() == nil || editor.Model.TeamActions != nil ||
		app.Page != shell.ConversationPage || app.Settings.ManagedNode != local.Target().String() {
		t.Fatal("Cancel left the editor bound or moved the underlying window")
	}
	if _, duplicate := w.AccessByRole(ui.RoleTextField, "Name"); duplicate {
		t.Fatal("the closed Bot editor is still visible")
	}

	app.Navigate(shell.SettingsPage)
	app.Settings.Open(settings.Teams)
	settle()
	localPage := r.currentSettingsPage(settings.Teams)
	if localPage == nil || len(app.Settings.Roles) != 1 || app.Settings.Roles[0].Name != "Settings fixture" {
		t.Fatal("the local Teams page is not bound")
	}
	if !h.openRosterEditor(local.Target(), "bot", "") || app.Settings.Floating != nil {
		t.Fatal("the visible Teams page did not reuse its own Bot editor")
	}
	w.Frame()
	w.Advance(time.Second)
	name, ok := w.AccessByRole(ui.RoleTextField, "Name")
	if !ok {
		t.Fatal("the local Bot editor is missing its name field")
	}
	w.ClickAt(name.Bounds.X+name.Bounds.W/2, name.Bounds.Y+name.Bounds.H/2)
	w.Type("Local draft")
	w.Frame()
	if !h.openRosterEditor(remote.Target(), "bot", mutable.String()) {
		t.Fatal("the remote Bot could not open over the local Teams page")
	}
	editor = app.Settings.Floating
	if !localPage.target.Current() || app.Settings.Roles[0].Name != "Settings fixture" ||
		editor.Model.Roles[0].Name != "Remote Bot" {
		t.Fatal("the floating editor displaced the local roster or used its data")
	}
	w.Frame()
	w.Advance(time.Second)
	var names []string
	for _, field := range w.AccessAll() {
		if field.Role == ui.RoleTextField && field.Name == "Name" {
			names = append(names, field.Value)
		}
	}
	if len(names) != 1 || names[0] != "Remote Bot" {
		t.Fatalf("the floating editor displayed Bot names %v", names)
	}
	app.Settings.CloseFloatingEditor()
	w.Frame()
	w.Advance(time.Second)
	if name, ok := w.AccessByRole(ui.RoleTextField, "Name"); !ok || name.Value != "Local draft" {
		t.Fatalf("dismissing the remote editor lost the local draft: %v, %q", ok, name.Value)
	}
	if !h.openRosterEditor(remote.Target(), "bot", mutable.String()) {
		t.Fatal("the remote Bot editor did not reopen")
	}
	editor = app.Settings.Floating
	save := editor.Model.TeamActions.SaveRole
	app.Settings.Open(settings.General)
	var outcome kit.Outcome
	save(viewmodel.Role{}, func(result kit.Outcome) { outcome = result })
	if editor.Current() || editor.Context.Err() == nil || app.Settings.Floating != nil || outcome != kit.Failed || source.count("put_role") != 0 {
		t.Fatal("leaving the settings section retained a writable editor")
	}
	if !h.openRosterEditor(remote.Target(), "squad", "") {
		t.Fatal("the new squad editor did not open")
	}
	editor = app.Settings.Floating
	app.Navigate(shell.ConversationPage)
	app.Navigate(shell.SettingsPage)
	if editor.Context.Err() == nil || app.Settings.Floating != nil {
		t.Fatal("switching away and back revived the old draft")
	}
	if !h.openRosterEditor(remote.Target(), "templates", "") || app.Page != shell.SettingsPage ||
		app.Settings.Section != settings.Teams || app.Settings.ManagedNode != remote.Target().String() || app.Settings.Floating != nil {
		t.Fatal("the template chooser did not open on its Node's Teams page")
	}
}

func TestFloatingRosterEditorReleasesTheAuthenticatedNode(t *testing.T) {
	local, localSource, _ := settingsPageFixture(t, protocol.NodeID{1}, true)
	remote, source, snapshot := settingsPageFixture(t, protocol.NodeID{2}, false)
	r, settle := mountSettingsPageFixture(t, local, shell.Assemble(teamsdesktop.Register))
	owner := r.newBinding(remote)
	r.bindings = map[string]*Runtime{remote.Target().String(): owner}
	h := &windowViewHost{runtime: r}
	app := r.App
	if !h.openRosterEditor(remote.Target(), "squad", "") {
		t.Fatal("the remote user could not open a new squad")
	}
	first := app.Settings.Floating
	save := first.Model.TeamActions.SaveTeam
	other := *snapshot.User
	other.ID = protocol.UserID{7}
	snapshot.User = &other
	publishSettingsPageSnapshot(t, remote, source, snapshot)
	if first.Current() {
		t.Fatal("the original user's editor remained writable under another identity")
	}
	var outcome kit.Outcome
	save(viewmodel.Team{Name: "Stale squad"}, func(value kit.Outcome) { outcome = value })
	settle()
	if outcome != kit.Failed || source.count("put_team") != 0 || localSource.count("put_team") != 0 ||
		app.Settings.Floating != nil || first.Context.Err() == nil {
		t.Fatal("the stale editor wrote a command or retained its Node binding")
	}
	if !h.openRosterEditor(remote.Target(), "squad", "") {
		t.Fatal("the current user could not open a fresh editor")
	}
	second := app.Settings.Floating
	second.Model.TeamActions.SaveTeam(viewmodel.Team{Name: "Current squad"}, func(kit.Outcome) {})
	settle()
	if source.count("put_team") != 1 || localSource.count("put_team") != 0 {
		t.Fatal("the floating editor did not send the save to its owning Node")
	}
	r.retireBinding(remote.Target().String(), owner)
	r.syncSettingsPages()
	if second.Context.Err() == nil || app.Settings.Floating != nil || second.Model.TeamActions != nil ||
		h.openRosterEditor(remote.Target(), "squad", "") {
		t.Fatal("removing the Node retained or reopened its editor")
	}
}
