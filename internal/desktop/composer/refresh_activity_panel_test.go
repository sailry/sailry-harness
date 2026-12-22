package composer_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type activityPanelActions struct {
	owner
	stopped string
}

func (a *activityPanelActions) StopCommand(id string) { a.stopped = id }

func clickActivity(t *testing.T, tt *ui.Tester, key string) {
	t.Helper()
	name := i18n.In("en", key) + ": " + i18n.In("en", "chat_running")
	trigger, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("missing %q in %q", name, tt.Texts())
	}
	tt.ClickAt(trigger.Bounds.Center())
	settle(tt)
}

func TestCommandPanelKeepsStopDuringOutput(t *testing.T) {
	uitest.Parallel(t)
	state := composer.New("")
	actions := &activityPanelActions{}
	ctx := &composer.Context{Activity: composer.Activity{Connected: true, Commands: []composer.Command{
		{ID: "task", Command: "build", Started: time.Unix(0, 0), Output: "First line"},
	}}}
	tt := trayOf(state, actions, "en", func() *composer.Context { return ctx })
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	clickActivity(t, tt, "background_one")
	if err := tt.Click("build"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	label := i18n.In("en", "background_end")
	stop, ok := tt.AccessByRole(ui.RoleButton, label)
	if !ok || !tt.HasText("First line") {
		t.Fatal(tt.Texts())
	}
	at := stop.Bounds.Center()
	tt.Press(at, 0)
	ctx.Activity.Commands[0].Output = "Latest line"
	state.Refresh(composer.ActivityPart)
	tt.Frame()
	tt.Release(at)
	settle(tt)
	if actions.stopped != "task" || !tt.HasText("Latest line") || tt.HasText("First line") {
		t.Fatalf("lost stop or stale command output: stopped=%q %q", actions.stopped, tt.Texts())
	}
	tt.Press(at, 0)
	ctx.Activity.Commands[0].ID = "replacement"
	state.Refresh(composer.ActivityPart)
	tt.Frame()
	tt.Release(at)
	settle(tt)
	if actions.stopped != "task" || tt.HasText("Latest line") {
		t.Fatal("replaced command inherited the previous press or disclosure")
	}
	if err := tt.Click("build"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	state.ActivityCallbacks = &composer.ActivityCallbacks{
		CommandBusy:  func(string) bool { return true },
		CommandError: func(string) bool { return true },
	}
	state.Refresh(composer.ActivityPart)
	settle(tt)
	if stop, ok := tt.AccessByRole(ui.RoleButton, label); !ok || !stop.Disabled || !tt.HasText(i18n.In("en", "background_unavailable")) || tt.HasText("Latest line") {
		t.Fatalf("command callbacks not updated: %q", tt.Texts())
	}
}

func TestChildPanelKeepsCurrentStop(t *testing.T) {
	uitest.Parallel(t)
	state := composer.New("")
	ctx := &composer.Context{Activity: composer.Activity{Connected: true, Children: []conversation.Child{
		{ID: "child", Turn: "first", Title: "Planning", Status: conversation.ChildRunning},
	}}}
	var stopped string
	callbacks := func(version string) *composer.ActivityCallbacks {
		return &composer.ActivityCallbacks{
			StopChild:    func(id string) { stopped = version + id },
			ChildElapsed: func(string, time.Time) string { return version },
		}
	}
	state.ActivityCallbacks = callbacks("before")
	tt := trayOf(state, &owner{}, "en", func() *composer.Context { return ctx })
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	clickActivity(t, tt, "composer_subagent_one")
	label := i18n.In("en", "subagent_stop")
	stop, ok := tt.AccessByRole(ui.RoleButton, label)
	if !ok || !tt.HasText("before") {
		t.Fatalf("missing child stop: %q", tt.Texts())
	}
	at := stop.Bounds.Center()
	tt.Press(at, 0)
	state.ActivityCallbacks = callbacks("after")
	state.Refresh(composer.ActivityPart)
	tt.Frame()
	tt.Release(at)
	settle(tt)
	if stopped != "afterchild" || !tt.HasText("after") {
		t.Fatalf("lost stop or stale callback: stopped=%q %q", stopped, tt.Texts())
	}
	state.ActivityCallbacks.ChildBusy = func(string) bool { return true }
	state.Refresh(composer.ActivityPart)
	settle(tt)
	if stop, ok := tt.AccessByRole(ui.RoleButton, label); !ok || !stop.Disabled {
		t.Fatal("child busy state did not disable stop")
	}
	state.ActivityCallbacks = nil
	state.Refresh(composer.ActivityPart)
	settle(tt)
	if _, ok := tt.AccessByRole(ui.RoleButton, label); ok || tt.HasText("after") {
		t.Fatal("retained a withdrawn callback")
	}
}

func TestDraftRecoveryKeepsPressAcrossActivity(t *testing.T) {
	uitest.Parallel(t)
	state := composer.New("")
	state.KeepFailedDraft(composer.Message{Text: "Draft to recover"}, false)
	tt := trayOf(state, &owner{}, "en", func() *composer.Context { return &composer.Context{} })
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	label := i18n.In("en", "chat_restore_draft")
	trigger, ok := tt.AccessByRole(ui.RoleButton, label)
	if !ok {
		t.Fatal(tt.Texts())
	}
	at := trigger.Bounds.Center()
	tt.Press(at, 0)
	state.Refresh(composer.ActivityPart)
	tt.Frame()
	tt.Release(at)
	settle(tt)
	if !tt.HasText("Draft to recover") {
		t.Fatal("activity dropped the restore press")
	}
}
