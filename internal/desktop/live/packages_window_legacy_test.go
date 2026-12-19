//go:build !mygo1

package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func closePackageTester(*testing.T, *ui.Tester) {}

func packageDialogTester(t *testing.T, r *Runtime, view func(*ui.Context)) *ui.Tester {
	return uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		drainPackageQueue(r, c)
		view(c)
	}, 1000, 760, "en")
}

func pluginUpdateQueueTester(r *Runtime) *ui.Tester {
	return ui.NewTesterWith(func(c *ui.Context) { drainPackageQueue(r, c) }, 1, 1, uitest.Quiet)
}
