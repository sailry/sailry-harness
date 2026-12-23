package composer

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestUnsyncedConversationPausesComposerAnimations(t *testing.T) {
	uitest.Parallel(t)
	for _, name := range []string{"indicator", "progress", "children"} {
		t.Run(name, func(t *testing.T) {
			uitest.Parallel(t)
			state := New("")
			ctx := &Context{Activity: Activity{Connected: true, Unsynced: true}}
			switch name {
			case "indicator":
				ctx.Indicators = []Indicator{{ID: "context", Loading: true, Percent: 30}}
			case "progress":
				ctx.Activity.Progress = []conversation.Step{{Text: "Inspect changes", State: conversation.StepInProgress}}
				state.act.progress = true
			case "children":
				ctx.Activity.Children = []conversation.Child{{ID: "child", Title: "Inspect", Status: conversation.ChildRunning}}
				state.act.children = true
			}
			tester := uitest.New(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.End), s.Padding(20)).Children(func() {
					if name == "indicator" {
						ui.Dynamic(func() { state.observe(ActivityPart); state.indicators(c, ctx, false) })
					} else {
						state.activity(c, ctx, nil)
					}
				})
			}, 600, 400, uitest.Scale, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
			tester.Advance(time.Second)
			tester.Frame()
			tester.Frame()
			if tester.FrameRequested() || tester.Timers() != 0 {
				t.Fatal("an unsynced conversation still schedules activity animation")
			}
			if name == "indicator" && !ctx.Indicators[0].Loading {
				t.Fatal("presentation mutated the package indicator")
			}
			ctx.Activity.Unsynced = false
			state.Refresh(ActivityPart)
			tester.Frame()
			tester.Frame()
			if delay, ok := tester.NextTimer(); !tester.FrameRequested() && (!ok || delay > 67*time.Millisecond) {
				t.Fatal("valid conversation observation did not resume activity animation")
			}
		})
	}
}

func TestUnsyncedConversationKeepsStopAvailable(t *testing.T) {
	uitest.Parallel(t)
	state := New("")
	state.Running = true
	ctx := &Context{Activity: Activity{Connected: true, Unsynced: true}}
	stopped := false
	tester := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Dynamic(func() { state.sendButton(c, ctx, func() bool { return false }, func() { stopped = true }) })
	}, 200, 100, "en")
	button, ok := tester.AccessByRole(ui.RoleButton, i18n.In("en", "chat_stop"))
	if !ok || button.Disabled {
		t.Fatal("conversation failure disabled the reachable Host's Stop action", button)
	}
	tester.ClickAt(button.Bounds.Center())
	tester.Frame()
	if !stopped {
		t.Fatal("Stop did not reach its action")
	}
}

func TestQuestionDraftSurvivesUnobservedConversation(t *testing.T) {
	uitest.Parallel(t)
	state := New("")
	ctx := &Context{Activity: Activity{Connected: true}, Interactions: Interactions{Question: &Ask{ID: "request", Kind: AskChoice}}}
	tester := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		state.activity(c, ctx, nil)
	}, 600, 400, "en")
	tester.Frame()
	state.in.text = "unsent answer"
	ctx.Activity.Unsynced, ctx.Interactions.Question = true, nil
	state.Refresh(InteractionPart)
	tester.Frame()
	if state.Idle() || state.in.text != "unsent answer" {
		t.Fatal("a pending answer became eligible for eviction")
	}
	ctx.Activity.Unsynced = false
	state.Refresh(InteractionPart)
	tester.Frame()
	if !state.Idle() || state.in.text != "" {
		t.Fatal("completed question still retains its composer")
	}
}

func TestEffortSheenSleepsWhenHidden(t *testing.T) {
	value := 2.
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Dynamic(func() { track(c, &value, 3, true) })
	}, 280, 60, 1, "en", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	for _, hidden := range []bool{false, true, false} {
		tt.SetWindowHidden(hidden)
		tt.Advance(time.Second)
		before := tt.Stats().Frames
		tt.Advance(time.Second)
		count := tt.Stats().Frames - before
		if hidden && count != 0 || !hidden && (count < 29 || count > 31) {
			t.Fatalf("hidden=%v, paints=%d", hidden, count)
		}
	}
}
