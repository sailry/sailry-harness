package settings

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestAppearanceColorSchemesAndCustomBackground(t *testing.T) {
	selectedTheme := "some-pkg"
	selectedScheme := ""
	mode := theme.Dark
	effects := true
	surfaces := theme.DefaultSurfaces
	bg := theme.CustomBackground{File: "custom-123456.png", AutoDim: true, Dim: 0.50, Opacity: 0.90}
	cleared := false

	state := NewLive()
	state.Open(Appearance)
	state.AppearanceActions = &AppearanceActions{
		ClearBackground: func() {
			cleared = true
			bg.File = ""
		},
	}

	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.ApplyWithScheme(c, selectedTheme, selectedScheme, mode)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			Page(c, state, nil, Look{
				Live:             true,
				Theme:            &selectedTheme,
				ColorScheme:      &selectedScheme,
				Mode:             &mode,
				Effects:          &effects,
				Surfaces:         &surfaces,
				CustomBackground: &bg,
			})
		})
	}, 960, 1000)
	tt.SetLocale("en")
	tt.Frame()
	tt.Frame()

	oceanLabel := i18n.In("en", "appearance_scheme_ocean")
	if err := tt.Click(oceanLabel); err != nil {
		t.Fatalf("click %q: %v", oceanLabel, err)
	}
	tt.Frame()
	if selectedScheme != "ocean" || selectedTheme != "" {
		t.Fatalf("after choosing Ocean: scheme=%q theme=%q", selectedScheme, selectedTheme)
	}

	tt.Scroll(ui.Point{X: 450, Y: 500}, 0, 460)
	tt.Frame()
	clearLabel := i18n.In("en", "appearance_background_clear")
	if err := tt.Click(clearLabel); err != nil {
		t.Fatalf("click %q: %v", clearLabel, err)
	}
	tt.Frame()
	if !cleared || bg.File != "" {
		t.Fatalf("after clicking Clear: cleared=%v file=%q", cleared, bg.File)
	}
}

func TestSchemeTilesUsePanelWidthAndKeepTheirBounds(t *testing.T) {
	for _, mode := range []theme.Mode{theme.Light, theme.Dark} {
		width := ui.NewSignal(float32(752))
		scheme := ""
		v := uitest.Fast(func(c *ui.Context) {
			theme.ApplyWithScheme(c, "", scheme, mode)
			ui.Column().Style(style.Width(width.Get)).Children(func() {
				ui.Dynamic(func() { colorSchemes(c, Look{ColorScheme: &scheme, Mode: &mode}) })
			})
		}, 1000, 1200, "en")
		v.Frame()
		v.Frame()
		items := theme.ColorSchemes()
		tile := func(i int) ui.AccessInfo {
			t.Helper()
			name := i18n.In("en", items[i].LabelKey)
			a, ok := v.AccessByRole(ui.RoleButton, name)
			if !ok || a.Bounds.W < 135 || a.Bounds.H < 100 || !a.Selectable || a.Selected != (items[i].ID == scheme) {
				t.Fatalf("tile %q, selected %q: %+v", name, scheme, a)
			}
			return a
		}
		first, next := tile(0).Bounds, tile(1).Bounds
		if first.Y != tile(3).Bounds.Y || first.Y >= tile(4).Bounds.Y {
			t.Fatal("expected four columns at full width")
		}
		if next.X-first.X-first.W < 16 || tile(4).Bounds.Y-first.Y-first.H < 16 {
			t.Fatal("expected space between both rows and columns")
		}
		v.MoveTo(ui.Point{X: next.X + 12, Y: next.Y + 12})
		v.Frame()
		if got := tile(1).Bounds; got != next {
			t.Fatalf("hover moved tile: %v to %v", next, got)
		}
		v.ClickAt(ui.Point{X: next.X + 12, Y: next.Y + 12})
		v.Frame()
		if scheme != items[1].ID || tile(0).Bounds != first || tile(1).Bounds != next {
			t.Fatal("clicking the preview should switch schemes in place")
		}
		v.Key(0, ui.KeyTab)
		v.Key(0, ui.KeyEnter)
		v.Frame()
		if scheme != items[2].ID {
			t.Fatalf("keyboard selected %q instead of %q", scheme, items[2].ID)
		}
		v.ClickAt(ui.Point{X: first.X + 16, Y: first.Y + first.H - 18})
		v.Frame()
		if scheme != items[0].ID || tile(0).Bounds != first {
			t.Fatal("the caption should select the same tile as the preview")
		}
		width.Set(330)
		v.Frame()
		v.Frame()
		if tile(0).Bounds.Y != tile(1).Bounds.Y || tile(0).Bounds.Y >= tile(2).Bounds.Y {
			t.Fatal("narrow panel should switch to two columns regardless of window width")
		}
	}
}

func TestSchemeTileCaptionAndPreview(t *testing.T) {
	for _, mode := range []theme.Mode{theme.Dark, theme.Light} {
		scheme := "rose-pine"
		v := uitest.New(func(c *ui.Context) {
			theme.ApplyWithScheme(c, "", scheme, mode)
			ui.Dynamic(func() {
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(theme.Of(c).Background), style.Padding(24)).Children(func() {
					colorSchemes(c, Look{ColorScheme: &scheme, Mode: &mode})
				})
			})
		}, 800, 740, 1, "en", uitest.Quiet)
		v.Frame()
		v.Frame()
		screen := v.Image()
		active := theme.SchemeLook(scheme, mode == theme.Dark)
		for _, item := range theme.ColorSchemes() {
			title := i18n.In("en", item.LabelKey)
			button, ok := v.AccessByRole(ui.RoleButton, title)
			if !ok || button.Offscreen {
				t.Fatalf("missing %q", title)
			}
			b := button.Bounds
			check := func(x, y float32, want style.Color) {
				t.Helper()
				got := screen.RGBAAt(int(b.X+x), int(b.Y+y))
				if got.R != want.R || got.G != want.G || got.B != want.B {
					t.Errorf("tile %q, mode %v at %v,%v: got %v, want %v", title, mode, x, y, got, want)
				}
			}
			preview := theme.SchemeLook(item.ID, mode == theme.Dark)
			check(14, 65, preview.TitleBar)
			check(b.W/2, 49, preview.Sidebar)
			check(b.W/2, b.H-6, active.Surface.Over(active.Background))
			check(0, b.H-1, active.Background)
		}
	}
}
