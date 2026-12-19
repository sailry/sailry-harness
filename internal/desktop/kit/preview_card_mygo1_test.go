//go:build mygo1

package kit

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestSessionCardNativeHover(t *testing.T) {
	for _, detailed := range []bool{true, false} {
		tt := ui.NewTester(func() {
			c := ui.Current()
			theme.Apply(c, "", theme.Light)
			anchor := ui.ButtonBase().Label("row").Style(s.Size(80, 40))
			side := Bottom
			if detailed {
				side = Right
			}
			SessionCard(c, anchor, Session{Title: "Build notes", Project: "Project", Branch: "main", Path: "/project"}, detailed, side, nil)
		}, 800, 480)
		t.Cleanup(tt.Close)
		tt.MoveTo(ui.Point{X: 30, Y: 20})
		if tt.HasExactText("Build notes") {
			t.Fatal("card opened without delay")
		}
		tt.Advance(2 * time.Second)
		if !tt.HasExactText("Build notes") || !tt.HasExactText("Project") || tt.HasExactText("main") != detailed || tt.HasExactText("/project") != detailed {
			t.Fatalf("detailed=%v: %v", detailed, tt.Texts())
		}
		tt.MoveTo(ui.Point{X: 750, Y: 460})
		tt.Advance(time.Second)
		if tt.HasExactText("Build notes") {
			t.Fatal("card did not close when pointer left")
		}
	}
}
