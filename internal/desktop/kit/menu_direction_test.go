package kit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestMenuPlacementFollowsDirection(t *testing.T) {
	for _, tc := range []struct {
		name    string
		options MenuOptions
	}{
		{"logical side", MenuOptions{At: s.AnchorEnd, Self: s.AnchorStart}},
		{"physical right", MenuOptions{At: s.AnchorBottomRight, Self: s.AnchorTopRight}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var trigger ui.Element
			mounts, chosen := 0, 0
			tt := ui.NewTesterWith(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.Light)
				ui.Column().Style(s.Size(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					trigger = MenuButton(c, "actions", func(b ui.Element) {
						mounts++
						b.Label("Actions").Style(s.Size(80, 32))
					}, func(m *Menu) {
						if m.Item("Rename").Chosen() {
							chosen++
						}
					}, tc.options)
				})
			}, 640, 360, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}})
			defer tt.Close()
			tt.Frame()
			if err := tt.Focus("Actions"); err != nil {
				t.Fatal(err)
			}
			original := trigger
			check := func(dir ui.Direction) {
				t.Helper()
				tt.Frame()
				popup, ok := tt.AccessByRole(ui.RoleMenu, "")
				if !ok || !tt.HasText("Rename") || trigger != original || !original.Valid() || mounts != 1 {
					t.Fatalf("%v: popup=%+v trigger mounts=%d", dir, popup, mounts)
				}
				a, p := trigger.Bounds(), popup.Bounds
				want := a.X + a.W - p.W
				if tc.options.At == s.AnchorEnd {
					want = a.X + a.W + 4
					if dir == ui.RightToLeft {
						want = a.X - p.W - 4
					}
				}
				if p.X < want-.5 || p.X > want+.5 {
					t.Fatalf("%v: menu %v at trigger %v, want x=%v", dir, p, a, want)
				}
			}
			tt.Key(0, ui.KeyDown)
			check(ui.LeftToRight)
			tt.SetDirection(ui.RightToLeft)
			check(ui.RightToLeft)
			tt.Key(0, ui.KeyEscape)
			if tt.HasText("Rename") || !tt.Focused("Actions") {
				t.Fatal("Escape did not dismiss the menu and restore trigger focus")
			}
			tt.SetDirection(ui.LeftToRight)
			tt.Frame()
			tt.Key(0, ui.KeyDown)
			check(ui.LeftToRight)
			tt.Key(0, ui.KeyEnter)
			if chosen != 1 || tt.HasText("Rename") || !tt.Focused("Actions") {
				t.Fatalf("choice count=%d, menu state after reopening: %v", chosen, tt.Texts())
			}
			if len(tt.Untracked())+len(tt.OwnedWrites())+len(tt.StoreWrites())+len(tt.StaticEffects()) != 0 {
				t.Fatalf("untracked=%v owned=%v store=%v static=%v", tt.Untracked(), tt.OwnedWrites(), tt.StoreWrites(), tt.StaticEffects())
			}
		})
	}
}
