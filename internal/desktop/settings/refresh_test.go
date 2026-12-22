package settings

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestSettingsUnchangedRefresh(t *testing.T) {
	for _, section := range []Section{Permissions, Experimental, Conversation, Appearance} {
		t.Run(string(section), func(t *testing.T) {
			s := New()
			s.Open(section)
			s.Memory = []kit.TreemapGroup{{ID: "memory", Label: "Memory category", Items: []kit.TreemapItem{{ID: "part", Label: "Library", Value: 1}}}}
			s.Permissions = []preview.Permission{{Resource: "permission_screen", Status: "permission_denied"}}
			s.StandingApprovals.Grants = []StandingApprovalRow{{ID: "a", Module: "Library", Operation: "run", Active: true}}
			var pkg string
			var effects bool
			mode := theme.Dark
			surfaces := theme.DefaultSurfaces
			tt := uitest.Fast(func(c *ui.Context) {
				i18n.Bind(c, i18n.New())
				Page(c, s, nil, Look{Theme: &pkg, Effects: &effects, Mode: &mode, Surfaces: &surfaces})
			}, 1200, 1100, "en")
			t.Cleanup(tt.Close)
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			tt.Frame()
			start := len(tt.Remakes())
			for range 4 {
				s.Sessions++
				s.Permissions = slices.Clone(s.Permissions)
				s.StandingApprovals.Grants = slices.Clone(s.StandingApprovals.Grants)
				s.Memory[0].Items = slices.Clone(s.Memory[0].Items)
				s.Refresh()
				tt.Frame()
			}
			for _, change := range tt.Remakes()[start:] {
				if change.Retired > 0 {
					t.Fatalf("unchanged page replaced controls: %+v", change)
				}
			}
			switch section {
			case Permissions:
				if err := tt.Click(i18n.In("en", "standing_approvals_add")); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				s.Permissions[0].Status = "permission_granted"
				s.Refresh()
				tt.Frame()
				if !tt.HasText(i18n.In("en", "permission_granted")) {
					t.Fatal("in-place permission edit missing")
				}
			case Appearance:
				calls := 0
				s.AppearanceActions = &AppearanceActions{Import: func() { calls++ }}
				s.Refresh()
				tt.Frame()
				if err := tt.Click(i18n.In("en", "appearance_import")); err != nil || calls != 1 {
					t.Fatalf("theme import action after rebind: %d, %v", calls, err)
				}
				s.AppearanceActions.Preview = &ThemeImport{Package: theme.Builtin, Open: true}
				s.Refresh()
				tt.Frame()
				if !tt.HasText(i18n.In("en", "plugins_install")) {
					t.Fatal("theme preview did not open")
				}
			case Experimental:
				if !tt.HasText("Memory category") {
					t.Fatal("missing initial memory category")
				}
				s.Memory[0].Items[0].Value = 0
				s.Refresh()
				tt.Frame()
				if tt.HasText("Memory category") {
					t.Fatal("empty group still visible")
				}
			}
		})
	}
}

func TestOpenSettingsDialogsSurviveNotifications(t *testing.T) {
	for _, tc := range []struct {
		name    string
		section Section
		setup   func(*Model) (string, string, func())
	}{
		{"archives", Backup, func(m *Model) (string, string, func()) {
			m.backups.archives = true
			m.Archived = []viewmodel.Archived{{ID: "one", Title: "Archived item"}}
			return "Archived item", "Renamed item", func() { m.Archived[0].Title = "Renamed item" }
		}},
		{"records", Backup, func(m *Model) (string, string, func()) {
			m.backups.records = true
			m.BackupActions = &BackupActions{Records: []BackupRecord{{ID: "one", Size: 1 << 20, Local: true}}}
			return "1.0 MiB", "2.0 MiB", func() { m.BackupActions.Records[0].Size *= 2 }
		}},
		{"configuration", Backup, func(m *Model) (string, string, func()) {
			m.ConfigurationActions = &ConfigurationActions{}
			m.configuration = configurationImport{open: true, document: []byte("preview"), items: []ConfigurationItem{{Area: "providers", Name: "Import channel", Action: "added"}}}
			return "Import channel", "Import renamed", func() { m.configuration.items[0].Name = "Import renamed" }
		}},
		{"updates", Plugins, func(m *Model) (string, string, func()) {
			m.updates = pluginUpdates{open: true, chosen: map[string]bool{}}
			m.Packages = []preview.Package{{ID: "plugin", Name: "Demo", Installed: true, Kind: preview.KindPlugin, UpdateAvailable: true, Notes: "First note"}}
			return "First note", "Second note", func() { m.Packages[0].Notes = "Second note" }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New()
			s.Open(tc.section)
			before, after, edit := tc.setup(s.Model)
			tt := uitest.Fast(func(c *ui.Context) {
				i18n.BindAssembly(c, i18n.New())
				Page(c, s, nil, Look{})
			}, 1200, 1000, "en")
			t.Cleanup(tt.Close)
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			tt.Frame()
			if !tt.HasText(before) {
				t.Fatalf("missing %q: %v", before, tt.Texts())
			}
			start := len(tt.Remakes())
			for range 4 {
				s.Archived = slices.Clone(s.Archived)
				s.Packages = slices.Clone(s.Packages)
				s.Refresh()
				tt.Frame()
			}
			for _, change := range tt.Remakes()[start:] {
				if change.Remade() {
					t.Fatalf("unchanged dialog rebuilt: %+v", change)
				}
			}
			edit()
			s.Refresh()
			tt.Frame()
			if tt.HasText(before) || !tt.HasText(after) {
				t.Errorf("dialog did not reflect edit: %q", tt.Texts())
			}
		})
	}
}

func TestIncidentPressSurvivesNotifications(t *testing.T) {
	s := New()
	s.Telemetry.Saved.Errors = true
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	var sent time.Time
	s.RecentDiagnostic = func() (time.Time, func()) {
		current := at
		return current, func() { sent = current }
	}
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.BindAssembly(c, i18n.New())
		Page(c, s, nil, Look{})
	}, 1200, 1400, "en")
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	for range 2 {
		label := i18n.In("en", "telemetry_send_incident", "time", at.Format("15:04:05"))
		button, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok {
			t.Fatalf("missing incident %q", label)
		}
		point := button.Bounds.Center()
		tt.Press(point, 0)
		tt.Frame()
		for range 3 {
			s.Refresh()
			tt.Frame()
		}
		tt.Release(point)
		tt.Frame()
		if sent != at {
			t.Fatalf("sent %v, want %v", sent, at)
		}
		at = at.Add(time.Minute)
		s.Refresh()
		tt.Frame()
	}
	s.RecentDiagnostic = nil
	s.Refresh()
	tt.Frame()
	if tt.HasText(i18n.In("en", "telemetry_send_incident", "time", at.Format("15:04:05"))) {
		t.Fatal("expired incident remains visible")
	}
}
