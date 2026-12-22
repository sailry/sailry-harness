package shell

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestWindowSessionSubscriptions(t *testing.T) {
	a := New(preview.Load())
	mounted := ui.NewSignal(true)
	var first, second, global int
	var window *ui.Context
	tt := uitest.Fast(func(c *ui.Context) {
		window = c
		a.changes = ui.NewSignal(uint64(0))
		ui.Show(mounted, func() { a.OnSession("first", func() { first++ }) })
		a.OnSession("second", func() { second++ })
		ui.Watch(a.changes.Get, func(_, _ uint64) { global++ })
	}, 720, 480, "en")
	defer tt.Close()
	tt.Frame()
	baseline := global
	a.NotifySession("first")
	tt.Frame()
	if first != 1 || second != 0 || global != baseline {
		t.Fatalf("feed reached unrelated consumers: %d, %d, %d", first, second, global-baseline)
	}
	a.WakeSessionAfter(window, "first", time.Second)
	mounted.Set(false)
	tt.Frame()
	a.NotifySession("first")
	tt.Advance(2 * time.Second)
	if first != 1 || len(a.sessions) != 1 {
		t.Fatal("an unmounted session retained its timer or subscription")
	}
	a.changes.Set(1)
	tt.Frame()
	if first != 1 || second != 1 || global != baseline+1 {
		t.Fatal("a general update did not reach exactly the remaining session")
	}
}

func TestIdleWindowFinishesDeliveryWithoutPainting(t *testing.T) {
	d := preview.Load()
	d.Projects = d.Projects[:1]
	d.Unassigned = nil
	d.Projects[0].Conversations = d.Projects[0].Conversations[:2]
	history := d.Find(preview.Big)
	preview.LoadAll(history)
	history.Status, history.Queue, history.Commands = preview.Idle, nil, nil
	history.Turns[len(history.Turns)-1] = preview.PlainTurns(history.ID+"/end", 1, 0)[0]
	a := New(d)
	var drained, finished int
	a.Hooks.BeforeFrame = func(*ui.Context) { drained++ }
	a.Hooks.AfterFrame = func() { finished++ }
	tt := uitest.Fast(a.View, 1280, 820, "en")
	defer tt.Close()
	tt.Advance(time.Second)
	tt.Frame()
	if len(history.Turns) != 1000 || a.DraftComposer(history.ID) == nil {
		t.Fatal("expected a mounted long conversation and composer")
	}
	before := tt.Stats()
	start := finished
	for range 4 {
		a.Notify()
		tt.Frame()
		tt.Frame()
	}
	if got := tt.Stats().Frames - before.Frames; got != 0 {
		t.Errorf("unchanged projections painted %d frames", got)
	}
	if got := tt.Stats().Made - before.Made; got != 0 {
		t.Errorf("unchanged projections built %d nodes", got)
	}
	if drained != finished || finished != start+4 {
		t.Errorf("delivery cleanup mismatch: start=%d drained=%d finished=%d", start, drained, finished)
	}
	a.PanelOpen = !a.PanelOpen
	a.Notify()
	tt.Frame()
	if tt.Stats().Frames == before.Frames || finished != start+5 {
		t.Fatal("panel change did not finish with its presentation")
	}
	tt.Frame()
	if finished != start+5 {
		t.Fatal("panel delivery finished twice")
	}
}

func TestWindowRefreshKeepsModelPicker(t *testing.T) {
	a := New(preview.Load())
	tt := uitest.Fast(a.View, 1280, 820, "en")
	defer tt.Close()
	tt.Frame()
	comp := a.DraftComposer(a.Sidebar.Selected)
	comp.OpenModelList()
	tt.Frame()
	for range 4 {
		a.Notify()
		tt.Frame()
		if !comp.ModelPickerOpen() {
			t.Fatal("a same-session window notification closed the model picker")
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if comp.ModelPickerOpen() {
		t.Fatal("Escape did not close the model picker")
	}
}

func TestWindowRetainsRootAndMountedComposer(t *testing.T) {
	a := New(preview.Load())
	var mounts, syncs, presented int
	a.Hooks.MountWindow = func(*ui.Context) { mounts++ }
	a.Hooks.BeforeFrame = func(*ui.Context) { syncs++ }
	a.Hooks.AfterFrame = func() { presented++ }
	tt := uitest.Fast(a.View, 1280, 820, "en")
	defer tt.Close()
	tt.Frame()
	tt.Advance(time.Second)
	id := a.Sidebar.Selected
	comp := a.DraftComposer(id)
	if comp == nil || len(a.sessions) != 1 || !a.mainPane.Valid() || presented == 0 {
		t.Fatalf("initial projection missing: id=%q sessions=%d presented=%d", id, len(a.sessions), presented)
	}
	root, count, before := a.mainPane, mounts, syncs
	comp.Draft = "中🙂 draft"
	for range 12 {
		a.NotifySession(id)
	}
	if syncs != before {
		t.Fatal("stream delivery drained the full window")
	}
	a.Notify()
	tt.Frame()
	if mounts != count || !root.Valid() || a.DraftComposer(id) != comp || comp.Draft != "中🙂 draft" || syncs <= before {
		t.Fatalf("lost window or editor state: mounts=%d syncs=%d draft=%q", mounts, syncs, comp.Draft)
	}
}
