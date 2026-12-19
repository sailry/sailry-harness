//go:build mygo1

package kit

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type presentedConfirmation struct {
	request Confirmation
	answer  func(int)
}

type confirmationFixture struct {
	tester    *ui.Tester
	request   Confirmation
	open      *ui.Signal[bool]
	mounted   *ui.Signal[bool]
	version   *ui.Signal[int]
	presented []presentedConfirmation
	answers   []int
	actions   int
}

func newConfirmationFixture(t *testing.T) *confirmationFixture {
	f := &confirmationFixture{
		open: ui.NewSignal(true), mounted: ui.NewSignal(true), version: ui.NewSignal(0),
		request: Confirmation{Title: "Delete item", Message: "Delete Notes?", Buttons: []string{"Cancel", "Delete"}, Default: 0, Cancel: 0, Destructive: []int{1}},
	}
	f.tester = uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		BindConfirmations(c, func(request Confirmation, answer func(int)) {
			f.presented = append(f.presented, presentedConfirmation{request, answer})
		})
		ui.Show(f.mounted, func() {
			Confirm(c, f.open, func() Confirmation { f.version.Get(); return f.request }, func(answer int) {
				f.answers = append(f.answers, answer)
				if answer == 1 {
					f.actions++
				}
			})
		})
	}, 600, 400, "")
	t.Cleanup(f.tester.Close)
	return f
}

func TestNativeConfirmation(t *testing.T) {

	t.Run("pending presents once and cancel never acts", func(t *testing.T) {

		f := newConfirmationFixture(t)
		for range 4 {
			f.tester.Frame()
		}
		if len(f.presented) != 1 || !f.open.Peek() || f.actions != 0 {
			t.Fatalf("pending: prompts=%d open=%v actions=%d", len(f.presented), f.open.Peek(), f.actions)
		}
		if f.tester.HasText(f.request.Title) || f.tester.HasText(f.request.Message) {
			t.Fatal("a native confirmation also drew an application dialog")
		}
		if _, ok := f.tester.AccessByRole(ui.RoleAlertDialog, f.request.Title); ok {
			t.Fatal("a native confirmation left an in-window alert")
		}
		f.presented[0].answer(0)
		f.tester.Frame()
		f.presented[0].answer(1)
		f.tester.Frame()
		if f.open.Peek() || f.actions != 0 || !slices.Equal(f.answers, []int{0}) || len(f.presented) != 1 {
			t.Fatalf("cancel: prompts=%d open=%v actions=%d answers=%v", len(f.presented), f.open.Peek(), f.actions, f.answers)
		}
	})
	t.Run("windows keep their own pending answer", func(t *testing.T) {

		first, second := newConfirmationFixture(t), newConfirmationFixture(t)
		first.tester.Frame()
		second.tester.Frame()
		first.presented[0].answer(1)
		second.tester.Frame()
		if second.actions != 0 || !second.open.Peek() || len(second.presented) != 1 {
			t.Fatal("another window received the first window's response")
		}
		first.tester.Frame()
		second.presented[0].answer(0)
		second.tester.Frame()
		if first.actions != 1 || first.open.Peek() || second.actions != 0 || second.open.Peek() {
			t.Fatalf("windows: first=%d/%v second=%d/%v", first.actions, first.open.Peek(), second.actions, second.open.Peek())
		}
	})
	t.Run("dismissal and invalid responses cancel", func(t *testing.T) {

		for _, answer := range []int{-1, 2, 100} {
			f := newConfirmationFixture(t)
			f.tester.Frame()
			f.presented[0].answer(answer)
			f.tester.Frame()
			if f.open.Peek() || f.actions != 0 || !slices.Equal(f.answers, []int{0}) {
				t.Fatalf("response %d: open=%v actions=%d answers=%v", answer, f.open.Peek(), f.actions, f.answers)
			}
		}
	})
	t.Run("changed requests reject obsolete responses", func(t *testing.T) {

		for _, change := range []struct {
			name string
			run  func(*Confirmation)
		}{
			{"title", func(r *Confirmation) { r.Title = "Delete another item" }},
			{"message", func(r *Confirmation) { r.Message = "Delete another Notes?" }},
			{"buttons", func(r *Confirmation) { r.Buttons[1] = "Remove" }},
			{"default", func(r *Confirmation) { r.Default = 1 }},
			{"cancel", func(r *Confirmation) { r.Cancel = -1 }},
			{"destructive", func(r *Confirmation) { r.Destructive[0] = 0 }},
		} {
			t.Run(change.name, func(t *testing.T) {
				f := newConfirmationFixture(t)
				f.tester.Frame()
				change.run(&f.request)
				f.version.Set(1)
				f.tester.Frame()
				if len(f.presented) != 2 {
					t.Fatalf("changed request was not presented: %d", len(f.presented))
				}
				f.presented[0].answer(1)
				f.tester.Frame()
				if f.actions != 0 || !f.open.Peek() || len(f.answers) != 0 {
					t.Fatal("an obsolete response performed the new request")
				}
				f.presented[1].answer(1)
				f.tester.Frame()
				f.tester.Frame()
				if f.actions != 1 || f.open.Peek() || !slices.Equal(f.answers, []int{1}) {
					t.Fatalf("current response: actions=%d open=%v answers=%v", f.actions, f.open.Peek(), f.answers)
				}
			})
		}
	})
	t.Run("closing or unmounting invalidates a pending response", func(t *testing.T) {

		for _, unmount := range []bool{false, true} {
			f := newConfirmationFixture(t)
			f.tester.Frame()
			if unmount {
				f.mounted.Set(false)
			} else {
				f.open.Set(false)
			}
			f.tester.Frame()
			f.presented[0].answer(1)
			f.open.Set(true)
			f.mounted.Set(true)
			f.tester.Frame()
			if f.actions != 0 || !f.open.Peek() || len(f.presented) != 2 {
				t.Fatalf("obsolete response after unmount=%v: actions=%d open=%v prompts=%d", unmount, f.actions, f.open.Peek(), len(f.presented))
			}
			f.presented[1].answer(1)
			f.tester.Frame()
			if f.actions != 1 || f.open.Peek() {
				t.Fatalf("new request after unmount=%v did not complete once", unmount)
			}
		}
	})
}

func TestAlertDialogUsesNativeConfirmation(t *testing.T) {

	open := ui.NewSignal(true)
	var shown *presentedConfirmation
	var actions int
	tester := uitest.Fast(func(c *ui.Context) {
		BindConfirmations(c, func(request Confirmation, answer func(int)) {
			shown = &presentedConfirmation{request, answer}
		})
		AlertDialog(c, open, "Title", "Consequence", func(i int) {
			if i == 1 {
				actions++
			}
		}, "Cancel", "Continue")
	}, 600, 400, "")
	tester.Frame()
	t.Cleanup(tester.Close)
	if shown == nil || shown.request.Title != "Title" || shown.request.Message != "Consequence" || !slices.Equal(shown.request.Buttons, []string{"Cancel", "Continue"}) {
		t.Fatal("AlertDialog did not use the window's native presenter")
	}
	if shown.request.Default != 1 || shown.request.Cancel != 0 {
		t.Fatalf("confirmation default must be Continue and Escape must cancel: %+v", shown.request)
	}
	shown.answer(1)
	tester.Frame()
	if actions != 1 || open.Peek() {
		t.Fatalf("AlertDialog result: actions=%d open=%v", actions, open.Peek())
	}
}

func TestAlertDialogHeadless(t *testing.T) {
	for _, action := range []string{"Escape", "Delete"} {
		t.Run(action, func(t *testing.T) {
			open := ui.NewSignal(true)
			var got []int
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				AlertDialog(c, open, "Confirm", "Remove?", func(v int) { got = append(got, v) }, "Cancel", "Delete")
			}, 400, 300, "")
			defer tt.Close()
			if _, ok := tt.AccessByRole(ui.RoleAlertDialog, "Confirm"); !ok {
				t.Fatal("no alert")
			}
			want := 0
			if action == "Escape" {
				tt.Key(0, ui.KeyEscape)
			} else {
				want = 1
				if err := tt.Click(action); err != nil {
					t.Fatal(err)
				}
			}
			tt.Frame()
			if !slices.Equal(got, []int{want}) || open.Peek() {
				t.Fatalf("answers %v, open %v", got, open.Peek())
			}
		})
	}
}
