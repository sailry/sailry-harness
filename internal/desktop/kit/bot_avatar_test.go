package kit

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestParseBotAvatarAcceptsOnlyKnownShapesAndColors(t *testing.T) {
	for _, tc := range []struct {
		in    string
		shape string
		ok    bool
	}{
		{"bot-droid-blue", "droid", true},
		{"bot-cat-apricot", "cat", true},
		{"bot-clover-default", "clover", true},
		{"bot-dot-blue", "dot", true},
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
		if !protocol.ValidBotAvatar(a) || a != BotAvatarFor(seed) {
			t.Fatalf("BotAvatarFor(%q) = %q", seed, a)
		}
	}
}

func TestRuneglowFlatShapesAndAnimation(t *testing.T) {
	blank := uitest.New(func(c *ui.Context) { ui.Box().Style(style.Size(64)) }, 64, 64, 1, "", ui.TesterOptions{})
	t.Cleanup(blank.Close)
	blank.Frame()
	ground := blank.Image().At(0, 0)

	shapes := BotAvatarShapes()
	if len(shapes) != 21 {
		t.Fatalf("expected 21 Runeglow Flat shapes, got %d", len(shapes))
	}
	for _, shape := range shapes {
		id := BotAvatarID(shape, protocol.BotAvatarDefaultColor)
		view := uitest.New(func(c *ui.Context) {
			BotAvatarMoving(c, id, 64, BotStill)
		}, 64, 64, 1, "", ui.TesterOptions{})
		t.Cleanup(view.Close)
		view.Frame()
		img := view.Image()
		if img.At(0, 0) != ground || img.At(32, 32) == ground {
			t.Fatalf("shape %s corner %v center %v over %v", shape, img.At(0, 0), img.At(32, 32), ground)
		}
	}

	// BotStill / ReduceMotion stays static across time.
	still := uitest.New(func(c *ui.Context) {
		BotAvatarMoving(c, "bot-clover-default", 64, BotStill)
	}, 64, 64, 1, "", ui.TesterOptions{})
	t.Cleanup(still.Close)
	still.Frame()
	firstStill := bytes.Clone(still.Image().Pix)
	still.Advance(600 * time.Millisecond)
	still.Frame()
	if !bytes.Equal(firstStill, still.Image().Pix) {
		t.Error("BotStill changed across frames")
	}

	// BotWorking animates dynamically across frames.
	moving := uitest.New(func(c *ui.Context) {
		BotAvatarMoving(c, "bot-clover-default", 64, BotWorking)
	}, 64, 64, 1, "", ui.TesterOptions{})
	t.Cleanup(moving.Close)
	moving.Frame()
	firstMoving := bytes.Clone(moving.Image().Pix)
	for range 12 {
		moving.Advance(40 * time.Millisecond)
		moving.Frame()
	}
	if bytes.Equal(firstMoving, moving.Image().Pix) {
		t.Error("BotWorking did not animate across frames")
	}

	// BotAvatarCustom supports custom hex color, mouth face, and sleeping state.
	custom := uitest.New(func(c *ui.Context) {
		BotAvatarCustom(c, BotAvatarOptions{
			Shape:  "hexagon",
			Color:  "#ff6b6b",
			Face:   BotFaceMouth,
			State:  BotStateSleeping,
			Size:   64,
			Paused: true,
		})
	}, 64, 64, 1, "", ui.TesterOptions{})
	t.Cleanup(custom.Close)
	custom.Frame()
	if custom.Image().At(32, 32) == ground {
		t.Error("BotAvatarCustom rendered empty center")
	}
}

func TestStoredBotAndLegacyRolePortraits(t *testing.T) {
	for _, shape := range BotAvatarShapes() {
		for _, color := range BotAvatarColors() {
			id := BotAvatarID(shape, color)
			if !protocol.ValidBotAvatar(id) {
				t.Fatalf("unrecognized bot avatar %s", id)
			}
		}
	}
	picture := func(draw func(c *ui.Context)) []byte {
		tt := uitest.New(draw, 64, 64, 1, "", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true}})
		defer tt.Close()
		tt.Frame()
		return bytes.Clone(tt.Image().Pix)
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

func TestChildAvatarStateRunningAndMuted(t *testing.T) {
	render := func(draw func(c *ui.Context)) []byte {
		tt := uitest.New(func(c *ui.Context) {
			theme.Apply(c, "", theme.Dark)
			draw(c)
		}, 64, 64, 1, "", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true}})
		defer tt.Close()
		tt.Frame()
		return append([]byte(nil), tt.Image().Pix...)
	}
	maxChroma := func(pix []byte) int {
		best := 0
		for i := 0; i+3 < len(pix); i += 4 {
			if pix[i+3] == 0 {
				continue
			}
			r, g, b := int(pix[i]), int(pix[i+1]), int(pix[i+2])
			hi := max(r, max(g, b))
			lo := min(r, min(g, b))
			if d := hi - lo; d > best {
				best = d
			}
		}
		return best
	}

	running := render(func(c *ui.Context) { ChildAvatarState(c, "child-1", "bot-flower-green", 64, true) })
	wantRunning := render(func(c *ui.Context) { ChildAvatar(c, "child-1", "bot-flower-green", 64) })
	if !bytes.Equal(running, wantRunning) {
		t.Fatal("running ChildAvatarState should match ChildAvatar pixel-for-pixel")
	}
	if chroma := maxChroma(running); chroma <= 40 {
		t.Fatalf("expected running bot avatar to be chromatic, maxChroma=%d", chroma)
	}

	muted := render(func(c *ui.Context) { ChildAvatarState(c, "child-1", "bot-flower-green", 64, false) })
	if bytes.Equal(muted, running) {
		t.Fatal("inactive ChildAvatarState should differ from running colored avatar")
	}
	if chroma := maxChroma(muted); chroma > 25 {
		t.Fatalf("expected inactive bot avatar to be neutral gray (<=25 including dark ink), maxChroma=%d", chroma)
	}

	bauhausRunning := render(func(c *ui.Context) { ChildAvatarState(c, "child-2", "", 64, true) })
	bauhausMuted := render(func(c *ui.Context) { ChildAvatarState(c, "child-2", "", 64, false) })
	if bytes.Equal(bauhausMuted, bauhausRunning) {
		t.Fatal("inactive Bauhaus ChildAvatarState should differ from running colored avatar")
	}
	if chroma := maxChroma(bauhausMuted); chroma > 2 {
		t.Fatalf("expected inactive Bauhaus avatar to be grayscale, maxChroma=%d", chroma)
	}
}

func TestSmallIdleAvatarOnlyAnimatesOnHover(t *testing.T) {
	motion := ui.NewSignal(BotIdle)
	view := uitest.New(func(c *ui.Context) {
		ui.DynamicOn(motion.Get, func(m BotMotion) { BotAvatarMoving(c, "bot-clover-default", 24, m) })
	}, 120, 80, 1, "", ui.TesterOptions{})
	t.Cleanup(view.Close)
	check := func(animate bool) {
		t.Helper()
		view.Frame()
		before := view.Stats().Frames
		view.Advance(100 * time.Millisecond)
		// RepaintAfter wakes through a timer on the next paced tick.
		// Verify both the pending tick and actual paints during the interval.
		if pending, painted := motionDue(view), view.Stats().Frames > before; pending != animate || painted != animate {
			t.Fatalf("motion=%v pending=%v painted=%v, want %v", motion.Peek(), pending, painted, animate)
		}
	}
	view.MoveTo(ui.Point{X: 100, Y: 70})
	check(false)
	view.MoveTo(ui.Point{X: 12, Y: 12})
	check(true)
	view.SetWindowActive(false)
	view.Advance(200 * time.Millisecond)
	check(false)
	view.SetWindowActive(true)
	check(true)
	view.MoveTo(ui.Point{X: 100, Y: 70})
	check(false)
	motion.Set(BotWorking)
	check(true)
	motion.Set(BotUnread)
	check(true)
}
