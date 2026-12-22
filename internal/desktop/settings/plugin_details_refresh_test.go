package settings

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestPluginDetailsKeepsVersionConfirmation(t *testing.T) {
	t.Run("live", func(t *testing.T) { checkPluginConfirmation(t, NewLive()) })
	t.Run("preview", func(t *testing.T) { checkPluginConfirmation(t, New()) })
}

func checkPluginConfirmation(t *testing.T, s *State) {
	s.Packages = []preview.Package{
		{ID: "notes", Name: "Notes", Official: true, Installed: true, Version: "1.0", Versions: []preview.PackageVersion{{Version: "1.1", Compatible: true, Notes: "Release candidate"}}},
		{ID: "other", Name: "Other"},
	}
	s.Details = &Detail{Kind: DetailPlugin, ID: "notes", Tab: 1}
	if !s.Live {
		s.Details.Load.Start()
	}
	action := i18n.In("en", "plugins_switch_version")
	var selected string
	s.PackageActions = &PackageActions{PluginVersion: func(id, version string) { selected = "outdated" }}
	tt := ui.NewTesterWith(func() { DetailsPanel(ui.Current(), s) }, 800, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true}})
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.SetLocale("en")
	tt.Frame()
	if !s.Live {
		tt.Advance(time.Second)
		tt.Frame()
		if s.Details.Load.Loading {
			t.Fatal("detail preview remained in loading state")
		}
	}
	press := func(label string) {
		t.Helper()
		at := findButton(t, tt, label).Bounds.Center()
		tt.Press(at, 0)
		s.Packages = slices.Clone(s.Packages)
		s.Packages[0].Versions = slices.Clone(s.Packages[0].Versions)
		s.Packages[1].Name += "!"
		s.Refresh()
		tt.Frame()
		tt.Release(at)
		tt.Frame()
	}
	press(action + " 1.1")
	if _, ok := tt.AccessByRole(ui.RoleButton, action); !ok {
		t.Fatal("a package update dropped the version press")
	}
	s.PackageActions = &PackageActions{PluginVersion: func(id, version string) { selected = id + " " + version }}
	before := len(tt.Remakes())
	s.Refresh()
	tt.Frame()
	for _, remake := range tt.Remakes()[before:] {
		if remake.Retired != 0 {
			t.Fatalf("identical version data replaced controls: %+v", remake)
		}
	}
	press(action)
	if selected != "notes 1.1" {
		t.Fatalf("confirmation lost its selection or used an outdated action: %q", selected)
	}
	clickButton(t, tt, action+" 1.1")
	s.Packages[0].Versions[0].Withdrawn = true
	s.Packages[0].Versions[0].Notes = "Withdrawn"
	s.Refresh()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, action); ok || !findButton(t, tt, action+" 1.1").Disabled || !tt.HasText("Withdrawn") {
		t.Fatalf("a withdrawn release remained actionable: %q", tt.Texts())
	}
	s.Packages = s.Packages[1:]
	s.Refresh()
	tt.Frame()
	if tt.HasText("Notes") || tt.HasText("Withdrawn") {
		t.Fatalf("removed package details retained: %q", tt.Texts())
	}
}
