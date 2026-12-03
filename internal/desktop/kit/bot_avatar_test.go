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

func TestOneWorksPortraitsAreStillGalleryCards(t *testing.T) {
	blank := ui.NewTesterWith(func(c *ui.Context) { ui.Box(c).Size(64, 64) }, 64, 64, ui.TesterOptions{})
	blank.Frame()
	ground := blank.Image().At(0, 0)
	all := portraits.Choices()
	for _, preset := range all {
		still := stillPortrait(preset.ID)
		if w, h := still.Size(); w != 512 || h != 512 {
			t.Fatalf("%s card %d by %d", preset.ID, w, h)
		}
		view := ui.NewTesterWith(func(c *ui.Context) { BotAvatar(c, preset.ID, 64) }, 64, 64, ui.TesterOptions{})
		view.Frame()
		img := view.Image()
		// The circle leaves the corner to the page and the card covers its
		// center.
		if img.At(0, 0) != ground || img.At(32, 32) == ground {
			t.Fatalf("%s corner %v center %v over %v", preset.ID, img.At(0, 0), img.At(32, 32), ground)
		}
	}
	for _, motion := range []BotMotion{BotStill, BotIdle} {
		tt := ui.NewTesterWith(func(c *ui.Context) { BotAvatarMoving(c, "ow-fox-orange", 64, motion) }, 64, 64, ui.TesterOptions{})
		tt.Frame()
		first := bytes.Clone(tt.Image().Pix)
		tt.Advance(1600 * time.Millisecond)
		tt.Frame()
		if !bytes.Equal(first, tt.Image().Pix) {
			t.Errorf("motion %v changes the portrait", motion)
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
		{"avatar-fox", func(c *ui.Context) { BotAvatar(c, BotAvatarFor("fox"), 64) }},
	} {
		want := picture(tc.want)
		got := picture(func(c *ui.Context) { RoleAvatar(c, "owner", tc.icon, 64) })
		if !bytes.Equal(got, want) {
			t.Errorf("portrait differs for %q", tc.icon)
		}
		if tc.icon == "" {
			continue
		}
		if mark := picture(func(c *ui.Context) { ChildAvatar(c, "owner", tc.icon, 64) }); !bytes.Equal(mark, want) {
			t.Errorf("a subagent's portrait differs for %q", tc.icon)
		}
	}
	// A subagent without a Bot shows its generated mark, not a portrait.
	mark := picture(func(c *ui.Context) { ChildAvatar(c, "owner", "", 64) })
	if want := picture(func(c *ui.Context) { BauhausAvatar(c, "child:owner", 64) }); !bytes.Equal(mark, want) {
		t.Error("a subagent without a Bot does not show its generated mark")
	}
}
