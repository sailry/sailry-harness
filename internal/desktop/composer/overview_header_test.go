package composer_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestOverviewHeaderStatic(t *testing.T) {
	uitest.Parallel(t)
	for _, kind := range []composer.OverviewKind{composer.OverviewProject, composer.OverviewBot, composer.OverviewGroup} {
		for _, reduce := range []bool{false, true} {
			testStaticOverview(t, kind, reduce)
		}
	}
}

func testStaticOverview(t *testing.T, kind composer.OverviewKind, reduce bool) {
	t.Helper()
	builds := 0
	offscreen := ui.NewSignal(false)
	tt := uitest.New(func(c *ui.Context) {
		builds++
		theme.Apply(c, "", theme.Light)
		ui.Dynamic(func() {
			ui.Column().Style(style.Size(style.Fill), style.Overflow(style.Clip), style.Background(theme.Of(c).Background)).Children(func() {
				ui.Show(offscreen, func() {
					ui.Box().Style(style.Height(130), style.Shrink(0))
				})
				composer.OverviewHeader(c, "Title", "Session", kind, func() { ui.Box().Style(style.Size(40)) }, nil, nil)
			})
		})
	}, 320, 110, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduce, ReduceTransparency: true}})
	initial := bytes.Clone(tt.Image().Pix)
	before, ok := tt.Find("Title")
	if kind == composer.OverviewProject {
		desc, exists := tt.Find("Session")
		if !exists || desc.Y < before.Y+before.H || desc.X != before.X {
			t.Fatalf("project identity: %v / %v", before, desc)
		}
	} else if tt.HasText("Session") {
		t.Fatal("contact exposed a duplicate caption")
	}
	builds = 0
	tt.Advance(2 * time.Second)
	after, _ := tt.Find("Title")
	if !ok || before != after || builds != 0 || !bytes.Equal(initial, tt.Image().Pix) || tt.FrameRequested() {
		t.Fatalf("reduce=%v title=%v -> %v builds=%d unchanged=%v pending=%v", reduce, before, after, builds, bytes.Equal(initial, tt.Image().Pix), tt.FrameRequested())
	}
	tt.SetWindowActive(false)
	tt.Frame()
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		t.Fatal("inactive header requested a repaint")
	}
	tt.SetWindowActive(true)
	offscreen.Set(true)
	tt.Frame()
	tt.Advance(time.Second)
	if tt.FrameRequested() {
		t.Fatal("offscreen header requested a repaint")
	}
}
