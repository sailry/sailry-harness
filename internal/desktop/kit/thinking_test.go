package kit

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/loading"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestStationaryThinkingMarkMatchesPausedPulse(t *testing.T) {
	const size = 24
	paused := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Row().Style(style.Background(style.RGB(0, 0, 0))).Children(func() {
			Indicator(c, Breathing, size)
			ui.Dynamic(func() {
				loading.Pulse(loading.Options{Size: size, Color: theme.Of(c).MutedForeground, Paused: paused.Get})
			})
		})
	}, 2*size, size)
	defer tt.Close()
	tt.Frame()
	for _, reduced := range []bool{false, true} {
		tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
		tt.Frame()
		img := tt.Image()
		for y := range size {
			for x := range size {
				actual, reference := img.RGBAAt(x, y), img.RGBAAt(x+size, y)
				if actual != reference || x == size/2 && y == size/2 && reference.R == 0 {
					t.Fatalf("reduced=%v pulse at %d,%d: got %v, want %v", reduced, x, y, actual, reference)
				}
			}
		}
	}
}

func TestStationaryThinkingMark(t *testing.T) {
	var window *ui.Context
	tt := ui.NewTester(func() {
		window = ui.Current()
		theme.Apply(window, "", theme.Light)
		ui.Row().Children(func() {
			Indicator(window, Breathing, 16).Label("Thinking")
			Indicator(window, Breathing, 0).Label("Default")
		})
	}, 128, 64)
	defer tt.Close()
	tt.Frame()
	for label, size := range map[string]float32{"Thinking": 16, "Default": loading.DefaultSize} {
		if item, ok := tt.AccessByRole(ui.RoleProgress, label); !ok || item.Bounds.W != size || item.Bounds.H != size {
			t.Fatalf("%s: want progress mark of size %v, got %+v", label, size, item)
		}
	}
	light := bytes.Clone(tt.Image().Pix)
	tt.Advance(time.Second)
	if motionDue(tt) || !bytes.Equal(light, tt.Image().Pix) {
		t.Fatal("stationary mark animated or scheduled work")
	}
	theme.Apply(window, "", theme.Dark)
	tt.Frame()
	if bytes.Equal(light, tt.Image().Pix) {
		t.Fatal("stationary mark did not follow the palette")
	}
	if len(tt.Untracked())+len(tt.OwnedWrites())+len(tt.StoreWrites())+len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked=%v owned=%v store=%v static=%v", tt.Untracked(), tt.OwnedWrites(), tt.StoreWrites(), tt.StaticEffects())
	}
}
