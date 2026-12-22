package composer_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestStopPressSurvivesDraftAndWindowRefresh(t *testing.T) {
	uitest.Parallel(t)
	state := composer.New("")
	state.Running = true
	ctx := &composer.Context{}
	owner := &stopper{}
	tt := trayOf(state, owner, "en", func() *composer.Context { return ctx })
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	for i, refresh := range []func(){
		func() { state.Draft = "Another prompt"; state.Refresh(composer.DraftPart) },
		func() { state.Refresh() },
	} {
		b, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "chat_stop"))
		if !ok {
			t.Fatalf("missing stop button: %q", tt.Texts())
		}
		at := b.Bounds.Center()
		tt.Press(at, 0)
		refresh()
		tt.Frame()
		tt.Release(at)
		tt.Frame()
		if owner.stopped != i+1 {
			t.Fatalf("lost stop press on publication %d", i)
		}
	}
}

func TestStopPressCannotFollowNextTurn(t *testing.T) {
	uitest.Parallel(t)
	state := composer.New("")
	state.Running = true
	state.SyncStopTarget("first", false)
	ctx := &composer.Context{}
	owner := &stopper{}
	tt := trayOf(state, owner, "en", func() *composer.Context { return ctx })
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	label := i18n.In("en", "chat_stop")
	b, ok := tt.AccessByRole(ui.RoleButton, label)
	if !ok {
		t.Fatal("missing stop button")
	}
	at := b.Bounds.Center()
	tt.Press(at, 0)
	state.SyncStopTarget("second", false)
	tt.Frame()
	tt.Release(at)
	tt.Frame()
	if owner.stopped != 0 {
		t.Fatal("releasing a press from the previous run stopped its successor")
	}
	tt.ClickAt(at)
	tt.Frame()
	if owner.stopped != 1 {
		t.Fatal("new turn cannot be stopped")
	}
	state.SetStopRequested("second", true)
	state.SetStopRequested("first", false)
	tt.Frame()
	if !state.Stopping("second") {
		t.Fatal("a stale failure released a newer request")
	}
}

func TestSendTracksSubagentActivity(t *testing.T) {
	uitest.Parallel(t)
	state := composer.New("")
	ctx := &composer.Context{}
	tt := trayOf(state, &stopper{}, "en", func() *composer.Context { return ctx })
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	for _, active := range []bool{true, false} {
		state.Stoppable = active
		state.Refresh(composer.ActivityPart)
		tt.Frame()
		if _, found := tt.AccessByRole(ui.RoleButton, i18n.In("en", "subagent_stop")); found != active {
			t.Fatalf("subagent running=%v, button visible=%v: %q", active, found, tt.Texts())
		}
	}
}

func TestPreviewStopCannotTargetChildren(t *testing.T) {
	uitest.Parallel(t)
	state := composer.New("")
	state.Stoppable = true
	ctx := &composer.Context{}
	actions := &stopper{}
	tt := trayOf(state, actions, "en", func() *composer.Context { return ctx })
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	state.SyncStopPreview()
	tt.Frame()
	label := i18n.In("en", "subagent_stop")
	if b, ok := tt.AccessByRole(ui.RoleButton, label); !ok || !b.Disabled || state.Stops() || state.Escape(actions) || actions.stopped != 0 {
		t.Fatal("preview authorized stopping subagents")
	}
	state.SyncStopTarget("", false)
	tt.Frame()
	if b, ok := tt.AccessByRole(ui.RoleButton, label); !ok || b.Disabled || !state.Escape(actions) || actions.stopped != 1 {
		t.Fatal("live subagent stop stayed disabled")
	}
}
