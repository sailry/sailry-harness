package desktop

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestRosterPressUsesLatestRecord(t *testing.T) {
	for _, kind := range []string{"bot", "team"} {
		for _, change := range []string{"delivery", "other", "inactive", "filter", "width", "catalog"} {
			if change == "catalog" && kind == "team" {
				continue
			}
			t.Run(kind+"/"+change, func(t *testing.T) {
				s := settings.New()
				m := pageFor(s.Model)
				if kind == "team" {
					m.tab = tabGroups
				}
				m.Roles = []viewmodel.Role{{ID: "a", Name: "Keep", Key: "keep"}, {ID: "b", Name: "Other", Key: "other", Model: "cloud/b"}}
				m.Teams = []viewmodel.Team{{ID: "a", Name: "Keep", Key: "keep"}, {ID: "b", Name: "Other", Key: "other"}}
				catalog := func(name string) {
					m.SetTeamChannels([]viewmodel.Channel{{ID: "cloud", Name: "Cloud", Enabled: true, Models: []viewmodel.ChannelModel{{ID: "b", Name: name}}}})
				}
				catalog("Model A")
				tt := uitest.New(func(c *ui.Context) { i18n.Bind(c, testCatalog); Page().Render(c, s) }, 1000, 700, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
				defer tt.Close()
				defer uitest.CheckSignals(t, tt)
				tt.Frame()
				tt.Frame()
				row, ok := tt.AccessByRole(ui.RoleButton, "Keep")
				if !ok {
					t.Fatalf("missing button: %v", tt.Texts())
				}
				tt.Press(row.Bounds.Center(), 0)
				tt.Frame()
				m.Roles = slices.Clone(m.Roles)
				m.Teams = slices.Clone(m.Teams)
				m.Roles[0].Revision, m.Teams[0].Revision = 22, 22
				switch change {
				case "delivery":
					s.Refresh()
				case "other":
					m.Roles[1].Name, m.Teams[1].Name = "Changed", "Changed"
					s.Refresh()
				case "inactive":
					if kind == "bot" {
						m.Teams = nil
					} else {
						m.Roles = nil
					}
					s.Refresh()
				case "filter":
					m.query[m.tab] = "Keep"
					m.changed()
				case "width":
					tt.Resize(1002, 700)
				case "catalog":
					catalog("Model B")
				}
				tt.Frame()
				tt.Frame()
				if change == "catalog" && !tt.HasText("Model B") || change == "other" && !tt.HasText("Changed") || change == "filter" && tt.HasText("Other") {
					t.Fatalf("stale card: %v", tt.Texts())
				}
				tt.Release(row.Bounds.Center())
				tt.Frame()
				if kind == "bot" && (!m.roleEdit.open || m.roleEdit.role.Revision != 22) || kind == "team" && (!m.teamEdit.open || m.teamEdit.team.Revision != 22) {
					t.Fatal("lost click or stale editor")
				}
			})
		}
	}
}
