//go:build mygo1

package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func workspaceUploadTestDrain(t *testing.T, r *Runtime) func() {
	t.Helper()
	var window *ui.Context
	tester := uitest.Fast(func(c *ui.Context) {
		window = c
		theme.Apply(c, "", theme.Light)
	}, 600, 400, "en")
	t.Cleanup(tester.Close)
	return func() {
		window.Post(func() { drainUploadTestQueue(window, r) })
		tester.Frame()
	}
}
