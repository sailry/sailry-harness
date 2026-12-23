package composer_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestEmptyActivityIgnoresConnection(t *testing.T) {
	uitest.Parallel(t)
	state := composer.New("")
	ctx := &composer.Context{}
	tt := trayOf(state, &owner{}, "en", func() *composer.Context { return ctx })
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	before := len(tt.Remakes())
	for range 6 {
		ctx.Activity.Connected = !ctx.Activity.Connected
		state.Refresh(composer.ActivityPart)
		tt.Frame()
	}
	for _, rec := range tt.Remakes()[before:] {
		if rec.Remade() && strings.Contains(rec.At, "/composer/activity.go:") {
			t.Fatalf("empty activity was rebuilt: %+v", rec)
		}
	}
}

// A press spanning a publication must finish on the original trigger. A
// replacement with identical pixels would lose the press and restart its mark.
func TestActivityRefreshKeepsRunningTriggers(t *testing.T) {
	uitest.Parallel(t)
	for _, kind := range []string{"command", "child", "indicator", "progress"} {
		t.Run(kind, func(t *testing.T) {
			uitest.Parallel(t)
			state := composer.New("")
			ctx := &composer.Context{Activity: composer.Activity{Connected: true}}
			var toggled int
			label := func(key string) string { return i18n.In("en", key) + ": " + i18n.In("en", "chat_running") }
			publish := func(version int, content string) string {
				switch kind {
				case "progress":
					ctx.Activity.Progress = []conversation.Step{{Text: "Start", State: conversation.StepPending}, {Text: content}}
					if version > 1 {
						ctx.Activity.Progress[0].State = conversation.StepCompleted
					}
					return i18n.In("en", "task_progress")
				case "command":
					ctx.Activity.Commands = []composer.Command{{ID: "work", Command: content}}
					return label("background_one")
				case "child":
					ctx.Activity.Children = []conversation.Child{{ID: "child", Title: content, Status: conversation.ChildRunning}}
					return label("composer_subagent_one")
				default:
					ctx.Indicators = []composer.Indicator{{ID: "meter", Hint: "Compacting", Loading: true,
						Panel: func(c *ui.Context) { ui.Text(content) },
						Toggle: func(open bool) {
							if open {
								toggled = version
							}
						},
					}}
					return "Compacting"
				}
			}
			name := publish(1, "First detail")
			tt := trayOf(state, &owner{}, "en", func() *composer.Context { return ctx })
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			settle(tt)
			trigger, ok := tt.AccessByRole(ui.RoleButton, name)
			if !ok {
				t.Fatalf("missing %q: %q", name, tt.Texts())
			}
			point := trigger.Bounds.Center()
			tt.Press(point, 0)
			publish(2, "First detail")
			state.Refresh(composer.ActivityPart)
			tt.Frame()
			state.Refresh()
			tt.Frame()
			tt.Release(point)
			settle(tt)
			if !tt.HasText("First detail") || kind == "indicator" && toggled != 2 {
				t.Fatalf("refresh replaced the trigger or retained a stale callback: version=%d, %q", toggled, tt.Texts())
			}
			publish(3, "Latest detail")
			state.Refresh()
			settle(tt)
			if !tt.HasText("Latest detail") || tt.HasText("First detail") {
				t.Fatalf("open panel did not update: %q", tt.Texts())
			}
		})
	}
}

func TestIndicatorPressSurvivesAdjacentMeterChange(t *testing.T) {
	uitest.Parallel(t)
	state := composer.New("")
	var toggled string
	ctx := &composer.Context{Activity: composer.Activity{Connected: true}, Indicators: []composer.Indicator{
		{ID: "context", Hint: "Context", Loading: true,
			Panel:  func(c *ui.Context) { ui.Text("Context panel") },
			Toggle: func(bool) { toggled = "stale" }},
		{ID: "budget", Hint: "Budget", Percent: 4},
	}}
	tt := trayOf(state, &owner{}, "en", func() *composer.Context { return ctx })
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	trigger, ok := tt.AccessByRole(ui.RoleButton, "Context")
	if !ok {
		t.Fatal("missing context ring")
	}
	at := trigger.Bounds.Center()
	tt.Press(at, 0)
	ctx.Indicators[0].Toggle = func(bool) { toggled = "latest" }
	ctx.Indicators[1].Percent++
	state.Refresh(composer.ToolbarPart)
	tt.Frame()
	tt.Release(at)
	settle(tt)
	if toggled != "latest" || !tt.HasText("Context panel") {
		t.Fatalf("lost context press while budget updated: toggle=%q, %q", toggled, tt.Texts())
	}
}

func TestUnavailableCommandPanelTracksUpdates(t *testing.T) {
	uitest.Parallel(t)
	state := composer.New("")
	offline := false
	state.ActivityCallbacks = &composer.ActivityCallbacks{CommandState: func() (bool, bool) { return false, offline }}
	ctx := &composer.Context{Activity: composer.Activity{Commands: []composer.Command{{ID: "work", Command: "run tests"}}}}
	tt := trayOf(state, &owner{}, "en", func() *composer.Context { return ctx })
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	name := i18n.In("en", "background_one")
	trigger, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("no command trigger: %v", tt.Texts())
	}
	p := trigger.Bounds.Center()
	tt.MoveTo(p)
	tt.Press(p, 0)
	state.Refresh(composer.ActivityPart)
	tt.Frame()
	tt.Release(p)
	settle(tt)
	for _, next := range []bool{true, false, true} {
		offline = next
		state.Refresh(composer.ActivityPart)
		tt.Frame()
		if tt.HasText(i18n.In("en", "background_unavailable")) != offline {
			t.Fatalf("unavailable=%v: %q", offline, tt.Texts())
		}
	}
}
