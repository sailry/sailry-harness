//go:build mygo1

package conversation

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestToolRailOwnsPendingLoad(t *testing.T) {
	s := New()
	var apply []func(*Output)
	var cancelled, attached, mounts int
	call := Call{ID: "load", Label: "Load detail", Output: &Output{}, Load: func(done func(*Output)) func() {
		apply = append(apply, done)
		return func() { cancelled++ }
	}}
	w := ui.NewTesterWith(func() {
		mounts++
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		s.row(c, call)
	}, 600, 400, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	w.Frame()
	if len(apply) != 0 {
		t.Fatal("closed rail started a load")
	}
	toggle := func() {
		t.Helper()
		if err := w.Click(call.Label); err != nil {
			t.Fatal(err)
		}
		w.Frame()
	}
	toggle()
	if len(apply) != 1 {
		t.Fatalf("opening triggered %d loads", len(apply))
	}
	toggle()
	toggle()
	if len(apply) != 2 || cancelled != 1 {
		t.Fatalf("reopening: loads=%d cancelled=%d", len(apply), cancelled)
	}
	attach := func() { attached++ }
	apply[0](&Output{Text: "stale detail", AttachCards: attach})
	w.Frame()
	if attached != 0 || w.HasText("stale detail") {
		t.Fatal("closed rail accepted stale detail")
	}
	apply[1](&Output{Text: "current detail", AttachCards: attach})
	w.Frame()
	if mounts != 1 || attached != 1 || !w.HasText("current detail") {
		t.Fatalf("mounts=%d attached=%d texts=%q", mounts, attached, w.Texts())
	}
	toggle()
	if cancelled != 2 || w.HasText("current detail") {
		t.Fatalf("close: cancelled=%d texts=%q", cancelled, w.Texts())
	}
}
