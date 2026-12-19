//go:build !mygo1

package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func workspaceUploadTestDrain(t *testing.T, r *Runtime) func() {
	t.Helper()
	tester := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		drainUploadTestQueue(c, r)
	}, 600, 400)
	return tester.Frame
}
