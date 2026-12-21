package desktop

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestFloatingTeamCatalogPreservesDraftAndFocus(t *testing.T) {
	for _, kind := range []string{"bot", "squad"} {
		t.Run(kind, func(t *testing.T) {
			s := settings.NewLive()
			s.SetNativePages([]settings.NativePage{Page()})
			const selected = "channel/model"
			role := viewmodel.Role{ID: "reviewer", Name: "Reviewer", Key: "reviewer", Model: selected}
			team := viewmodel.Team{ID: "squad", Name: "Reviews", Members: []string{role.ID}, GroupLead: role.ID,
				MemberModels: map[string]viewmodel.TeamMemberModel{role.ID: {Model: selected}}}
			model := &settings.Model{Live: true, Roles: []viewmodel.Role{role}, Teams: []viewmodel.Team{team}}
			catalog := func(name string) {
				model.SetTeamChannels([]viewmodel.Channel{{ID: "channel", Name: "Provider", Enabled: true,
					Models: []viewmodel.ChannelModel{{ID: "model", Name: name}}}})
			}
			catalog("First model")
			editor := &settings.FloatingEditor{Section: settings.Teams, PageTarget: settings.PageTarget{Model: model, Current: func() bool { return true }}}
			id, picker := role.ID, testCatalog.In("en", "teams_model")
			if kind == "squad" {
				id, picker = team.ID, role.Name+" "+picker
			}
			if !s.OpenFloatingEditor(editor, kind, id) {
				t.Fatal("open editor")
			}
			tt := ui.NewTesterWith(func() {
				c := ui.Current()
				i18n.Bind(c, testCatalog)
				s.FloatingDialogs(c)
			}, 1100, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
			defer tt.Close()
			tt.SetLocale("en")
			tt.Frame()
			tt.Advance(time.Second)
			check := func(want string) {
				t.Helper()
				if got, ok := tt.AccessByRole(ui.RoleButton, picker); !ok || got.Value != want {
					t.Fatalf("%s = %q, want %q: %q", picker, got.Value, want, tt.Texts())
				}
			}
			check("First model")
			name := testCatalog.In("en", "settings_name")
			field, ok := tt.AccessByRole(ui.RoleTextField, name)
			if !ok {
				t.Fatal("missing name field")
			}
			tt.ClickAt(field.Bounds.Center())
			tt.Type("x")
			tt.Frame()
			catalog("Renamed model")
			tt.Frame()
			check("Renamed model")
			model.SetTeamChannels(nil)
			tt.Frame()
			check("model")
			catalog("Restored model")
			tt.Frame()
			check("Restored model")
			tt.Type("y")
			tt.Frame()
			field, ok = tt.AccessByRole(ui.RoleTextField, name)
			draft := pageFor(model)
			value, choice := draft.roleEdit.role.Name, draft.roleEdit.role.Model
			if kind == "squad" {
				value, choice = draft.teamEdit.team.Name, draft.teamEdit.team.MemberModels[role.ID].Model
			}
			if !ok || !field.Focused || !strings.Contains(field.Value, "xy") || value != field.Value || choice != selected {
				t.Fatalf("catalog update interrupted editing: field=%+v draft=%q model=%q", field, value, choice)
			}
			if len(tt.Untracked())+len(tt.OwnedWrites())+len(tt.StoreWrites())+len(tt.StaticEffects()) != 0 {
				t.Fatalf("reads=%v writes=%v store=%v static=%v", tt.Untracked(), tt.OwnedWrites(), tt.StoreWrites(), tt.StaticEffects())
			}
		})
	}
}
