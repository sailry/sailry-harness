package settings

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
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

	tt := ui.NewTester(func(c *ui.Context) {
		theme.ApplyWithScheme(c, selectedTheme, selectedScheme, mode)
		ui.Column(c).Fill().Children(func() {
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

	clearLabel := i18n.In("en", "appearance_background_clear")
	if err := tt.Click(clearLabel); err != nil {
		t.Fatalf("click %q: %v", clearLabel, err)
	}
	tt.Frame()
	if !cleared || bg.File != "" {
		t.Fatalf("after clicking Clear: cleared=%v file=%q", cleared, bg.File)
	}
}
