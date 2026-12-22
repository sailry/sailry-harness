package settings

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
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
