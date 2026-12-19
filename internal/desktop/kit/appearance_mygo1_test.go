//go:build mygo1

package kit

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestOverviewFolderFollowsTheme(t *testing.T) {
	scheme, icon, color := ui.NewSignal("ocean"), ui.NewSignal("folder"), ui.NewSignal("none")
	tt := uitest.New(func(c *ui.Context) {
		ui.Effect(func() { theme.ApplyWithScheme(c, "", scheme.Get(), theme.Dark) })
		ui.Column().Style(style.Size(style.Fill)).Children(func() { ui.Dynamic(func() { ProjectOverviewGlyph(c, icon.Get(), color.Get()) }) })
	}, 49, 49, 2, "en", uitest.Quiet)
	t.Cleanup(tt.Close)
	capture := func() []byte { tt.Frame(); return bytes.Clone(tt.Image().Pix) }
	blue := capture()
	icon.Set("")
	color.Set("")
	if !bytes.Equal(blue, capture()) {
		t.Fatal("default appearance differs from a new project")
	}
	scheme.Set("everforest")
	green := capture()
	if bytes.Equal(blue, green) {
		t.Fatal("folder did not pick up the current theme accent")
	}
	icon.Set("folder")
	color.Set("red")
	if bytes.Equal(green, capture()) {
		t.Fatal("explicit project color lost")
	}
	icon.Set("terminal")
	if bytes.Equal(blue, capture()) {
		t.Fatal("explicit project icon lost")
	}
	scheme.Set("ocean")
	icon.Set("folder")
	color.Set("none")
	if !bytes.Equal(blue, capture()) {
		t.Fatal("switching back left a stale project appearance")
	}
}

func TestAppearancePickerSavedIndigo(t *testing.T) {
	icon, color := ui.NewSignal("folder"), ui.NewSignal("indigo")
	var trigger, indigo, red, terminal string
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		trigger, indigo = i18n.T(c, "project_appearance"), i18n.T(c, "project_color_indigo")
		red, terminal = i18n.T(c, "project_color_red"), i18n.T(c, "project_icon_terminal")
		AppearancePicker(c, icon, color, false)
	}, 500, 640, "en")
	t.Cleanup(tt.Close)
	if err := tt.Click(trigger); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if saved, ok := tt.AccessByRole(ui.RoleButton, indigo); !ok || !saved.Selected || !saved.Checked {
		t.Fatalf("saved indigo: %+v", saved)
	}
	if err := tt.Click(red); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, indigo); ok {
		t.Fatal("indigo offered after changing the saved color")
	}
	if err := tt.Click(terminal); err != nil {
		t.Fatal(err)
	}
	if icon.Peek() != "terminal" || color.Peek() != "red" {
		t.Fatalf("draft: %q %q", icon.Peek(), color.Peek())
	}
	if len(tt.OwnedWrites()) != 0 || len(tt.Untracked()) != 0 {
		t.Fatalf("owned writes %v, untracked %v", tt.OwnedWrites(), tt.Untracked())
	}
}
