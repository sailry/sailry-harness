//go:build mygo1

package kit

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPreferencesFollowWindow(t *testing.T) {
	mounts := 0
	open := func(p Preferences) (*ui.Tester, *ui.Context) {
		var c *ui.Context
		window := ui.NewTester(func() {
			mounts++
			c = ui.Current()
			SetPreferences(c, p)
			ui.Text(func() string { return fmt.Sprintf("%v / %g", ToastDuration(c), MessageTextSize(c)) })
		}, 300, 150)
		t.Cleanup(func() {
			window.Close()
			if windowPreferences[c] != nil {
				t.Error("closed window retained its preferences")
			}
		})
		return window, c
	}
	a, first := open(Preferences{ToastSeconds: 3, MessageTextSize: 18})
	b, second := open(Preferences{})
	if !a.HasExactText("3s / 18") || !b.HasExactText("5s / 14") {
		t.Fatalf("initial windows: %q, %q", a.Texts(), b.Texts())
	}
	SetPreferences(first, Preferences{})
	a.Frame()
	if !a.HasExactText("5s / 14") {
		t.Fatalf("reset did not restore defaults: %q", a.Texts())
	}
	SetPreferences(second, Preferences{ToastSeconds: 2, MessageTextSize: 16})
	b.Frame()
	a.Frame()
	if !a.HasExactText("5s / 14") || !b.HasExactText("2s / 16") || mounts != 2 {
		t.Fatalf("updated windows: %q, %q, mounts=%d", a.Texts(), b.Texts(), mounts)
	}
	for _, w := range []*ui.Tester{a, b} {
		if len(w.Untracked()) != 0 || len(w.OwnedWrites()) != 0 {
			t.Fatalf("untracked=%v, owned writes=%v", w.Untracked(), w.OwnedWrites())
		}
	}
}

func TestPreferencesApplyAtPublication(t *testing.T) {
	var c *ui.Context
	window := ui.NewTester(func() {
		c = ui.Current()
		SetPreferences(c, Preferences{ToastSeconds: 3})
		ToastHost(c)
	}, 400, 300)
	t.Cleanup(window.Close)
	Message(c, "First")
	SetPreferences(c, Preferences{ToastSeconds: 1})
	Notify(c, "", "Second")
	window.Advance(500 * time.Millisecond)
	if !window.HasExactText("First") || !window.HasExactText("Second") {
		t.Fatalf("missing messages: %q", window.Texts())
	}
	window.Advance(time.Second)
	if !window.HasExactText("First") || window.HasExactText("Second") {
		t.Fatalf("new timeout must affect only later messages: %q", window.Texts())
	}
	Toast(c, Conflict, "Conflict")
	Error(c, "Failed", "Details")
	window.Advance(500 * time.Millisecond)
	if !window.HasExactText("Conflict") || !window.HasExactText("Failed") || !window.HasExactText("Details") {
		t.Fatalf("missing outcomes: %q", window.Texts())
	}
	window.Advance(1500 * time.Millisecond)
	if window.HasExactText("First") || window.HasExactText("Conflict") || window.HasExactText("Failed") {
		t.Fatalf("outcomes did not expire: %q", window.Texts())
	}
}
