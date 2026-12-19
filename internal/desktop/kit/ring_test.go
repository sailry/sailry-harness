//go:build !mygo1

package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestRingSizedReusesPathsAcrossFramesAndUnmounts(t *testing.T) {
	show := true
	loading := false
	percent := 65.0
	var paths *ringPaths
	tester := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		if show {
			box := RingSized(c, 16, 2.4, percent, loading, Neutral, "progress")
			paths = ui.Local(box, "ring", func() ringPaths { return ringPaths{} })
		} else {
			paths = nil
		}
	}, 120, 120)

	// Static ring builds track and arc once, then reuses them across frames.
	tester.Frame()
	if paths == nil || !paths.hasTrack || !paths.hasArc {
		t.Fatalf("expected cached ring paths after initial paint, got %+v", paths)
	}
	initial := paths
	for range 10 {
		tester.Frame()
		if paths != initial || !paths.hasTrack || !paths.hasArc {
			t.Fatal("static ring replaced or lost cached paths across frames")
		}
	}

	// Animated ring sweeps across frames while reusing its path storage.
	loading = true
	tester.Frame()
	var prevFrom, prevTo float64
	changed := false
	for range 12 {
		tester.Advance(40 * time.Millisecond)
		tester.Frame()
		if paths != initial {
			t.Fatal("animated ring replaced element-local path storage")
		}
		if paths.from != prevFrom || paths.to != prevTo {
			changed = true
		}
		prevFrom, prevTo = paths.from, paths.to
	}
	if !changed {
		t.Fatal("loading ring arc did not animate across advancing frames")
	}

	// Unmount and remount cycles must create fresh local state when remounted.
	prev := initial
	for range 3 {
		show = false
		tester.Frame()
		show = true
		tester.Frame()
		if paths == nil || paths == prev || !paths.hasTrack {
			t.Fatalf("remounted ring did not recreate local path state cleanly: %+v", paths)
		}
		prev = paths
	}
}
