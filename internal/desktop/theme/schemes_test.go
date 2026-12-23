package theme

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/style"
)

func TestColorSchemesLightAndDarkPalettes(t *testing.T) {
	schemes := ColorSchemes()
	if len(schemes) != 16 {
		t.Fatalf("expected 16 color schemes, got %d", len(schemes))
	}
	if !ValidColorScheme("") || !ValidColorScheme("ocean") || !ValidColorScheme("catppuccin") || !ValidColorScheme("gruvbox") || !ValidColorScheme("dracula") || !ValidColorScheme("github") {
		t.Fatal("ValidColorScheme rejected built-in schemes")
	}
	if ValidColorScheme("nonexistent-scheme") {
		t.Fatal("ValidColorScheme accepted unknown scheme")
	}
	seenPrimaryLight := map[style.Color]string{}
	for _, sc := range schemes {
		if sc.LabelKey == "" {
			t.Fatalf("scheme %q missing LabelKey", sc.ID)
		}
		light := SchemeLook(sc.ID, false)
		dark := SchemeLook(sc.ID, true)
		if light == nil || dark == nil {
			t.Fatalf("scheme %q returned nil palette", sc.ID)
		}
		if light.Dark || !dark.Dark {
			t.Fatalf("scheme %q dark flag mismatch: light=%v dark=%v", sc.ID, light.Dark, dark.Dark)
		}
		if light.Background == dark.Background {
			t.Fatalf("scheme %q light and dark backgrounds are identical", sc.ID)
		}
		if sc.ID != "" && light.Primary == SchemeLook("", false).Primary {
			t.Fatalf("scheme %q did not customize light primary color", sc.ID)
		}
		seenPrimaryLight[light.Primary] = sc.ID
	}
	if len(seenPrimaryLight) < 7 {
		t.Fatalf("expected distinct primary colors across schemes, got %d unique", len(seenPrimaryLight))
	}
}

func TestColorSchemeWorkspaceDepth(t *testing.T) {
	for _, dark := range []bool{false, true} {
		minimum := 1.06
		if dark {
			minimum = 1.14
		}
		for _, scheme := range ColorSchemes() {
			p := SchemeLook(scheme.ID, dark)
			// The window band must recede even without vibrancy or a rim.
			if p.Background != p.Sidebar || contrast(p.Background, white) >= contrast(p.TitleBar, white) || contrast(p.Background, p.TitleBar) < minimum {
				t.Errorf("%q dark=%v: band %v, pane %v, frost base %v", scheme.ID, dark, p.TitleBar, p.Sidebar, p.Background)
			}
			if contrast(p.Foreground, p.Background) < 4.5 || contrast(p.MutedForeground, p.Background) < 4.5 ||
				contrast(p.SecondaryInk(), p.Background) < 3 || contrast(p.HeadingInk(), p.Background) <= contrast(p.SecondaryInk(), p.Background) {
				t.Errorf("%q dark=%v: indistinct text tiers on %v", scheme.ID, dark, p.Background)
			}
		}
	}
}

func TestApplyWithScheme(t *testing.T) {
	var gotDark bool
	var gotPrimary style.Color
	testThemeWindow(t, func(c *ui.Context) {
		ApplyWithScheme(c, "", "catppuccin", Dark)
		ui.Effect(func() {
			p := Of(c)
			gotDark = p.Dark
			gotPrimary = p.Primary
		})
	})
	want := SchemeLook("catppuccin", true)
	if !gotDark || gotPrimary != want.Primary {
		t.Fatalf("ApplyWithScheme got dark=%v primary=%v, want dark=true primary=%v", gotDark, gotPrimary, want.Primary)
	}
}

func TestCustomBackgroundImportAndClear(t *testing.T) {
	if !ValidCustomBackgroundFile("custom-123456.png") || !ValidCustomBackgroundFile("bg.webp") {
		t.Fatal("ValidCustomBackgroundFile rejected valid filenames")
	}
	for _, bad := range []string{"", "../a.png", "a/b.png", "a.svg", "a.txt"} {
		if ValidCustomBackgroundFile(bad) {
			t.Fatalf("ValidCustomBackgroundFile accepted %q", bad)
		}
	}
	norm := (CustomBackground{Dim: 2.0, Opacity: 0}).Normalized()
	if norm.Dim != 0.85 || norm.Opacity != 1.0 {
		t.Fatalf("Normalized() = %+v, want Dim=0.85 Opacity=1.0", norm)
	}

	dir := t.TempDir()
	defer ClearCustomBackground(dir)

	makePNG := func(name string, fill color.RGBA) string {
		img := image.NewRGBA(image.Rect(0, 0, 16, 10))
		for y := range 10 {
			for x := range 16 {
				img.SetRGBA(x, y, fill)
			}
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	src1 := makePNG("first.png", color.RGBA{R: 30, G: 90, B: 200, A: 255})
	src2 := makePNG("second.png", color.RGBA{R: 200, G: 80, B: 40, A: 255})

	name1, err := ImportCustomBackground(context.Background(), dir, src1)
	if err != nil || !ValidCustomBackgroundFile(name1) {
		t.Fatalf("ImportCustomBackground(first) = %q, %v", name1, err)
	}
	if bmp := CustomBackgroundBitmap(name1); bmp == nil {
		t.Fatal("expected cached bitmap immediately after import")
	}

	name2, err := ImportCustomBackground(context.Background(), dir, src2)
	if err != nil || name2 == name1 {
		t.Fatalf("ImportCustomBackground(second) = %q, %v", name2, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "backgrounds", name1)); !os.IsNotExist(err) {
		t.Fatalf("expected previous background %q to be cleaned up", name1)
	}

	ClearCustomBackground(dir)
	if bmp := CustomBackgroundBitmap(name2); bmp != nil {
		t.Fatal("expected nil bitmap after ClearCustomBackground")
	}
	if _, err := os.Stat(filepath.Join(dir, "backgrounds", name2)); !os.IsNotExist(err) {
		t.Fatalf("expected cleared background %q to be deleted", name2)
	}
}
