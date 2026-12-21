package live

import (
	"strings"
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
	local, source, snapshot := settingsPageFixture(t, protocol.NodeID{1}, true)
	remote, _, _ := settingsPageFixture(t, protocol.NodeID{2}, true)
	mutable := protocol.RoleID{3}
	managed := protocol.RoleID{4}
	squad := protocol.TeamID{5}
	snapshot.Roles = []protocol.RoleProfile{
		{ID: mutable, Revision: 1, Name: "Desktop Bot"},
		{ID: managed, Revision: 1, Name: "Configured Bot", Source: &protocol.ConfigurationOrigin{}},
	}
	snapshot.Teams = []protocol.TeamProfile{{ID: squad, Revision: 1, Source: &protocol.ConfigurationOrigin{}}}
	publishSettingsPageSnapshot(t, local, source, snapshot)
	assembly := shell.Assemble(teamsdesktop.Register)
	assembly.EnableProjects = true
	r, settle := mountSettingsPageFixture(t, local, assembly)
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
		if h.openRosterEditor(local.Target(), target.kind, target.id) ||
			app.Page != shell.ConversationPage || app.Settings.Section != settings.General ||
			app.Settings.ManagedNode != local.Target().String() || app.Settings.TeamPageState != nil || app.Settings.Floating != nil {
			t.Fatalf("rejected %s/%q changed the window destination or its editor", target.kind, target.id)
		}
	}
	if !h.openRosterEditor(local.Target(), "bot", mutable.String()) || app.Page != shell.ConversationPage ||
		app.Settings.ManagedNode != local.Target().String() || app.Settings.Section != settings.General {
		t.Fatal("opening the desktop Bot changed the underlying page or selected Node")
	}
	settle()
	editor := app.Settings.Floating
	if editor == nil || !editor.Current() || editor.Node != local.Target().String() || editor.Model.TeamPageState == nil ||
		app.Settings.TeamPageState != nil || r.settingsPage(settings.Teams) != nil {
		t.Fatal("the desktop dialog did not acquire its own roster projection")
	}
	if editor.Model.PackageActions == nil || editor.Model.PackageActions.Catalog == nil || editor.Model.PackageActions.Catalog.Node() == nil {
		t.Fatal("the floating Bot editor did not bind PackageActions.Catalog for skill installation")
	}
	if h.openRosterEditor(remote.Target(), "bot", mutable.String()) || app.Settings.Floating != editor || !editor.Current() {
		t.Fatal("a missing Bot on another Node displaced the open editor")
	}
	w := mountFixtureWindow(t, app.View, 1120, 900, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	w.Frame()
	w.Advance(time.Second)
	name, ok := w.AccessByRole(ui.RoleTextField, "Name")
	if !ok || name.Value != "Desktop Bot" {
		t.Fatalf("the shell did not display the selected Bot: %v, %q", ok, name.Value)
	}
	w.ClickAt(name.Bounds.Center())
	w.Type("x")
	before, ok := w.AccessByRole(ui.RoleTextField, "Name")
	if !ok || !before.Focused || before.Value == name.Value {
		t.Fatalf("name did not accept input: %+v", before)
	}
	for range 8 {
		notifyWindow(app)
		w.Frame()
	}
	w.Type("y")
	after, ok := w.AccessByRole(ui.RoleTextField, "Name")
	if !ok || !after.Focused || !strings.Contains(after.Value, "xy") {
		t.Fatalf("notification interrupted editing: %+v", after)
	}
	cancel, ok := w.AccessByRole(ui.RoleButton, "Cancel")
	if !ok {
		t.Fatal("the displayed editor has no Cancel button")
	}
	clickWindowControl(w, cancel)
	notifyWindow(app)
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
	if localPage == nil || len(app.Settings.Roles) != 2 {
		t.Fatal("the local Teams page is not bound")
	}
	if !h.openRosterEditor(local.Target(), "bot", "") || app.Settings.Floating != nil {
		t.Fatal("the visible Teams page did not reuse its own Bot editor")
	}
	notifyWindow(app)
	w.Frame()
	w.Advance(time.Second)
	name, ok = w.AccessByRole(ui.RoleTextField, "Name")
	if !ok {
		t.Fatal("the local Bot editor is missing its name field")
	}
	clickWindowControl(w, name)
	w.Type("Local draft")
	w.Frame()
	if h.openRosterEditor(remote.Target(), "bot", mutable.String()) || app.Settings.Floating != nil || !localPage.target.Current() {
		t.Fatal("an executor editor displaced the desktop draft")
	}
	if name, ok := w.AccessByRole(ui.RoleTextField, "Name"); !ok || name.Value != "Local draft" {
		t.Fatal("rejecting the executor editor lost the desktop draft")
	}
	app.Settings.Open(settings.General)
	if !h.openRosterEditor(local.Target(), "bot", mutable.String()) {
		t.Fatal("the desktop editor did not reopen")
	}
	editor = app.Settings.Floating
	save := editor.Model.TeamActions.SaveRole
	app.Settings.Open(settings.Teams)
	var outcome kit.Outcome
	save(viewmodel.Role{}, func(result kit.Outcome) { outcome = result })
	if editor.Current() || editor.Context.Err() == nil || app.Settings.Floating != nil || outcome != kit.Failed || source.count("put_role") != 0 {
		t.Fatal("leaving the settings section retained a writable editor")
	}
	app.Settings.Open(settings.General)
	if !h.openRosterEditor(local.Target(), "squad", "") {
		t.Fatal("the new squad editor did not open")
	}
	editor = app.Settings.Floating
	app.Navigate(shell.ConversationPage)
	app.Navigate(shell.SettingsPage)
	if editor.Context.Err() == nil || app.Settings.Floating != nil {
		t.Fatal("switching away and back revived the old draft")
	}
	if !h.openRosterEditor(local.Target(), "templates", "") || app.Page != shell.SettingsPage ||
		app.Settings.Section != settings.Teams || app.Settings.ManagedNode != local.Target().String() || app.Settings.Floating != nil {
		t.Fatal("the template chooser did not open on its Node's Teams page")
	}
}

func TestFloatingRosterEditorReleasesTheAuthenticatedNode(t *testing.T) {
	local, source, snapshot := settingsPageFixture(t, protocol.NodeID{1}, true)
	remote, remoteSource, _ := settingsPageFixture(t, protocol.NodeID{2}, false)
	assembly := shell.Assemble(teamsdesktop.Register)
	assembly.EnableProjects = true
	r, settle := mountSettingsPageFixture(t, local, assembly)
	owner := r.newBinding(remote)
	r.bindings = map[string]*Runtime{remote.Target().String(): owner}
	h := &windowViewHost{runtime: r}
	app := r.App
	if !h.openRosterEditor(local.Target(), "squad", "") {
		t.Fatal("the desktop user could not open a new squad")
	}
	first := app.Settings.Floating
	save := first.Model.TeamActions.SaveTeam
	other := *snapshot.User
	other.ID = protocol.UserID{7}
	snapshot.User = &other
	publishSettingsPageSnapshot(t, local, source, snapshot)
	if first.Current() {
		t.Fatal("the original user's editor remained writable under another identity")
	}
	var outcome kit.Outcome
	save(viewmodel.Team{Name: "Stale squad"}, func(value kit.Outcome) { outcome = value })
	settle()
	if outcome != kit.Failed || source.count("put_team") != 0 || remoteSource.count("put_team") != 0 ||
		app.Settings.Floating != nil || first.Context.Err() == nil {
		t.Fatal("the stale editor wrote a command or retained its Node binding")
	}
	if !h.openRosterEditor(local.Target(), "squad", "") {
		t.Fatal("the current user could not open a fresh editor")
	}
	second := app.Settings.Floating
	second.Model.TeamActions.SaveTeam(viewmodel.Team{Name: "Current squad"}, func(kit.Outcome) {})
	settle()
	if source.count("put_team") != 1 || remoteSource.count("put_team") != 0 {
		t.Fatal("the floating editor did not send the save to its owning Node")
	}
	app.Settings.CloseFloatingEditor()
	if second.Context.Err() == nil || app.Settings.Floating != nil || second.Model.TeamActions != nil ||
		h.openRosterEditor(remote.Target(), "squad", "") {
		t.Fatal("closing the editor retained a draft or allowed editing the executor")
	}
}
