package desktop

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRoleAvatars(t *testing.T) {
	en := func(key string) string { return testCatalog.In("en", key) }
	showPage := func(m *page) *ui.Tester {
		tt := ui.NewTesterWith(func(c *ui.Context) {
			i18n.Bind(c, testCatalog)
			m.render(c)
		}, 1100, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
		tt.SetLocale("en")
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		return tt
	}
	settle := func(tt *ui.Tester) {
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
	}
	click := func(t *testing.T, tt *ui.Tester, name string) {
		t.Helper()
		b, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok {
			t.Fatalf("no button %q", name)
		}
		tt.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
		settle(tt)
	}
	cells := func(tt *ui.Tester) []ui.AccessInfo {
		var found []ui.AccessInfo
		for _, shape := range kit.BotAvatarShapes() {
			if cell, ok := tt.AccessByRole(ui.RoleButton, strings.ToUpper(shape[:1])+shape[1:]); ok {
				found = append(found, cell)
			}
		}
		return found
	}
	closePicker := func(tt *ui.Tester) {
		tt.Key(0, ui.KeyEscape)
		settle(tt)
	}
	open := func(t *testing.T, id string) (*page, *ui.Tester) {
		t.Helper()
		m := pageFor(settings.New().Model)
		m.tab = 1
		m.roleEdit = roleEditor{open: true, role: *m.role(id)}
		tt := showPage(m)
		click(t, tt, en("role_avatar"))
		return m, tt
	}

	t.Run("shapes and colors", func(t *testing.T) {
		m, tt := open(t, "tester")
		if got := len(cells(tt)); got != len(kit.BotAvatarShapes()) {
			t.Fatalf("offered %d shapes", got)
		}
		for _, name := range kit.BotAvatarColors() {
			if _, ok := tt.AccessByRole(ui.RoleButton, strings.ToUpper(name[:1])+name[1:]); !ok {
				t.Errorf("missing color %s", name)
			}
		}
		click(t, tt, en("role_avatar_shuffle"))
		if !protocol.ValidBotAvatar(m.roleEdit.role.Avatar) {
			t.Fatalf("shuffle chose %q", m.roleEdit.role.Avatar)
		}
		click(t, tt, "Cat")
		click(t, tt, "Teal")
		if m.roleEdit.role.Avatar != "bot-cat-teal" || m.role("tester").Avatar != "" {
			t.Fatalf("selection escaped its draft: %+v", m.roleEdit.role)
		}
		closePicker(tt)
		if len(cells(tt)) != 0 || !m.roleEdit.open {
			t.Fatal("Escape did not close just the picker")
		}
		click(t, tt, en("role_save"))
		if m.role("tester").Avatar != "bot-cat-teal" || m.roleEdit.open {
			t.Fatalf("saved avatar %q", m.role("tester").Avatar)
		}
	})
	t.Run("legacy and reset", func(t *testing.T) {
		m, tt := open(t, "reviewer")
		before := m.role("reviewer").Avatar
		if before != "avatar-panda" || m.roleEdit.role.Avatar != before {
			t.Fatal("opening the picker changed a legacy avatar")
		}
		closePicker(tt)
		click(t, tt, en("role_save"))
		if m.role("reviewer").Avatar != before {
			t.Fatal("saving an unchanged avatar replaced the legacy face")
		}
		m.roleEdit = roleEditor{open: true, role: *m.role("reviewer")}
		settle(tt)
		click(t, tt, en("role_avatar"))
		click(t, tt, en("role_avatar_none"))
		closePicker(tt)
		click(t, tt, en("role_save"))
		if m.role("reviewer").Avatar != "" {
			t.Fatal("reset did not restore the generated default")
		}
	})
	t.Run("live save", func(t *testing.T) {
		m, tt := open(t, "tester")
		m.Live = true
		var saved []viewmodel.Role
		m.TeamActions = &settings.TeamActions{SaveRole: func(role viewmodel.Role, done func(kit.Outcome)) { saved = append(saved, role); done(kit.Done) }}
		click(t, tt, "Droid")
		click(t, tt, "Blue")
		closePicker(tt)
		click(t, tt, en("role_save"))
		if len(saved) != 1 || saved[0].Avatar != "bot-droid-blue" || saved[0].ID != "tester" {
			t.Fatalf("saved %+v", saved)
		}
	})
	// For review: $SAILRY_SNAPSHOTS/roles-<list|picker>-<mode>.png at 2x.
	t.Run("snapshots", func(t *testing.T) {
		dir := os.Getenv("SAILRY_SNAPSHOTS")
		if dir == "" {
			t.Skip("SAILRY_SNAPSHOTS is not set")
		}
		for _, mode := range []theme.Mode{theme.Dark, theme.Light} {
			name := map[theme.Mode]string{theme.Light: "light", theme.Dark: "dark"}[mode]
			for _, shot := range []string{"list", "picker"} {
				m := pageFor(settings.New().Model)
				m.tab = 1
				m.role("tester").Avatar = "bot-cat-teal"
				m.Roles = append(m.Roles, viewmodel.Role{ID: "writer", Key: "writer", Name: "Writer", Description: "Write the docs"})
				if shot == "picker" {
					m.roleEdit = roleEditor{open: true, role: *m.role("tester")}
				}
				tt := ui.NewTesterWith(func(c *ui.Context) {
					i18n.Bind(c, testCatalog)
					theme.Apply(c, "", mode)
					ui.Column(c).Fill().Padding(24).Background(theme.Of(c).Background).Children(func() { m.render(c) })
				}, 820, 760, ui.TesterOptions{Dark: mode == theme.Dark, Preferences: ui.Preferences{ReduceTransparency: true}})
				tt.SetLocale("en")
				tt.SetScale(2)
				settle(tt)
				if shot == "picker" {
					click(t, tt, en("role_avatar"))
					if grid := cells(tt); len(grid) > 3 {
						cell := grid[3]
						tt.Move(cell.Bounds.X+cell.Bounds.W/2, cell.Bounds.Y+cell.Bounds.H/2)
						settle(tt)
					}
				}
				out, err := os.Create(filepath.Join(dir, "roles-"+shot+"-"+name+".png"))
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(out, tt.Image()); err != nil {
					t.Fatal(err)
				}
				out.Close()
			}
		}
	})
}
