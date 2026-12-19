package icons

import (
	"bytes"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/style"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// An avatar's seed always draws the same picture, a random one included;
// an icon that names no seed draws none.
func TestAvatar(t *testing.T) {
	for range 8 {
		avatar := RandomAvatar()
		if _, ok := protocol.RoleAvatarSeed(avatar); !ok || Avatar(avatar) == nil || Avatar(avatar).Body.A != 255 {
			t.Fatalf("random avatar %q: no picture or body color", avatar)
		}
	}
	picture := Avatar("avatar-fox")
	checkAvatarPixels(t, picture.Face, picture.Body, style.RGB(255, 255, 255))
	fox := picture.Face.Image(64, 64, nil)
	avatars.Lock()
	avatars.pictures = nil
	avatars.Unlock()
	again := Avatar("avatar-fox").Face.Image(64, 64, nil)
	if !bytes.Equal(fox.Pix, again.Pix) {
		t.Error("avatar-fox draws differently the second time")
	}
	if bytes.Equal(fox.Pix, Avatar("avatar-owl").Face.Image(64, 64, nil).Pix) {
		t.Error("two seeds draw the same picture")
	}
	for _, icon := range []string{"avatar-", "avatar-Fox", "fox", "code", ""} {
		if Avatar(icon) != nil {
			t.Errorf("%q has a picture", icon)
		}
	}
}

func TestTeamAvatar(t *testing.T) {
	picked := TeamAvatar("avatar-fox")
	fallback := DefaultTeamAvatar("fox")
	if picked == nil || fallback == nil || TeamAvatar("code") != nil {
		t.Fatal("team avatar did not resolve its seed")
	}
	checkAvatarPixels(t, picked.Face, picked.Body, style.Color{})
	checkAvatarPixels(t, fallback.Face, fallback.Body, style.Color{})
	pixels := picked.Face.Image(64, 64, nil).Pix
	if picked.Body != fallback.Body || !bytes.Equal(pixels, fallback.Face.Image(64, 64, nil).Pix) {
		t.Error("the selected and default team avatars disagree for the same seed")
	}
	if bytes.Equal(pixels, Avatar("avatar-fox").Face.Image(64, 64, nil).Pix) {
		t.Error("team and role avatars share a style")
	}
}

func TestPresetFaces(t *testing.T) {
	white, dark := style.Hex("#ffffff"), style.Hex("#0f172a")
	for _, f := range []struct {
		name    string
		old     func() *ui.SVG
		colored func(style.Color) *ui.SVG
	}{
		{"default", DefaultFace, DefaultFaceWithColor},
		{"lead", LeadFace, LeadFaceWithColor},
	} {
		t.Run(f.name, func(t *testing.T) {
			checkAvatarPixels(t, f.old(), white, dark)
			lightBody, darkBody := style.Hex("#ffd0a2"), style.Hex("#3659a0")
			lightFace := f.colored(lightBody.Alpha(0.3))
			if lightFace != f.colored(lightBody) {
				t.Error("the same RGB did not reuse the cached face")
			}
			checkAvatarPixels(t, lightFace, lightBody, dark)
			checkAvatarPixels(t, f.colored(darkBody), darkBody, white)
		})
	}
}

// The unpainted canvas should show Kit's tile; the solid pixels should
// match the advertised body, with eye ink only where requested.
func checkAvatarPixels(t *testing.T, face *ui.SVG, body, ink style.Color) {
	t.Helper()
	if face == nil || body.A != 255 {
		t.Fatal("avatar has no face or opaque body color")
	}
	const size = 96
	img := face.Image(size, size, nil)
	if corner := img.RGBAAt(2, 2); corner.A != 0 {
		t.Errorf("avatar fills its corner: %v", corner)
	}
	wantBody := color.RGBA{R: body.R, G: body.G, B: body.B, A: body.A}
	wantInk := color.RGBA{R: ink.R, G: ink.G, B: ink.B, A: ink.A}
	var bodies, eyes int
	for y := range size {
		for x := range size {
			px := img.RGBAAt(x, y)
			switch {
			case px == wantBody:
				bodies++
			case ink.A != 0 && px == wantInk:
				eyes++
			case ink.A == 0 && px.A == 255:
				t.Fatalf("team foreground at (%d,%d) = %v, want %v", x, y, px, wantBody)
			}
		}
	}
	if bodies == 0 || (ink.A != 0 && (eyes == 0 || eyes >= bodies)) {
		t.Errorf("avatar has %d body pixels, %d eye pixels", bodies, eyes)
	}
}
