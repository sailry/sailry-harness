//go:build mygo1

package kit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// Result and Details keep each caller's root distinct: two under one
// parent, each with its own key or signal, are two elements.
func TestCallerKeys(t *testing.T) {
	uitest.Parallel(t)
	first, second := ui.NewSignal(true), ui.NewSignal(true)
	tt := uitest.Fast(func(c *ui.Context) {
		ui.Column().Style(s.Size(s.Fill)).Children(func() {
			Result(c, ResultProps{Status: ResultError, Title: "Could not read"}).Key("failed")
			Result(c, ResultProps{Title: "Nothing here"}).Key("empty")
			Details(c, first, "First details", "", "one")
			Details(c, second, "Second details", "", "two")
		})
	}, 800, 600, "")
	t.Cleanup(tt.Close)
	tt.Frame()
	failed, shown := tt.Find("Could not read")
	empty, also := tt.Find("Nothing here")
	if !shown || !also || failed.Y+failed.H > empty.Y {
		t.Fatalf("the two results are at %+v (%v) and %+v (%v)", failed, shown, empty, also)
	}
	for _, title := range []string{"First details", "Second details"} {
		if _, shown := tt.Find(title); !shown {
			t.Errorf("no dialog titled %q: %q", title, tt.Texts())
		}
	}
}
