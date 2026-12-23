package desktop

import (
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// avatarBody is a point of an avatar's face, as fractions of its side,
// where its body shows in its own color, and that color: the faces differ
// in shape, so the point is found on the face drawn on its own.
func avatarBody(t *testing.T, avatar string) (float32, float32, color.RGBA) {
	t.Helper()
	const side = 64
	var face interface{ RGBAAt(x, y int) color.RGBA }
	var body color.RGBA
	if _, generated := protocol.RoleAvatarSeed(avatar); generated {
		// A generated face is opaque: its body is the color at its middle,
		// drawn as the page draws it.
		tt := ui.NewTesterWith(func() {
			c := ui.Current()
			ui.Box().Style(style.Width(side), style.Height(side)).Children(func() { kit.Avatar(c, avatar, side) })
		}, side, side, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
		t.Cleanup(tt.Close)
		tt.Frame()
		img := tt.Image()
		face, body = img, img.RGBAAt(side/2, side/2)
	} else {
		picture := icons.Avatar(avatar)
		if picture == nil {
			t.Fatalf("no picture of %q", avatar)
		}
		face = picture.Face.Image(side, side, nil)
		body = color.RGBA{picture.Body.R, picture.Body.G, picture.Body.B, 255}
	}
	// Out from the middle, clear of the edges a scaled picture blends.
	for r := 0; r < side/3; r++ {
		for _, at := range [][2]int{{side / 2, side/2 + r}, {side / 2, side/2 - r}, {side/2 + r, side / 2}, {side/2 - r, side / 2}} {
			ok := true
			for dy := -2; dy <= 2 && ok; dy++ {
				for dx := -2; dx <= 2 && ok; dx++ {
					ok = face.RGBAAt(at[0]+dx, at[1]+dy) == body
				}
			}
			if ok {
				return float32(at[0]) / side, float32(at[1]) / side, body
			}
		}
	}
	t.Fatalf("no body in the face of %q", avatar)
	return 0, 0, body
}

// near reports whether two colors are the same within a scaled picture's
// rounding.
func near(a, b color.RGBA) bool {
	d := func(x, y uint8) int { return max(int(x)-int(y), int(y)-int(x)) }
	return d(a.R, b.R) < 24 && d(a.G, b.G) < 24 && d(a.B, b.B) < 24
}

// The role editor's avatar picker, and the avatar on the Roles list.
func TestRoleAvatars(t *testing.T) {
	en := func(key string) string { return testCatalog.In("en", key) }
	showPage := func(m *page) *ui.Tester {
		tt := ui.NewTesterWith(func() {
			c := ui.Current()
			i18n.Bind(c, testCatalog)
			m.render(c, true)
		}, 1100, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
		t.Cleanup(tt.Close)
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
		tt.ClickAt(ui.Point{X: b.Bounds.X + b.Bounds.W/2, Y: b.Bounds.Y + b.Bounds.H/2})
		settle(tt)
	}
	shapeLabel := func(shape string) string {
		parts := strings.Split(shape, "-")
		for i, p := range parts {
			if p != "" {
				parts[i] = strings.ToUpper(p[:1]) + p[1:]
			}
		}
		return strings.Join(parts, " ")
	}
	cells := func(tt *ui.Tester) []ui.AccessInfo {
		var found []ui.AccessInfo
		for _, shape := range protocol.BotAvatarShapes() {
			if cell, ok := tt.AccessByRole(ui.RoleButton, shapeLabel(shape)); ok {
				found = append(found, cell)
			}
		}
		return found
	}
	// tile is whether the Roles list draws the avatar's picture in the
	// row of the role named name: the face's body color is there in the
	// row's tile, where the face has it.
	tile := func(t *testing.T, tt *ui.Tester, name, avatar string) bool {
		t.Helper()
		title, ok := tt.Find(name)
		if !ok {
			t.Fatalf("no row %q: %q", name, tt.Texts())
		}
		// MediaRow: the tile's slot, a gap of 12, then the title, whose
		// line starts within a few DIPs of the tile's top.
		x := title.X - 12 - kit.TileSize
		fx, fy, body := avatarBody(t, avatar)
		for dy := float32(-6); dy <= 6; dy += 2 {
			at := tt.Image().RGBAAt(int(x+fx*kit.TileSize), int(title.Y+dy+fy*kit.TileSize))
			if near(at, body) {
				return true
			}
		}
		return false
	}
	closePicker := func(tt *ui.Tester) {
		tt.Key(0, ui.KeyEscape)
		settle(tt)
	}
	open := func(t *testing.T, id string) (*page, *ui.Tester) {
		t.Helper()
		m := pageFor(settings.New().Model)
		m.tab = tabBots
		m.roleEdit = roleEditor{open: true, role: *m.role(id)}
		tt := showPage(m)
		click(t, tt, en("role_avatar"))
		return m, tt
	}

	t.Run("list keeps stored portraits", func(t *testing.T) {
		m := pageFor(settings.New().Model)
		m.tab = tabBots
		m.grid[tabBots] = false
		m.role("tester").Avatar = "avatar-0040"
		tt := showPage(m)
		for _, id := range []string{"tester", "reviewer"} {
			r := m.role(id)
			if !tile(t, tt, r.Name, r.Avatar) {
				t.Errorf("%s did not show its stored portrait %s", r.Name, r.Avatar)
			}
		}
	})
	t.Run("runeglow presets", func(t *testing.T) {
		m, tt := open(t, "tester")
		if got := len(cells(tt)); got < 20 {
			t.Fatalf("offered %d runeglow shape presets, want at least 20", got)
		}
		click(t, tt, en("role_avatar_shuffle"))
		if !protocol.ValidBotAvatar(m.roleEdit.role.Avatar) {
			t.Fatalf("shuffle chose %q", m.roleEdit.role.Avatar)
		}
		shapes := protocol.BotAvatarShapes()
		click(t, tt, shapeLabel(shapes[0]))
		if m.roleEdit.role.Avatar == "" || m.role("tester").Avatar != "" {
			t.Fatalf("selection escaped its draft: %+v", m.roleEdit.role)
		}
		chosen := m.roleEdit.role.Avatar
		closePicker(tt)
		if len(cells(tt)) != 0 || !m.roleEdit.open {
			t.Fatal("Escape did not close just the picker")
		}
		click(t, tt, en("role_save"))
		if m.role("tester").Avatar != chosen || m.roleEdit.open {
			t.Fatalf("saved avatar %q, want %q", m.role("tester").Avatar, chosen)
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
		m.changed()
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
		shapes := protocol.BotAvatarShapes()
		click(t, tt, shapeLabel(shapes[1]))
		chosen := m.roleEdit.role.Avatar
		closePicker(tt)
		click(t, tt, en("role_save"))
		if len(saved) != 1 || saved[0].Avatar != chosen || saved[0].ID != "tester" {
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
				m.tab = tabBots
				m.role("tester").Avatar = "ow-fox-orange"
				m.Roles = append(m.Roles, viewmodel.Role{ID: "writer", Key: "writer", Name: "Writer", Description: "Write the docs"})
				if shot == "picker" {
					m.roleEdit = roleEditor{open: true, role: *m.role("tester")}
				}
				tt := ui.NewTesterWith(func() {
					c := ui.Current()
					i18n.Bind(c, testCatalog)
					theme.Apply(c, "", mode)
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(24), style.Dynamic(func() style.Attr { return style.Background(theme.Of(c).Background) })).Children(func() { m.render(c, true) })
				}, 820, 760, ui.TesterOptions{Dark: mode == theme.Dark, Preferences: ui.Preferences{ReduceTransparency: true}})
				t.Cleanup(tt.Close)
				tt.SetLocale("en")
				tt.SetScale(2)
				settle(tt)
				if shot == "picker" {
					click(t, tt, en("role_avatar"))
					if grid := cells(tt); len(grid) > 3 {
						cell := grid[3]
						tt.MoveTo(ui.Point{X: cell.Bounds.X + cell.Bounds.W/2, Y: cell.Bounds.Y + cell.Bounds.H/2})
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
