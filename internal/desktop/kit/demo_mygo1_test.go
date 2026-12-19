//go:build mygo1

package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestDemoWindowScope(t *testing.T) {
	var window *ui.Context
	tt := uitest.Fast(func(c *ui.Context) {
		window = c
		SetDemo(c, true)
		ui.Show(func() bool { return Demo(c) }, func() { ui.Text("Demo") })
	}, 200, 80, "en")
	if !tt.HasText("Demo") {
		tt.Close()
		t.Fatal("missing initial demo flag")
	}
	SetDemo(window, false)
	tt.Frame()
	if tt.HasText("Demo") {
		tt.Close()
		t.Fatal("demo flag did not update")
	}
	tt.Close()
	if windowDemo[window] != nil {
		t.Fatal("closed window retained its demo state")
	}
}
