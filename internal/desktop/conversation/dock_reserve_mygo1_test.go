//go:build mygo1

package conversation

import (
	"fmt"
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestDockFirstFrameAfterSwitch(t *testing.T) {
	s := New()
	s.Aside = 80
	id, h := "a", float32(152)
	sess := &Session{}
	turns := []Turn{{ID: "t", User: "A message", InputOnly: true}}
	var first []float32
	key := ui.NewSignal(dockKey{slot: id})
	heightSignal := ui.NewSignal(h)
	tt := uitest.Fast(func(c *ui.Context) {
		defer s.FinishFrame()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(st.Size(st.Fill)).Children(func() {
			ui.DynamicOn(key.Get, func(dockKey) {
				Docked(c, s, id, turns, sess, still{}, func() {
					ui.Box().Key("input").Style(st.Width(st.Fill), st.Height(heightSignal.Get)).Role(ui.RoleRegion).Label("Composer")
				})
				// Capture the pre-layout reservation, before the tester settles any
				// corrections on subsequent frames.
				if d := s.docks[id]; d != nil && !sess.Loading {
					first = append(first, d.reserve)
				}
			})
		})
	}, 1200, 640, "en")
	show := func(next string, height, want float32) {
		t.Helper()
		id, h = next, height
		first = nil
		k := dockKey{slot: id, split: s.Split, embedded: sess.Loading}
		if key.Peek() == k {
			first = append(first, s.docks[id].reserve)
		}
		heightSignal.Set(h)
		key.Set(k)
		tt.Frame()
		if len(first) == 0 || first[0] != want {
			t.Fatalf("session %s reservations %v, want first %v", id, first, want)
		}
		if d := s.docks[id]; d == nil || d.reserve != h {
			t.Fatalf("session %s did not settle at %v", id, h)
		}
	}
	show("b", 200, 152)
	if s.docks["a"] != nil {
		t.Fatal("old session retained its dock")
	}
	show("a", 152, 152)
	show("a", 0, 152)
	show("a", 152, 0)
	show("b", 200, 200)
	s.Split = true
	show("b", 240, 0)
	show("a", 168, 240)
	s.Split = false
	show("a", 152, 152)

	id, h, sess.Loading = "c", 128, true
	turns = nil
	heightSignal.Set(h)
	key.Set(dockKey{slot: id, embedded: true})
	tt.Frame()
	loader := i18n.In("en", "chat_history_loading")
	if tt.HasText(loader) {
		t.Fatal("a short switch flashed the loading indicator")
	}
	tt.Advance(120 * time.Millisecond)
	tt.Frame()
	if !tt.HasText(loader) {
		t.Fatal("a slow load did not show progress")
	}
	loadingBox, ok := tt.Find("Composer")
	if !ok || loadingBox.W != theme.ContentWidth || loadingBox.X != (1200-s.Aside-theme.ContentWidth)/2 || loadingBox.Y != 640-h {
		t.Fatalf("loading dock not bottom-aligned and centered: %+v", loadingBox)
	}
	if s.docks[id] != nil {
		t.Fatal("loading mounted a transcript dock")
	}
	sess.Loading = false
	show("c", 128, 128)
	if box, ok := tt.Find("Composer"); !ok || box != loadingBox {
		t.Fatalf("composer moved when loading completed: %+v to %+v", loadingBox, box)
	}

	// The loading composer lacks the per-session controls that return with
	// history. It must not overwrite a known height from a previous visit.
	id, h, sess.Loading = "b", 128, true
	heightSignal.Set(h)
	key.Set(dockKey{slot: id, embedded: true})
	tt.Frame()
	sess.Loading = false
	show("b", 200, 200)
}

func TestDockMeasurementsBounded(t *testing.T) {
	s := New()
	for i := range recentDockLimit + 5 {
		s.rememberDock(dockSize{key: dockKey{slot: fmt.Sprint(i)}, height: float32(i + 1)})
	}
	if len(s.recentDocks) != recentDockLimit {
		t.Fatalf("retained %d measurements", len(s.recentDocks))
	}
	if got := s.dockReserve(dockKey{slot: "0"}); got != recentDockLimit+5 {
		t.Errorf("evicted slot estimate %v, want most recent", got)
	}
	if got := s.dockReserve(dockKey{slot: "panel/0", embedded: true}); got != 0 {
		t.Errorf("embedded panel borrowed main dock height %v", got)
	}
}
