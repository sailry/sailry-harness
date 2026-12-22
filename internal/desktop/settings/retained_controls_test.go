package settings

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

func TestBackupIgnoresUnrelatedDialogDraft(t *testing.T) {
	m := &Model{Sessions: 1}
	window := backupArchiveTester(m, nil)
	defer window.Close()
	start := len(window.Remakes())
	for i := range 5 {
		m.backups.draft.Directory += "x"
		m.Sessions = i + 1
		m.Refresh()
		window.Frame()
	}
	for _, r := range window.Remakes()[start:] {
		if r.Retired > 0 {
			t.Fatalf("idle backup controls replaced: %+v", r)
		}
	}
	m.Backup.Draft.Schedule = true
	m.Refresh()
	window.Frame()
	if !window.HasText(i18n.In("en", "backup_timezone")) {
		t.Fatal("new schedule fields missing")
	}
}

func TestPluginSwitchSurvivesCatalogProjection(t *testing.T) {
	m := NewModel(preview.SettingsData())
	m.Packages = []preview.Package{
		{Kind: preview.KindPlugin, ID: "alpha", Name: "Alpha", Installed: true},
		{Kind: preview.KindPlugin, ID: "beta", Name: "Beta", Installed: true},
	}
	s := &State{Model: m}
	tt := ui.NewTester(func() { plugins(ui.Current(), s) }, 1100, 900)
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()
	tt.Frame()
	label := i18n.In("en", "plugins_enabled") + " Alpha"
	for _, x := range tt.AccessAll() {
		if x.Name != label {
			continue
		}
		b := x.Bounds
		point := ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}
		tt.Press(point, 0)
		tt.Frame()
		old := m.Packages
		m.Packages = slices.Clone(old)
		m.Packages[1].Name = "Updated"
		tt.Resize(1101, 900)
		m.Refresh()
		tt.Frame()
		tt.Release(point)
		tt.Frame()
		if !m.Packages[0].Enabled || old[0].Enabled || !tt.HasText("Updated") {
			t.Fatalf("press lost or targeted stale plugin data: old=%v current=%v texts=%q", old[0].Enabled, m.Packages[0].Enabled, tt.Texts())
		}
		if reads := tt.Untracked(); len(reads) > 0 {
			t.Fatalf("plugin bindings: %v", reads)
		}
		return
	}
	t.Fatalf("no switch %q", label)
}

func TestGeneralIgnoresUnrelatedModelUpdates(t *testing.T) {
	m := NewModel(preview.SettingsData())
	tt := ui.NewTester(func() { general(ui.Current(), m) }, 960, 900)
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()
	start := len(tt.Remakes())
	for i := range 5 {
		m.Sessions = i
		m.Refresh()
		tt.Frame()
	}
	for _, r := range tt.Remakes()[start:] {
		if r.Retired != 0 {
			t.Fatalf("unrelated session count replaced preference rows: %+v", r)
		}
	}
	m.SetBusy(BusyDiagnostics, true)
	tt.Frame()
	if !findButton(t, tt, i18n.In("en", "telemetry_send_action")).Busy {
		t.Fatal("diagnostics button missed its busy state")
	}
}

func TestBackupScheduleFollowsManagedNode(t *testing.T) {
	var target string
	a := &BackupActions{ScheduleChanged: func(bool) { target = "first" }}
	m := &Model{Live: true, ManagedNode: "first", BackupActions: a}
	tt := backupArchiveTester(m, nil)
	defer tt.Close()
	m.ManagedNode = "second"
	a.ScheduleChanged = func(bool) { target = "second" }
	m.Refresh()
	tt.Frame()
	if err := tt.Click(i18n.In("en", "backup_schedule_enabled")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if target != "second" {
		t.Fatalf("changed schedule of %q", target)
	}
}
