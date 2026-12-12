package shell

import (
	"runtime"
	"testing"
	"weak"

	"github.com/egoist/mygo"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

// A platform can retain the native menu while no windows are open.
func TestMenuReleasesClosedApp(t *testing.T) {
	menus := make([][]*mygo.MenuItem, 0, 64)
	owners := make([]weak.Pointer[App], 0, 64)
	for range 64 {
		a := NewWithAssembly(preview.Load(), Assembly{})
		a.Preview = false
		menus = append(menus, a.Menu("en", func(string) {}))
		owners = append(owners, weak.Make(a))
	}
	for range 3 {
		runtime.GC()
	}
	for _, ref := range owners {
		if ref.Value() != nil {
			t.Fatal("a retained menu kept its app alive")
		}
	}
	runtime.KeepAlive(menus)
}
