package kit

import (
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
	for _, s := range botShapes {
		if _, err := ui.ParsePath(s.Body); err != nil {
			t.Errorf("%s body: %v", s.Name, err)
		}
		if s.Parts != "" {
			if _, err := ui.ParsePath(s.Parts); err != nil {
				t.Errorf("%s parts: %v", s.Name, err)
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
