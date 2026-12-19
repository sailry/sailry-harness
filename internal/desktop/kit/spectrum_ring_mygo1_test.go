//go:build mygo1

package kit

import (
	"bytes"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestSpectrumRingRepaintsWithoutBuilding(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		builds := 0
		offscreen := ui.NewSignal(false)
		tt := uitest.New(func(c *ui.Context) {
			builds++
			ui.Column().Style(s.Size(s.Fill), s.Overflow(s.Clip)).Children(func() {
				ui.Show(offscreen.Get, func() {
					ui.Box().Style(s.Height(100), s.Shrink(0))
				})
				SpectrumRing(c, "running", 16, 1.5, 900*time.Millisecond, false)
			})
		}, 80, 60, 2, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduce, ReduceTransparency: true}})
		t.Cleanup(tt.Close)
		check := func(state string, visible bool) {
			t.Helper()
			initial := bytes.Clone(tt.Image().Pix)
			builds = 0
			tt.Advance(250 * time.Millisecond)
			changed := !bytes.Equal(initial, tt.Image().Pix)
			wantMotion := visible && !reduce
			if builds != 0 || changed != wantMotion || motionDue(tt) != wantMotion {
				t.Fatalf("%s: reduce=%v builds=%d changed=%v pending=%v", state, reduce, builds, changed, motionDue(tt))
			}
		}
		check("active", true)
		tt.SetWindowActive(false)
		check("inactive", true)
		tt.SetWindowHidden(true)
		check("hidden", false)
		tt.SetWindowHidden(false)
		check("shown while inactive", true)
		offscreen.Set(true)
		tt.Frame()
		check("offscreen", false)
	}
}
