//go:build mygo1

package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestRingSizedReusesPathsAcrossFramesAndUnmounts(t *testing.T) {
	show := ui.NewSignal(true)
	loading := ui.NewSignal(false)
	percent := ui.NewSignal(65.0)
	var paths *ringPaths
	tester := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		ui.Show(show.Get, func() {
			_, paths = ringSized(c, 16, 2.4, percent.Get, loading.Get, Neutral, "progress")
			ui.OnCleanup(func() { paths = nil })
		})
	}, 120, 120)
	t.Cleanup(tester.Close)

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
	loading.Set(true)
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
		show.Set(false)
		tester.Frame()
		show.Set(true)
		tester.Frame()
		if paths == nil || paths == prev || !paths.hasTrack {
			t.Fatalf("remounted ring did not recreate local path state cleanly: %+v", paths)
		}
		prev = paths
	}
}
