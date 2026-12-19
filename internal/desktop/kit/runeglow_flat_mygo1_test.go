//go:build mygo1

package kit

import (
	"bytes"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Compare with always clipping to the front cap on this renderer rather
// than pinning the rasterizer's output across platforms and versions.
func TestRuneglowFaceMatchesClip(t *testing.T) {
	for _, scale := range []float32{1, 1.25, 2} {
		var reference bool
		var sim botSim
		pose := restBotPose(BotStateDefault)
		shape := "clover"
		face := BotFaceEyes
		r := ui.Rect{X: 6, Y: 5, W: 24, H: 24}
		var surface ui.Element
		view := ui.NewTesterWith(func() {
			surface = ui.Box().Style(s.Size(74, 74)).Draw(func(p *ui.Painter, _ ui.Rect) {
				mode := face
				if reference {
					mode = BotFaceNone
				}
				drawRuneglowFlat(p, r, &sim, pose, shape, s.Hex("#456789"), runeglowDarkInk, mode, 0.65, 0.35)
				if reference {
					preset := runeglowPresets[shape]
					s := float64(r.W) / 100
					k := s * preset.FaceScale
					m := affine2D{k, 0, 0, k, float64(r.X) + s*preset.FaceX, float64(r.Y) + s*preset.FaceY}
					features := buildRuneglowFace(&sim.features, pose, face, runeglowDarkInk, m, k)
					p.ClipPath(&sim.scratch, func() { features.draw(p) })
				}
			})
		}, 74, 74, ui.TesterOptions{})
		t.Cleanup(view.Close)
		view.SetScale(scale)
		for _, name := range BotAvatarShapes() {
			shape = name
			for _, size := range []float32{16, 32, 64} {
				r.W, r.H = size, size
				for j, yaw := range []float64{0, -0.22, 0.55, 1.15, 1.65} {
					pose = restBotPose(BotStateDefault)
					pose.yaw = yaw
					pose.lookX = float64(j) - 2
					face = []BotAvatarFace{BotFaceEyes, BotFaceMouth}[j%2]
					reference = true
					surface.Repaint()
					view.Frame()
					want := bytes.Clone(view.Image().Pix)
					reference = false
					surface.Repaint()
					view.Frame()
					if !bytes.Equal(want, view.Image().Pix) {
						t.Fatalf("face differs for %s size=%g scale=%g yaw=%g", shape, size, scale, yaw)
					}
				}
			}
		}
	}
}

func TestBotAvatarMotionAndPoke(t *testing.T) {
	newView := func(interactive bool) *ui.Tester {
		return ui.NewTesterWith(func() {
			c := ui.Current()
			BotAvatarCustom(c, BotAvatarOptions{Shape: "clover", Size: 48, Interactive: interactive})
		}, 48, 48, ui.TesterOptions{Now: time.Unix(1, 0), Preferences: ui.Preferences{ReduceMotion: true}})
	}
	active, control := newView(true), newView(false)
	t.Cleanup(active.Close)
	t.Cleanup(control.Close)
	rest := bytes.Clone(active.Image().Pix)
	if motionDue(active) {
		t.Fatal("reduced motion scheduled animation")
	}
	for _, v := range []*ui.Tester{active, control} {
		v.SetPreferences(ui.Preferences{})
		v.Advance(100 * time.Millisecond)
	}
	if !motionDue(active) || bytes.Equal(rest, active.Image().Pix) || !bytes.Equal(control.Image().Pix, active.Image().Pix) {
		t.Fatal("expected the same running animation before the click")
	}
	for _, v := range []*ui.Tester{active, control} {
		v.ClickAt(ui.Point{X: 24, Y: 24})
		v.Advance(550 * time.Millisecond)
	}
	if bytes.Equal(active.Image().Pix, control.Image().Pix) {
		t.Fatal("click did not trigger the jump and spin")
	}
	active.SetPreferences(ui.Preferences{ReduceMotion: true})
	active.Advance(time.Second)
	if motionDue(active) || !bytes.Equal(rest, active.Image().Pix) {
		t.Fatal("reduced motion did not restore the resting avatar")
	}
}

func TestBotFaceClipGuard(t *testing.T) {
	var eye ui.Path
	eye.MoveTo(10, 12).LineTo(15, 12)
	f := botFeatures{count: 1}
	f.paths[0] = botFeature{path: &eye, width: 4}
	const outer = "M0 0H30V30H0Z"
	for _, tc := range []struct {
		name, path string
		inside     bool
	}{
		{"interior", outer, true},
		{"outside", "M40 0H70V30H40Z", false},
		{"stroke", "M9 0H30V30H9Z", false},
		{"antialias", "M7 0H30V30H7Z", false},
		{"hole", outer + "M4 4V22H22V4Z", false},
		{"notch", "M0 0H12V13H13V0H30V30H0Z", false},
		{"curve", "M0 0C12 16 13 16 30 0V30H0Z", false},
	} {
		if got := f.inside(parseSVGPath(tc.path), affine2D{1, 0, 0, 1}, 1); got != tc.inside {
			t.Errorf("%s: inside = %v, want %v", tc.name, got, tc.inside)
		}
	}
}

func TestRuneglowPartialClip(t *testing.T) {
	// A hop can remain visible even when the layout box is fully clipped.
	var sim botSim
	pose := restBotPose(BotStateWorking)
	pose.y, pose.yaw = -26, 0.44
	paint := func(clip bool) []byte {
		view := ui.NewTesterWith(func() {
			ui.Box().Style(s.Size(64, 64)).Draw(func(p *ui.Painter, _ ui.Rect) {
				draw := func() {
					drawRuneglowFlat(p, ui.Rect{X: 8, Y: 22, W: 40, H: 40}, &sim, pose, "mech", s.Hex("#456789"), runeglowDarkInk, BotFaceEyes, 0.65, 0.35)
				}
				if clip {
					p.Clip(ui.Rect{W: 64, H: 22}, 0, draw)
				} else {
					draw()
				}
			})
		}, 64, 64, ui.TesterOptions{})
		defer view.Close()
		img := view.Image()
		return bytes.Clone(img.Pix[:22*img.Stride])
	}
	if !bytes.Equal(paint(false), paint(true)) {
		t.Error("clipping the box lost visible antenna pixels")
	}
}

// Repaint forces the paused and repeated drawing paths through the renderer.
// Advance runs the refreshes due in one nominal 30 Hz interval.
func BenchmarkBotAvatarCustom(b *testing.B) {
	for _, tc := range []struct {
		name string
		opts BotAvatarOptions
		step time.Duration
	}{
		{"Paused", BotAvatarOptions{Shape: "clover", Size: 24, Paused: true}, 0},
		{"Repeat", BotAvatarOptions{Shape: "clover", Size: 24}, 0},
		{"Idle", BotAvatarOptions{Shape: "clover", Size: 24}, time.Second / 30},
		{"Working", BotAvatarOptions{Shape: "clover", Size: 24, State: BotStateWorking}, time.Second / 30},
		{"Mouth", BotAvatarOptions{Shape: "cat", Size: 32, Face: BotFaceMouth}, time.Second / 30},
		{"Parts", BotAvatarOptions{Shape: "mech", Size: 32, State: BotStateWorking}, time.Second / 30},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var paints int
			var avatar ui.Element
			view := ui.NewTesterWith(func() {
				c := ui.Current()
				avatar = BotAvatarCustom(c, tc.opts).DrawOver(func(p *ui.Painter, _ ui.Rect) {
					paints++
					if !tc.opts.Paused {
						p.AnimationFrameRate(30)
					}
				})
			}, tc.opts.Size, tc.opts.Size, ui.TesterOptions{Now: time.Unix(1, 0)})
			b.Cleanup(view.Close)
			view.SetScale(2)
			view.Frame()
			paints = 0
			b.ReportAllocs()
			for b.Loop() {
				if tc.step == 0 {
					avatar.Repaint()
					view.Frame()
				} else {
					view.Advance(tc.step - testerFrame)
				}
			}
			b.ReportMetric(float64(paints)/float64(b.N), "paints/op")
		})
	}
}

func TestWorkingAvatarFollowsWindowVisibility(t *testing.T) {
	tt := ui.NewTester(func() {
		c := ui.Current()
		BotAvatarCustom(c, BotAvatarOptions{Shape: "clover", Size: 24, State: BotStateWorking})
	}, 60, 60)
	t.Cleanup(tt.Close)
	tt.SetWindowActive(false)
	for _, hidden := range []bool{false, true, false} {
		tt.SetWindowHidden(hidden)
		tt.Advance(100 * time.Millisecond)
		if motionDue(tt) == hidden {
			t.Fatalf("hidden=%v pending=%v", hidden, motionDue(tt))
		}
	}
}

func TestBotRestPathsMatchDirectDrawing(t *testing.T) {
	var direct botSim
	cached := botSim{rest: &botRestPaths{}}
	sim := &direct
	var rect ui.Rect
	var shape string
	var pose botPose
	var surface ui.Element
	view := ui.NewTester(func() {
		surface = ui.Box().Style(s.Size(s.Fill), s.Background(s.Hex("#403624"))).Draw(func(p *ui.Painter, _ ui.Rect) {
			drawRuneglowFlat(p, rect, sim, pose, shape, s.Hex("#456789"), runeglowDarkInk, BotFaceEyes, 0.65, 0.35)
		})
	}, 60, 60)
	t.Cleanup(view.Close)
	for _, scale := range []float32{1, 1.25, 2} {
		view.SetScale(scale)
		for _, name := range BotAvatarShapes() {
			shape = name
			for _, box := range []ui.Rect{{X: -2, Y: 4, W: 16, H: 16}, {X: 9.25, Y: 3.5, W: 40, H: 40}} {
				rect = box
				for _, state := range []BotAvatarState{BotStateDefault, BotStateWorking, BotStateDefault} {
					pose = restBotPose(state)
					sim = &direct
					surface.Repaint()
					view.Frame()
					want := bytes.Clone(view.Image().Pix)
					sim = &cached
					surface.Repaint()
					view.Frame()
					if !bytes.Equal(want, view.Image().Pix) {
						t.Fatalf("cached avatar differs for %s at scale=%g, rect=%v, state=%s", name, scale, rect, state)
					}
				}
			}
		}
	}
}
