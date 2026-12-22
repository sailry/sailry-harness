package conversation

import (
	"runtime"
	"testing"
	"weak"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// A steady row must not keep the whole frame that last changed its label.
// Each row can finish on a different frame in a large batch.
func TestToolRowsReleaseOldFrames(t *testing.T) {
	for _, mode := range []string{"standalone", "expanded"} {
		t.Run(mode, func(t *testing.T) {
			s := New()
			calls := ui.NewSignalFunc([]Call{{ID: "a", Label: "Alpha", Standalone: mode == "standalone"}, {ID: "b", Label: "Beta"}}, nil)
			old := weak.Make(&calls.Peek()[0])

			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				if mode == "standalone" {
					s.boundTools(c, calls.Get, true)
					return
				}
				rail := ui.Column()
				rail.Children(func() { s.toolRunBody(c, rail, calls.Get) })
			}, 720, 480, "en")
			defer tt.Close()
			tt.Frame()
			calls.Set([]Call{{ID: "a", Label: "Alpha", Standalone: mode == "standalone"}, {ID: "b", Label: "Updated"}})
			tt.Frame()
			runtime.GC()
			runtime.GC()
			if !tt.HasText("Alpha") || !tt.HasText("Updated") {
				t.Fatalf("missing calls: %v", tt.Texts())
			}
			if old.Value() != nil {
				t.Fatal("unchanged tool row retained the entire old call frame")
			}
		})
	}
}
