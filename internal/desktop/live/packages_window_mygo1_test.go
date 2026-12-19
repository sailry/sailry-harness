//go:build mygo1

package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func closePackageTester(t *testing.T, tt *ui.Tester) { t.Cleanup(tt.Close) }

func packageDialogTester(t *testing.T, r *Runtime, view func(*ui.Context)) *ui.Tester {
	r.App.Hooks.MountWindow = r.mountWindow
	r.App.Hooks.BeforeFrame = func(c *ui.Context) { drainPackageQueue(r, c) }
	r.App.Hooks.PackageDialogs = view
	tt := uitest.Fast(r.App.View, 1000, 760, "en")
	closePackageTester(t, tt)
	return tt
}

// Command-only synctest fixtures need the window's worker handoff, not a
// rendered shell or shared raster workers.
func pluginUpdateQueueTester(r *Runtime) *ui.Tester {
	return ui.NewTesterWith(func() {
		c := ui.Current()
		ui.OnCleanup(r.delivery.bind(c.Post, func(map[string]struct{}) { drainPackageQueue(r, c) }))
		drainPackageQueue(r, c)
	}, 1, 1, uitest.Quiet)
}
