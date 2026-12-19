package live

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	desktop "github.com/sailry/sailry-harness/internal/desktop/testassembly"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// welcomeWindow is a Desktop window on the profile's preferences at path,
// showing a new session's welcome.
func welcomeWindow(t *testing.T, path string) (*Runtime, *ui.Tester) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	snapshot := selectionSnapshot()
	source := &selectionTestTransport{
		conversationTestTransport: conversationTestTransport{snapshot: snapshot},
		node:                      &conversationTestSubscription{updates: make(chan protocol.Update, 1), closed: make(chan struct{})},
	}
	source.node.updates <- protocol.Update{Kind: "snapshot", Data: snapshot}
	controller := client.New(source)
	t.Cleanup(func() { _ = controller.Close() })
	if err := controller.Start(ctx); err != nil {
		t.Fatal(err)
	}
	prefs := preferences.Open(path)
	prefs.Data.WelcomeSeen = new(true)
	r, err := NewWithAssembly(ctx, controller, prefs, desktop.Full())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.workers.Wait(); _ = r.Close() })
	window := mountFixtureWindow(t, r.App.View, 1280, 820, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}})
	r.newDraft(nil)
	notifyWindow(r.App)
	window.Frame()
	window.Frame()
	return r, window
}

// welcome checks the welcome shows, with its mode shortcuts or without.
func welcome(t *testing.T, r *Runtime, window *ui.Tester, shortcuts bool) {
	t.Helper()
	if r.App.Page != shell.ConversationPage || !window.HasText(i18n.In("en", "welcome_title")) {
		t.Fatalf("no welcome on page %v: %q", r.App.Page, window.Texts())
	}
	if got := window.HasText(i18n.In("en", "welcome_explore")); got != shortcuts {
		t.Fatalf("the welcome's shortcuts show %t, want %t: %q", got, shortcuts, window.Texts())
	}
}

// click presses the control with role and label.
func click(t *testing.T, window *ui.Tester, role windowRole, label string) ui.AccessInfo {
	t.Helper()
	field, ok := window.AccessByRole(role, label)
	if !ok || field.Disabled {
		t.Fatalf("no %q to click in %q", label, window.Texts())
	}
	clickWindowControl(window, field)
	window.Frame()
	return field
}

// openAppearance goes from the welcome to Settings › Appearance by the rail's
// Settings button.
func openAppearance(t *testing.T, r *Runtime, window *ui.Tester) {
	t.Helper()
	click(t, window, ui.RoleButton, i18n.In("en", "settings"))
	if err := window.Click(i18n.In("en", "settings_appearance")); err != nil {
		t.Fatal(err)
	}
	window.Frame()
	if r.App.Page != shell.SettingsPage {
		t.Fatalf("Settings did not open: page %v", r.App.Page)
	}
}

// The compact welcome switched on in Settings › Appearance drops the
// welcome's shortcuts, is saved, survives reopening the profile, and
// switching it off brings them back.
func TestWelcomeCompactEndToEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop", "preferences.json")
	title := i18n.In("en", "appearance_welcome_compact")
	stored := func(r *Runtime) bool {
		r.workers.Wait()
		on := preferences.Open(path).Data.WelcomeCompact
		return on != nil && *on
	}

	r, window := welcomeWindow(t, path)
	welcome(t, r, window, true)
	openAppearance(t, r, window)
	click(t, window, ui.RoleSwitch, title)
	notifyWindow(r.App)
	window.Frame()
	if !stored(r) {
		t.Fatal("the compact welcome was not saved")
	}
	click(t, window, ui.RoleButton, i18n.In("en", "settings"))
	welcome(t, r, window, false)
	r.workers.Wait()
	_ = r.Close()

	r, window = welcomeWindow(t, path)
	welcome(t, r, window, false)
	openAppearance(t, r, window)
	click(t, window, ui.RoleSwitch, title)
	notifyWindow(r.App)
	window.Frame()
	if stored(r) {
		t.Fatal("the compact welcome stayed on")
	}
	click(t, window, ui.RoleButton, i18n.In("en", "settings"))
	welcome(t, r, window, true)
}

func TestLongTaskPreferenceSurvivesRelaunch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop", "preferences.json")
	r, window := welcomeWindow(t, path)
	r.App.LongTasks = true
	if r.App.LongTaskMode {
		t.Fatal("a new profile opted in to long tasks")
	}
	r.App.LongTaskMode = true
	notifyWindow(r.App)
	window.Frame()
	r.workers.Wait()
	_ = r.Close()

	r, window = welcomeWindow(t, path)
	r.App.LongTasks = true
	r.newDraft(nil)
	notifyWindow(r.App)
	window.Frame()
	window.Frame()
	label := i18n.In("en", "composer_long_task")
	if !r.App.LongTaskMode || !window.HasText(label) {
		t.Fatal("the new session lost the saved long task toggle")
	}
	click(t, window, ui.RoleButton, label)
	notifyWindow(r.App)
	window.Frame()
	r.workers.Wait()
	if r.App.LongTaskMode || preferences.Open(path).Data.LongTaskMode {
		t.Fatal("the explicit opt-out was not saved")
	}
}
