package shell

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// A first launch opens the welcome guide; a file from before it counts as
// seen. A provider chosen in it opens the add editor in Settings ›
// Providers, whose Back reopens the guide.
func TestWelcomeGuide(t *testing.T) {
	dir := t.TempDir()
	if p := LoadPrefs(dir); p.WelcomeSeen == nil || *p.WelcomeSeen {
		t.Fatal("a first launch has seen the guide")
	}
	if err := os.WriteFile(filepath.Join(dir, PrefsFile), []byte(`{"navOpen":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if p := LoadPrefs(dir); p.WelcomeSeen != nil {
		t.Fatal("an older file asks for the guide")
	}
	a, tt := newTester(t)
	defer checkShellSignals(t, tt)
	// A live Node delivers the provider catalog after the guide mounts.
	brands := a.Settings.Brands
	a.Settings.Brands = nil
	seen := false
	a.SetPrefs(Prefs{NavWidth: NavWidth, NavOpen: true, PanelWidth: PanelWidth, WelcomeSeen: &seen})
	a.Notify()
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText(i18n.In("en", "onboarding_title", "app", "Sailry")) {
		t.Fatalf("no guide: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "DeepSeek"); ok {
		t.Fatal("guide offered a provider before the catalog arrived")
	}
	a.Settings.Brands = brands
	a.Notify()
	for range 3 {
		tt.Advance(time.Second)
		tt.Frame()
	}
	if button, ok := tt.AccessByRole(ui.RoleButton, "DeepSeek"); !ok || button.Offscreen || button.Bounds.H <= 0 {
		t.Fatal("the open guide did not display the delivered provider catalog")
	}
	snapshot(t, tt, "welcome-guide")
	// The guide ends with the picker: no diagnostics note and no Settings
	// button (AGENTS.md, Removed UI).
	t.Run("no diagnostics note or Settings", func(t *testing.T) {
		if note := "Anonymous diagnostics are on by default. You can change this in Settings"; tt.HasText(note) {
			t.Errorf("the guide has the diagnostics note %q", note)
		}
		picker := false // the guide's parts follow the page's, in order
		for _, e := range tt.AccessAll() {
			switch {
			case e.Role == ui.RoleButton && e.Name == "DeepSeek":
				picker = true
			case picker && e.Role == ui.RoleButton && e.Name == i18n.In("en", "settings"):
				t.Errorf("the guide has a Settings button under its picker, at %v", e.Bounds)
			}
		}
		if !picker {
			t.Fatalf("no picker in the guide: %q", tt.Texts())
		}
	})
	clickButton(t, tt, "DeepSeek")
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if a.Welcome.Open || !a.Welcome.Seen || a.Page != SettingsPage || a.Settings.Section != settings.Providers {
		t.Fatalf("choice: %+v page %q %s", a.Welcome, a.Page, a.Settings.Section)
	}
	clickButton(t, tt, i18n.In("en", "provider_step_back"))
	tt.Frame()
	if !a.Welcome.Open {
		t.Error("Back did not return to the guide")
	}
	tt.Advance(time.Second)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "DeepSeek"); !ok {
		t.Error("Back returned to a guide without provider choices")
	}
	if p := a.Prefs(); p.WelcomeSeen == nil || !*p.WelcomeSeen {
		t.Error("the guide is not remembered as seen")
	}
}

func TestWelcomeGuideWithoutProviders(t *testing.T) {
	a := New(preview.Load())
	menu := a.Menu("en", a.Do)
	for _, item := range menu[len(menu)-1].Submenu {
		if item.ID == "app.welcome" {
			t.Fatal("Help offers the guide without Providers")
		}
	}
	tt := uitest.New(a.View, 1280, 820, 1, "en", opaque)
	t.Cleanup(tt.Close)
	seen := false
	a.SetPrefs(Prefs{NavWidth: NavWidth, NavOpen: true, PanelWidth: PanelWidth, WelcomeSeen: &seen})
	a.Notify()
	check := func() {
		t.Helper()
		settle(tt)
		if a.Welcome.Open || a.Welcome.Seen || a.Page != ConversationPage || tt.HasText(i18n.In("en", "onboarding_title", "app", "Sailry")) {
			t.Fatalf("welcome without Providers: %+v, page %q", a.Welcome, a.Page)
		}
	}
	check()
	a.Do("app.welcome")
	check()
}

// The selection shortcut shows the captured text; Quote adds it to the
// conversation's draft. ⌃⌥Space is the activate shortcut's key, written as
// the platform's accelerator: Ctrl is CmdOrCtrl where it is the platform's
// shortcut modifier.
func TestSelection(t *testing.T) {
	a, tt := newTester(t)
	if a.SystemShortcuts()[Accelerator(ui.Ctrl|ui.Alt, ui.KeySpace)] != "system.activate" {
		t.Errorf("system shortcuts %v", a.SystemShortcuts())
	}
	a.Do("system.selection")
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText(i18n.In("en", "selection_title")) {
		t.Fatalf("no dialog: %q", tt.Texts())
	}
	// SHELL-036: with a reader bound, Read aloud hands it the dialog's text,
	// shows Stop reading while it reads and stops on the next press.
	var read []string
	reading := false
	a.Hooks.ReadSelection = func(chat, text string) { read, reading = append(read, chat+"\x00"+text), !reading }
	a.Hooks.ReaderActive = func(id string) bool { return reading && id == "selection/"+a.selected.chat }
	a.Preview = false
	a.Notify()
	tt.Frame()
	clickButton(t, tt, i18n.In("en", "reader_read"))
	tt.Frame()
	if _, stop := tt.AccessByRole(ui.RoleButton, i18n.In("en", "reader_stop")); !stop || len(read) != 1 || read[0] != a.Sidebar.Selected+"\x00"+a.selected.text || a.selected.text == "" {
		t.Fatalf("Read aloud read %q; texts %q", read, tt.Texts())
	}
	clickButton(t, tt, i18n.In("en", "reader_stop"))
	tt.Frame()
	if _, start := tt.AccessByRole(ui.RoleButton, i18n.In("en", "reader_read")); !start || len(read) != 2 || reading {
		t.Fatalf("the second press read %q, reading %v", read, reading)
	}
	a.Preview = true
	a.Notify()
	tt.Frame()
	clickButton(t, tt, i18n.In("en", "message_quote"))
	tt.Frame()
	if a.selected.open || !strings.Contains(a.Composer(a.Sidebar.Selected).Draft, "Preview selection") {
		t.Error("Quote did not reach the draft")
	}
	// Every line of a selection is quoted, a blank line after the draft and
	// none after the quote, so a second quote follows the first the same way.
	a.Composer(a.Sidebar.Selected).Draft = ""
	for i, want := range []string{"> one\n> two", "> one\n> two\n\n> one\n> two"} {
		a.selected = selection{open: true, text: "one\ntwo\n", chat: a.Sidebar.Selected}
		a.Notify()
		tt.Frame()
		clickButton(t, tt, i18n.In("en", "message_quote"))
		tt.Frame()
		if got := a.Composer(a.Sidebar.Selected).Draft; got != want {
			t.Errorf("quote %d: draft %q, want %q", i+1, got, want)
		}
	}
}
