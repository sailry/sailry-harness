package kit

import (
	"bytes"
	"github.com/sailry/sailry-harness/internal/portraits"
	"github.com/sailry/sailry-harness/internal/protocol"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestParseBotAvatarAcceptsOnlyKnownShapesAndColors(t *testing.T) {
	for _, tc := range []struct {
		in    string
		shape string
		ok    bool
	}{
		{"bot-droid-blue", "droid", true},
		{"bot-cat-apricot", "cat", true},
		{"bot-dot-blue", "", false},
		{"bot-droid-black", "", false},
		{"avatar-abc", "", false},
		{"", "", false},
	} {
		shape, _, ok := ParseBotAvatar(tc.in)
		if ok != tc.ok || shape != tc.shape {
			t.Errorf("ParseBotAvatar(%q) = %q, %v", tc.in, shape, ok)
		}
	}
}

func TestBotAvatarForIsStableAndValid(t *testing.T) {
	for _, seed := range []string{"", "x", "avatar-k2j3h4", "bot:ops"} {
		a := BotAvatarFor(seed)
		if _, ok := portraits.Lookup(a); !ok || a != BotAvatarFor(seed) {
			t.Fatalf("BotAvatarFor(%q) = %q", seed, a)
		}
	}
}

func TestOneWorksPortraitsRenderAndRespectMotionSettings(t *testing.T) {
	frames, edge, _ := portraits.Animation()
	if frames != 12 {
		t.Fatalf("frame count %d", frames)
	}
	all := append(portraits.Choices(), resolvePortrait("ow-sailry"))
	for _, preset := range all {
		still := stillPortrait(preset.ID)
		if w, h := still.Size(); w != 256 || h != 256 {
			t.Fatalf("%s static %d by %d", preset.ID, w, h)
		}
		if w, h := readPortrait(preset.ID + "-idle").Size(); w != 4*edge || h != 3*edge {
			t.Fatalf("%s sprite %d by %d", preset.ID, w, h)
		}
		view := ui.NewTesterWith(func(c *ui.Context) { BotAvatar(c, preset.ID, 32) }, 32, 32, ui.TesterOptions{})
		view.Frame()
		if bytes.Equal(view.Image().Pix, make([]byte, 32*32*4)) {
			t.Fatal("empty portrait", preset.ID)
		}
	}
	samples := func(size int, reduced bool, motion BotMotion) ([]byte, []byte) {
		tt := ui.NewTesterWith(func(c *ui.Context) { BotAvatarMoving(c, "ow-fox-orange", float32(size), motion) }, size, size, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduced}})
		tt.Frame()
		first := bytes.Clone(tt.Image().Pix)
		tt.Advance(1600 * time.Millisecond)
		tt.Frame()
		return first, tt.Image().Pix
	}
	for _, tc := range []struct {
		size    int
		reduced bool
		motion  BotMotion
		moves   bool
	}{{16, false, BotIdle, false}, {31, false, BotIdle, false}, {32, false, BotIdle, true}, {64, true, BotIdle, false}, {64, false, BotStill, false}} {
		a, b := samples(tc.size, tc.reduced, tc.motion)
		if (!bytes.Equal(a, b)) != tc.moves {
			t.Errorf("size=%d reduced=%t motion=%v", tc.size, tc.reduced, tc.motion)
		}
	}
}

func TestStoredBotAndLegacyRolePortraits(t *testing.T) {
	for _, shape := range BotAvatarShapes() {
		for _, color := range BotAvatarColors() {
			id := BotAvatarID(shape, color)
			if !protocol.ValidBotAvatar(id) || !protocol.ValidBotAvatar(resolvePortrait(id).ID) {
				t.Fatalf("unrecognized legacy portrait %s", id)
			}
		}
	}
	for id, want := range map[string]string{"bot-droid-blue": "ow-chinchilla-gray", "bot-cat-teal": "ow-fox-orange"} {
		if got := resolvePortrait(id).ID; got != want {
			t.Errorf("legacy %s maps to %s, want %s", id, got, want)
		}
	}
	picture := func(draw func(c *ui.Context)) []byte {
		tt := ui.NewTesterWith(draw, 64, 64, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
		tt.Frame()
		return tt.Image().Pix
	}
	for _, tc := range []struct {
		icon string
		want func(*ui.Context)
	}{
		{"", func(c *ui.Context) { BotAvatar(c, protocol.BotAvatarFor("owner"), 64) }},
		{"bot-cat-teal", func(c *ui.Context) { BotAvatar(c, "bot-cat-teal", 64) }},
		{"avatar-fox", func(c *ui.Context) { BeamAvatar(c, "fox", 64) }},
	} {
		want := picture(tc.want)
		got := picture(func(c *ui.Context) { RoleAvatar(c, "owner", tc.icon, 64) })
		mark := picture(func(c *ui.Context) { RoleIdenticon(c, "owner", tc.icon, false, 64) })
		if !bytes.Equal(got, want) || !bytes.Equal(mark, want) {
			t.Errorf("portrait differs for %q", tc.icon)
		}
	}
}
