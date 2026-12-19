//go:build mygo1

package kit

import (
	"fmt"
	"math"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestGeneratedMediaCoverRetainsStage(t *testing.T) {
	loading := ui.NewSignal(true)
	mounts := 0
	tt := ui.NewTester(func() {
		mounts++
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		stage := GeneratedMediaStage(c, 120, 120)
		GeneratedMediaCover(c, stage, loading.Get)
	}, 120, 120)
	t.Cleanup(tt.Close)
	tt.Advance(time.Second / 5)
	if tt.Timers() == 0 {
		t.Fatal("missing loading animation")
	}
	loading.Set(false)
	tt.Advance(mediaReveal / 2)
	if tt.Timers() == 0 {
		t.Fatal("missing reveal")
	}
	tt.Advance(mediaReveal)
	if mounts != 1 || tt.FrameRequested() || tt.Timers() != 0 {
		t.Fatalf("stage remounted or did not settle: mounts=%d timers=%d", mounts, tt.Timers())
	}
}

func TestGeneratedMediaLayout(t *testing.T) {
	for _, tc := range []struct {
		kind         string
		width, count int
		want         float32
	}{
		{"image", 720, 1, 360}, {"image", 720, 2, 355}, {"image", 720, 4, 172.5}, {"image", 320, 4, 136}, {"video", 720, 3, 233.33}, {"video", 320, 2, 176},
	} {
		t.Run(fmt.Sprint(tc), func(t *testing.T) {
			tt := ui.NewTester(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.Dark)
				ui.Column().Style(s.Size(s.Fill)).Children(func() {
					GeneratedMediaRow(c, tc.kind, tc.count, func(c *ui.Context, i int) {
						ui.Column().Style(s.Width(s.Fill), s.MinWidth(0)).Children(func() {
							frame := GeneratedMediaStage(c, 360, 360)
							GeneratedMediaPlaceholder(c, frame, nil, fmt.Sprint(i))
						})
					})
					ui.Text("footer")
				})
			}, float32(tc.width), 520)
			t.Cleanup(tt.Close)
			tt.Frame()
			tt.Frame()
			for i := range tc.count {
				x := float32(i) * (tc.want + 10)
				if x+tc.want > float32(tc.width)+1 {
					break
				}
				n, ok := tt.AccessByRole(ui.RoleImage, fmt.Sprint(i))
				if !ok || math.Abs(float64(n.Bounds.X-x)) > 1 || n.Bounds.Y != 0 || math.Abs(float64(n.Bounds.W-tc.want)) > 1 || math.Abs(float64(n.Bounds.H-tc.want)) > 1 {
					t.Fatalf("slot %d at %+v want x %.2f width %.2f", i, n.Bounds, x, tc.want)
				}
			}
			if f, ok := tt.Find("footer"); !ok || math.Abs(float64(f.Y-tc.want)) > 1 {
				t.Fatalf("row height %v want %.2f", f, tc.want)
			}
		})
	}
}
