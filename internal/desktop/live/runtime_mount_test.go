package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func mountRuntimeTest(t testing.TB, view func(*ui.Context), width, height int, scale float32, locale string, options ui.TesterOptions) *ui.Tester {
	t.Helper()
	window := uitest.New(view, width, height, scale, locale, options)
	closeLiveTester(t, window)
	return window
}
