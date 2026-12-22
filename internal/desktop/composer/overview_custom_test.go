package composer

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestOverviewCustomBodyShownAndMetadata(t *testing.T) {
	if OverviewCardShown(nil) {
		t.Fatal("nil overview must not show")
	}
	o := &Overview{
		Title:     "Dev Team",
		Icon:      icons.Tasks,
		Badge:     3,
		Attention: true,
		CustomBody: func(c *ui.Context, close func()) {
			ui.Text("Custom contact card")
		},
	}
	if !OverviewCardShown(o) {
		t.Fatal("expected OverviewCardShown to be true when CustomBody is set even without Session")
	}
}

func TestOverviewCardCustomBodyCloseDoesNotPanic(t *testing.T) {
	var state OverviewState
	clicked := 0
	o := &Overview{
		Title: "Dev Team",
		Icon:  icons.Tasks,
		CustomBody: func(c *ui.Context, close func()) {
			ui.Button("Dismiss card").OnClick(func() {
				clicked++
				close()
			})
		},
	}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		kit.SetPreferences(c, kit.Preferences{})
		OverviewPanel(c, &state, o)
	}, 480, 480, "en")
	tt.Frame()
	if err := tt.Click("Dismiss card"); err != nil {
		t.Fatalf("failed to click button inside OverviewCard CustomBody: %v", err)
	}
	tt.Frame()
	if clicked != 1 {
		t.Fatalf("expected button click count 1, got %d", clicked)
	}
}

func TestRetainedOverviewWithOwnBindings(t *testing.T) {
	for _, docked := range []bool{true, false} {
		name := "popup"
		if docked {
			name = "panel"
		}
		t.Run(name, func(t *testing.T) {
			state := OverviewState{Docked: docked}
			label := ui.NewSignal("First")
			mounts, clicks := 0, 0
			o := &Overview{Title: "Tasks", BodyKey: "paneA"}
			render := func(c *ui.Context, _ func()) {
				mounts++
				ui.Button("Open task").OnClick(func() { clicks++ })
				ui.Text(label.Get)
			}
			o.CustomBody = render
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				if docked {
					OverviewPanel(c, &state, o)
				} else {
					OverviewButton(c, &state, o, 32)
				}
			}, 460, 700, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			if !docked {
				if err := tt.Click("Tasks"); err != nil {
					t.Fatal(err)
				}
			}
			tt.Frame()
			tt.Frame()
			control, ok := tt.AccessByRole(ui.RoleButton, "Open task")
			if !ok || mounts != 1 {
				t.Fatalf("initial body mounted %d times, %q", mounts, tt.Texts())
			}
			point := control.Bounds.Center()
			tt.Press(point, 0)
			for range 8 {
				o.Badge++
				o.CustomBody = func(c *ui.Context, close func()) { render(c, close) }
				state.Publish()
				tt.Frame()
			}
			tt.Release(point)
			label.Set("Second")
			tt.Frame()
			if mounts != 1 || clicks != 1 || !tt.HasText("Second") {
				t.Fatalf("after updates: mounted %d, clicked %d, %q", mounts, clicks, tt.Texts())
			}
			o.BodyKey = "paneB"
			o.CustomBody = func(*ui.Context, func()) { ui.Text("Other owner") }
			state.Publish()
			tt.Frame()
			if !tt.HasText("Other owner") || tt.HasText("Second") {
				t.Fatalf("did not replace the owner: %q", tt.Texts())
			}
		})
	}
}

func TestRetainedOverviewFollowsCurrentDisclosures(t *testing.T) {
	state := OverviewState{Docked: true}
	section, count := ui.NewSignal("A"), ui.NewSignal(1)
	groups := map[string]*ui.Signal[bool]{"A": ui.NewSignal(true), "B": ui.NewSignal(true)}
	mounted := 0
	o := &Overview{Title: "Details", BodyKey: "owner", CustomBody: func(c *ui.Context, _ func()) {
		build := OverviewGroups(c)
		ui.Dynamic(func() {
			name := section.Get()
			build(func() {
				group := kit.SidebarGroup{Key: name, Open: groups[name]}
				OverviewSectionBinding(c, group, false, func() string { return name }, count.Get, func() {
					mounted++
					ui.Text("Task " + name)
				})
			})
		})
	}}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		state.GroupButton(c)
		OverviewPanel(c, &state, o)
	}, 420, 600, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	count.Set(3)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleDisclosure, "A 3"); !ok || mounted != 1 {
		t.Fatalf("count change mounted rows %d times: %q", mounted, tt.Texts())
	}
	section.Set("B")
	tt.Frame()
	if len(state.groups) != 1 || state.groups[0] != groups["B"] || !tt.HasText("Task B") {
		t.Fatalf("stale disclosure after changing sections: %q", tt.Texts())
	}
	groups["A"].Set(false)
	tt.Frame()
	if !state.anyOpen {
		t.Fatal("retired group changed the fold action")
	}
	groups["B"].Set(false)
	tt.Frame()
	if state.anyOpen || tt.HasText("Task B") {
		t.Fatal("current group did not fold")
	}
}
