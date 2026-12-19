//go:build mygo1

package kit

import (
	"context"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestModelSelectionOwnership(t *testing.T) {
	var first, second ModelSelectionWindow
	var epoch uint64
	hooks := &ModelPickerHooks{}
	hooks.SetSelectionEpoch(func() uint64 { return epoch })
	draft := "draft"
	open, other, menu := true, true, false
	var firstSelection, secondSelection, menuSelection *ModelSelection
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var firstContext *ui.Context
	started := ui.NewSignal(0)
	showMenu := ui.NewSignal(false)
	makeWindow := func(w *ModelSelectionWindow, flag *bool, out **ModelSelection) *ui.Tester {
		return ui.NewTester(func() {
			c := ui.Current()
			w.BeginFrame(c, "page", draft, hooks)
			defer w.FinishFrame()
			if w == &first {
				firstContext = c
				ui.Dynamic(func() {
					started.Get()
					if *flag {
						*out = TrackModelSelection(c, flag, ModelSelectionRequest{Placement: "composer", Context: ctx})
					}
				})
			} else if *flag {
				*out = TrackModelSelection(c, flag, ModelSelectionRequest{Placement: "composer", Context: ctx})
			}
			if w == &first {
				ui.Show(showMenu.Get, func() {
					menuSelection = TrackModelSelection(c, &menu, ModelSelectionRequest{Placement: "menu"})
				})
			}
		}, 120, 80)
	}
	a, b := makeWindow(&first, &open, &firstSelection), makeWindow(&second, &other, &secondSelection)
	t.Cleanup(a.Close)
	t.Cleanup(b.Close)
	a.Frame()
	b.Frame()
	if firstSelection == nil || secondSelection == nil || !firstSelection.Active() || !secondSelection.Active() {
		t.Fatal("selection missing")
	}
	menu = true
	showMenu.Set(true)
	a.Frame()
	if firstSelection.Active() || open || !secondSelection.Active() || !menuSelection.Active() {
		t.Fatal("new owner did not replace only its window's picker")
	}
	if firstSelection.Complete(ModelSelectionResult{Model: "late"}) {
		t.Fatal("late completion succeeded")
	}
	if result, done := firstSelection.Result(); !done || result.Err != context.Canceled {
		t.Fatalf("dismissal = %+v", result)
	}
	epoch++
	if secondSelection.Active() || menuSelection.Active() {
		t.Fatal("account transition accepted a stale reply")
	}
	first.FinishFrame()
	second.FinishFrame()
	a.Frame()
	b.Frame()
	if menu || other {
		t.Fatal("account transition left a picker open")
	}
	open = true
	started.Notify()
	a.Frame()
	draft = "next"
	first.BeginFrame(firstContext, "page", draft, hooks)
	a.Frame()
	if open || firstSelection.Context().Err() == nil {
		t.Fatal("draft change retained the picker")
	}
	open = true
	started.Notify()
	a.Frame()
	cancel()
	first.FinishFrame()
	a.Frame()
	if open || firstSelection.Active() {
		t.Fatal("caller cancellation retained the picker")
	}
}

func TestModelSelectionDialogAndMediaMenu(t *testing.T) {
	var w ModelSelectionWindow
	var picked string
	show := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		w.BeginFrame(c, "page", "draft", nil)
		defer w.FinishFrame()
		ui.Show(show.Get, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ModelSelect(c, ModelSelectProps{Label: "Model", Model: "one", Placement: "dialog",
					Models:   []ModelOption{{ID: "one", Name: "First"}, {ID: "two", Name: "Second"}},
					OnChange: func(model, effort string) { picked = model },
				})
				opts := MenuOptions{Match: true}
				opts.SetModelSelection(ModelKindVideo, "movie")
				MenuButton(c, "media", func(b ui.Element) { b.Style(s.Size(120, 40)).Label("Video") }, func(m *Menu) { m.Item("Movie").Chosen() }, opts)
			})
		})
	}, 500, 500)
	t.Cleanup(tt.Close)
	click := func(role ui.AccessRole, name string) {
		t.Helper()
		info, ok := tt.AccessByRole(role, name)
		if !ok {
			t.Fatalf("missing %q in %v", name, tt.Texts())
		}
		b := info.Bounds
		tt.ClickAt(b.Center())
		tt.Advance(350 * time.Millisecond)
		tt.Frame()
	}
	tt.Frame()
	click(ui.RoleButton, "Model")
	request := w.current
	if request == nil || request.Request().Placement != "dialog" {
		t.Fatal("dialog picker did not register")
	}
	click(ui.RoleListItem, "Second")
	if result, done := request.Result(); !done || picked != "two" || result.Model != picked || result.Err != nil || request.Complete(result) {
		t.Fatalf("picker returned %+v, picked %q", result, picked)
	}
	click(ui.RoleMenuButton, "Video")
	request = w.current
	if request == nil || request.Request().Model != "movie" || request.Request().Kinds[0] != ModelKindVideo {
		t.Fatal("media menu did not register")
	}
	show.Set(false)
	tt.Frame()
	if request.Active() || w.current != nil {
		t.Fatal("hidden media menu retained the active selection")
	}
}
