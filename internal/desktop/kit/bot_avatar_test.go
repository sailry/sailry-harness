package kit

import (
	"bytes"
	"github.com/sailry/sailry-harness/internal/protocol"
	"testing"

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
		if _, _, ok := ParseBotAvatar(a); !ok || a != BotAvatarFor(seed) {
			t.Fatalf("BotAvatarFor(%q) = %q", seed, a)
		}
	}
}

func TestBotShapesParse(t *testing.T) {
	for name, s := range botShapes {
		if _, err := ui.ParsePath(s.Body); err != nil {
			t.Errorf("%s body: %v", name, err)
		}
		if s.Parts != "" {
			if _, err := ui.ParsePath(s.Parts); err != nil {
				t.Errorf("%s parts: %v", name, err)
			}
		}
	}
}

func TestBotPoseStaysInRange(t *testing.T) {
	for i := range 2000 {
		p := botPoseAt(float64(i)*0.037, 12345)
		if p.Open < 0 || p.Open > 1 || p.LookX < -3.7 || p.LookX > 3.7 || p.Y < -1.5 || p.Y > 1.5 {
			t.Fatalf("pose at %d = %+v", i, p)
		}
	}
}

func TestStoredBotAndLegacyRolePortraits(t *testing.T) {
	for _, shape := range BotAvatarShapes() {
		for _, color := range BotAvatarColors() {
			if botShapes[shape] == nil || botColors[color] == "" {
				t.Fatalf("missing portrait artwork: %s %s", shape, color)
			}
			if !protocol.ValidBotAvatar(BotAvatarID(shape, color)) {
				t.Fatalf("the Node cannot store %s in %s", shape, color)
			}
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
