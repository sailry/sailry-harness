package plugins

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestNativeStatusRingMotion(t *testing.T) {
	var binding NativeBinding
	props := map[string]json.RawMessage{"running": json.RawMessage("true"), "color": json.RawMessage(`"#4488cc"`)}
	builds := 0
	tt := uitest.New(func(c *ui.Context) {
		ui.Dynamic(func() {
			builds++
			binding.renderStatusRing(c, props)
		})
	}, 32, 32, 1, "", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	check := func(want int) {
		t.Helper()
		tt.Advance(time.Second)
		before := tt.Stats().Frames
		tt.Advance(time.Second - 16*time.Millisecond)
		n := tt.Stats().Frames - before
		if builds != 1 || n > want || n < want-1 {
			t.Fatalf("builds=%d, paints=%d, want one build and %d paints/s", builds, n, want)
		}
	}
	check(30)
	tt.SetWindowActive(false)
	check(10)
	tt.SetWindowHidden(true)
	check(0)
	tt.SetWindowHidden(false)
	tt.SetWindowActive(true)
	check(30)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	check(0)
}
