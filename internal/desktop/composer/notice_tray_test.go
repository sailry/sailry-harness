package composer_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestWarningNoticeTrayStacksAboveSurfaceAndTriggersAction(t *testing.T) {
	clicked := false
	notice := &composer.TrayNotice{
		Text:        "Choose a coordinator for this group chat first",
		ActionLabel: "Choose coordinator",
		OnAction:    func() { clicked = true },
		Warning:     true,
	}
	state := composer.New("demo")
	ctx := &composer.Context{Activity: composer.Activity{Connected: true}, MaxWidth: 700, Notice: notice}
	tt := trayOf(state, &owner{}, "en", func() *composer.Context { return ctx })
	tt.SetScale(1)
	settle(tt)

	if _, ok := tt.Find(notice.Text); !ok {
		t.Fatalf("notice text missing: %q", tt.Texts())
	}
	field, ok := tt.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
	if !ok {
		t.Fatalf("composer text field missing: %+v", tt.AccessAll())
	}
	btn, ok := tt.AccessByRole(ui.RoleButton, "Choose coordinator")
	if !ok {
		t.Fatalf("action button missing in %q", tt.Texts())
	}
	if btn.Bounds.Y+btn.Bounds.H > field.Bounds.Y-20 {
		t.Fatalf("notice tray action %+v sits too close to or overlaps composer surface (field %+v)", btn.Bounds, field.Bounds)
	}
	tt.ClickAt(btn.Bounds.Center())
	settle(tt)
	if !clicked {
		t.Fatal("clicking notice tray action button did not invoke OnAction")
	}

	ctx.Notice = nil
	state.Refresh(composer.NoticePart)
	settle(tt)
	if _, ok := tt.Find("Choose a coordinator for this group chat first"); ok {
		t.Fatal("notice tray did not hide when ctx.Notice became nil")
	}
}

func TestModelHintHasOneAction(t *testing.T) {
	for _, mode := range []string{"normal", "hidden", "profile"} {
		calls := 0
		hint := &composer.TrayNotice{Text: "This Bot needs a model", ActionLabel: "Choose a model", OnAction: func() { calls++ }, Warning: true, ModelHint: true}
		tt := tray("en", func() *composer.Context {
			return &composer.Context{
				Activity: composer.Activity{Connected: true}, MaxWidth: 700, Notice: hint,
				HideModelPicker: mode == "hidden", SingleModel: mode == "profile",
				Models: []composer.Model{{ID: "demo", Name: "Demo"}},
			}
		})
		settle(tt)
		count := 0
		for _, b := range tt.AccessAll() {
			if b.Role == ui.RoleButton && b.Name == hint.ActionLabel {
				count++
			}
		}
		if count != 1 || tt.HasText(hint.Text) {
			t.Fatalf("%s picker: %d actions, texts %v", mode, count, tt.Texts())
		}
		button, _ := tt.AccessByRole(ui.RoleButton, hint.ActionLabel)
		tt.MoveTo(button.Bounds.Center())
		tt.Frame()
		tt.Advance(time.Second)
		settle(tt)
		if !tt.HasText(hint.Text) {
			t.Fatalf("%s picker: model tooltip missing: %v", mode, tt.Texts())
		}
		if err := tt.Click(hint.ActionLabel); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if calls != 1 {
			t.Fatalf("model action invoked %d times", calls)
		}
	}
}

func TestNoticePressUsesCurrentActionAcrossPublications(t *testing.T) {
	state := composer.New("demo")
	var called int
	notice := func(version int) *composer.TrayNotice {
		return &composer.TrayNotice{Text: "Choose a coordinator", ActionLabel: "Choose", OnAction: func() { called = version }}
	}
	ctx := &composer.Context{Activity: composer.Activity{Connected: true}, Notice: notice(0)}
	tt := trayOf(state, &owner{}, "en", func() *composer.Context { return ctx })
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	for i, part := range []composer.Part{composer.QueuePart, composer.NoticePart} {
		b, ok := tt.AccessByRole(ui.RoleButton, "Choose")
		if !ok {
			t.Fatal("missing notice action")
		}
		at := b.Bounds.Center()
		tt.Press(at, 0)
		ctx.Notice = notice(i + 1)
		state.Refresh(part)
		tt.Frame()
		tt.Release(at)
		tt.Frame()
		if called != i+1 {
			t.Errorf("lost action across part %d: called %d", part, called)
		}
	}
}

func TestWelcomeStarterSurvivesNoticePublication(t *testing.T) {
	state := composer.New("demo")
	mounts, clicks := 0, 0
	ctx := &composer.Context{Activity: composer.Activity{Connected: true}, MaxWidth: 700, Welcome: &composer.WelcomeStrip{Height: 40, Draw: func(*ui.Context) {
		mounts++
		ui.Button("Starter").OnClick(func() { clicks++ })
	}}}
	tt := trayOf(state, &owner{}, "en", func() *composer.Context { return ctx })
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	b, ok := tt.AccessByRole(ui.RoleButton, "Starter")
	if !ok {
		t.Fatal("missing starter")
	}
	at := b.Bounds.Center()
	tt.Press(at, 0)
	for range 8 {
		state.Refresh(composer.NoticePart)
		tt.Frame()
	}
	tt.Release(at)
	tt.Frame()
	if mounts != 1 || clicks != 1 {
		t.Fatalf("starter mounted %d times and received %d clicks", mounts, clicks)
	}
	ctx.Notice = &composer.TrayNotice{Text: "Waiting for permission"}
	state.Refresh(composer.NoticePart)
	settle(tt)
	if tt.HasText("Starter") || !tt.HasText(ctx.Notice.Text) {
		t.Fatal("notice did not replace starter")
	}
	ctx.Notice = nil
	ctx.Welcome = &composer.WelcomeStrip{Height: 50, Draw: func(*ui.Context) { ui.Text("Another starter") }}
	state.Refresh(composer.NoticePart)
	settle(tt)
	if !tt.HasText("Another starter") {
		t.Fatal("starter did not reflect the new owner")
	}
}
