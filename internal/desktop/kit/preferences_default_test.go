//go:build !mygo1

package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPreferencesFollowWindow(t *testing.T) {
	p := Preferences{ToastSeconds: 3, MessageTextSize: 18}
	var duration time.Duration
	var size float32
	a := ui.NewTester(func(c *ui.Context) {
		SetPreferences(c, p)
		child := c.Key("child")
		duration, size = ToastDuration(child), MessageTextSize(child)
	}, 300, 150)
	b := ui.NewTester(func(c *ui.Context) {
		if ToastDuration(c) != 5*time.Second || MessageTextSize(c) != RowFont {
			t.Error("another window changed the default preferences")
		}
	}, 300, 150)
	a.Frame()
	b.Frame()
	if duration != 3*time.Second || size != 18 {
		t.Fatalf("child preferences: %v / %g", duration, size)
	}
	p = Preferences{}
	a.Frame()
	if duration != 5*time.Second || size != RowFont {
		t.Fatalf("reset preferences: %v / %g", duration, size)
	}
}
