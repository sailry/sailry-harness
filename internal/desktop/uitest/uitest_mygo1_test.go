//go:build mygo1

package uitest

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFastWindowLifetime(t *testing.T) {
	label := ui.NewSignal("before")
	var mounts, cleanups, updates int
	t.Run("window", func(t *testing.T) {
		tt := Fast(func(c *ui.Context) {
			mounts++
			if c != ui.Current() || c.Scale().Peek() != Scale || c.Locale() != "zh-CN" || c.Size().Peek() != (ui.Size{Width: 320, Height: 200}) {
				t.Errorf("mount: current=%v scale=%v locale=%q size=%v", c == ui.Current(), c.Scale().Peek(), c.Locale(), c.Size().Peek())
			}
			ui.OnCleanup(func() { cleanups++ })
			ui.Text(func() string {
				updates++
				return label.Get()
			})
		}, 320, 200, "zh-CN")
		t.Cleanup(tt.Close)
		if !tt.HasText("before") {
			t.Fatalf("first frame: %v", tt.Texts())
		}
		label.Set("after")
		tt.Frame()
		tt.Resize(400, 300)
		if !tt.HasText("after") || mounts != 1 || cleanups != 0 {
			t.Fatalf("updated frame: %v, mounts=%d cleanups=%d", tt.Texts(), mounts, cleanups)
		}
	})
	before := updates
	label.Set("closed")
	ui.Flush()
	if cleanups != 1 || updates != before {
		t.Fatalf("after close: cleanups=%d, binding ran %d more times", cleanups, updates-before)
	}
}

func TestNewDefaultScale(t *testing.T) {
	tt := New(func(c *ui.Context) {
		if c.Scale().Peek() != 1 || c.Locale() != "" {
			t.Errorf("mount: scale=%v locale=%q", c.Scale().Peek(), c.Locale())
		}
		ui.Text("ready")
	}, 120, 80, 0, "", Quiet)
	t.Cleanup(tt.Close)
	if !tt.HasText("ready") {
		t.Fatalf("first frame: %v", tt.Texts())
	}
}
