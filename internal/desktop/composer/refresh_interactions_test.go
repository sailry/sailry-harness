package composer_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestApprovalRefreshRetainsPressAndUsesCurrentRetry(t *testing.T) {
	uitest.Parallel(t)
	state := composer.New("")
	ctx := &composer.Context{}
	retried := 0
	publish := func(version int) {
		ctx.Interactions.Approvals = []composer.Approval{{ID: "task", Title: "Inspect history", Failed: true, Reload: func() { retried = version }}}
		state.Refresh(composer.InteractionPart)
	}
	publish(1)
	tt := trayOf(state, &owner{}, "en", func() *composer.Context { return ctx })
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	if err := tt.Click(i18n.In("en", "approval_live_count", "count", 1)); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	btn, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "chat_retry"))
	if !ok {
		t.Fatalf("missing retry: %q", tt.Texts())
	}
	point := btn.Bounds.Center()
	tt.Press(point, 0)
	publish(2)
	tt.Frame()
	tt.Release(point)
	settle(tt)
	if retried != 2 {
		t.Fatalf("retry lost the press or used an obsolete callback: %d", retried)
	}
	ctx.Interactions.Approvals[0].Failed = false
	ctx.Interactions.Approvals[0].Title = "Read history"
	state.Refresh(composer.InteractionPart)
	settle(tt)
	if !tt.HasText("Read history") || tt.HasText("Inspect history") {
		t.Fatalf("lost approval change: %q", tt.Texts())
	}
}

func TestQuestionKeepsSelectionAcrossSiblingUpdates(t *testing.T) {
	uitest.Parallel(t)
	state := composer.New("")
	ctx := &composer.Context{Interactions: composer.Interactions{Approvals: []composer.Approval{{ID: "a", Title: "Read"}}, Question: &composer.Ask{ID: "q", Prompt: "Name"}}}
	tt := trayOf(state, &owner{}, "en", func() *composer.Context { return ctx })
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	if err := tt.Click(i18n.In("en", "question_reply")); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	input := i18n.In("en", "interaction_input")
	if err := tt.Focus(input); err != nil {
		t.Fatal(err)
	}
	tt.Type("Ada")
	tt.Key(ui.Shift, ui.KeyLeft)
	tt.Frame()
	ctx.Interactions.Approvals[0].Busy = true
	state.Refresh(composer.InteractionPart)
	tt.Frame()
	tt.Type("x")
	tt.Frame()
	field, ok := tt.AccessByRole(ui.RoleTextField, input)
	if !ok || !tt.Focused(input) || field.Value != "Adx" {
		t.Fatalf("sibling update disturbed focused selection: %+v, focus=%v", field, tt.Focused(input))
	}
	ctx.Interactions.Approvals = nil
	state.Refresh(composer.InteractionPart)
	tt.Frame()
	ctx.Interactions.Question.Prompt = "Updated prompt"
	state.Refresh(composer.InteractionPart)
	settle(tt)
	if !tt.HasText("Updated prompt") || tt.HasText("Name") {
		t.Fatalf("question stayed stale: %q", tt.Texts())
	}
}
