package shell

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestShellBorderFollowsTransparency(t *testing.T) {
	a := &App{}
	base := ui.Hex("#2e2925")

	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		a.translucent = false
		if got := a.shellBorder(c, base, 0.45); got != base {
			t.Fatalf("opaque shellBorder = %+v, want %+v", got, base)
		}

		a.translucent = true
		hi := a.shellBorder(c, base, 1.0)
		lo := a.shellBorder(c, base, 0.45)
		if !(hi.A > lo.A && lo.A > 0) {
			t.Fatalf("translucent built-in border alpha did not scale: hi=%d lo=%d", hi.A, lo.A)
		}

		p := theme.Of(c)
		orig := p.Variant
		p.Variant = &theme.Variant{}
		defer func() { p.Variant = orig }()
		pkgCol := a.shellBorder(c, base, 0.5)
		wantPkg := base.Alpha(0.5)
		if pkgCol != wantPkg {
			t.Fatalf("external package shellBorder = %+v, want %+v", pkgCol, wantPkg)
		}
	}, 400, 300)
	tt.Frame()
}
