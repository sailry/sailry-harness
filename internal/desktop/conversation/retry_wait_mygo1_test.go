//go:build mygo1

package conversation_test

import (
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestRetryWaitBudgetShowsDistinctTerminalLabel(t *testing.T) {
	for _, language := range []string{"en", "zh-CN"} {
		t.Run(language, func(t *testing.T) {
			state := conversation.New()
			retry := &conversation.Retry{Attempt: 2, Limit: 9, Stopped: true, Reason: "chat_model_retry_wait_exhausted", Detail: "provider busy"}
			turns := []conversation.Turn{{ID: "stopped", User: "Task", Reply: conversation.Reply{Status: conversation.Failed,
				Blocks: []conversation.Block{{Kind: conversation.RetryBlock, Retry: retry}},
			}}}
			tester := ui.NewTester(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.Light)
				ui.Column().Style(st.Size(st.Fill)).Children(func() { conversation.View(c, state, "session", turns, &conversation.Session{}, noActions{}) })
			}, 800, 500)
			tester.SetLocale(language)
			tester.SetPreferences(ui.Preferences{ReduceMotion: true})
			tester.Frame()
			work, ok := tester.AccessByRole(ui.RoleButton, i18n.In(language, "turn_failed"))
			if !ok {
				t.Fatal("the failed turn has no work disclosure")
			}
			label := i18n.In(language, "chat_model_retry_wait_exhausted")
			if label == "chat_model_retry_wait_exhausted" || !tester.HasText(label) || !work.Expanded {
				t.Fatalf("failed work was folded or the wait budget has no translated terminal label: %q", tester.Texts())
			}
			for _, wrong := range []string{
				i18n.In(language, "chat_model_retry_exhausted"),
				i18n.In(language, "chat_model_reconnecting", "attempt", 2, "limit", 9),
				i18n.In(language, "chat_model_retried", "attempt", 2, "limit", 9),
				i18n.In(language, "chat_model_reconnecting", "attempt", 9, "limit", 9),
			} {
				if tester.HasText(wrong) {
					t.Fatalf("waiting budget was shown as %q: %q", wrong, tester.Texts())
				}
			}
			if retry.Attempt != 2 || retry.Exhausted {
				t.Fatal("rendering invented exhausted attempts")
			}
		})
	}
}

func TestWorkRegionFoldsOnlyAfterSuccessfulCompletion(t *testing.T) {
	for _, row := range []struct {
		name   string
		status conversation.RunStatus
		open   bool
	}{
		{"queued", conversation.Queued, true},
		{"running", conversation.Running, true},
		{"stopping", conversation.Stopping, true},
		{"unsynced", conversation.Unsynced, true},
		{"failed", conversation.Failed, true},
		{"cancelled", conversation.Cancelled, true},
		{"interrupted", conversation.Interrupted, true},
		{"continued", conversation.Continued, true},
		{"completed", conversation.Completed, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			state := conversation.New()
			state.CompactDisplay = true
			turns := []conversation.Turn{{ID: "turn", User: "Task", Reply: conversation.Reply{Status: row.status, Blocks: []conversation.Block{
				{Kind: conversation.ToolsBlock, Calls: []conversation.Call{{ID: "command", Name: "command", Label: "Command", Detail: "make check", Code: true}}},
				{Kind: conversation.TextBlock, Text: "Done"},
			}}}}
			tester := ui.NewTester(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.Light)
				ui.Column().Style(st.Size(st.Fill)).Children(func() { conversation.View(c, state, "session", turns, &conversation.Session{}, noActions{}) })
			}, 800, 500)
			tester.SetLocale("en")
			tester.SetPreferences(ui.Preferences{ReduceMotion: true})
			tester.Frame()
			// Concise display sums the run up rather than naming its command.
			if got := tester.HasText("Command"); got != row.open {
				t.Fatalf("work visible = %v, want %v: %q", got, row.open, tester.Texts())
			}
		})
	}
}

func TestRetryLabelDoesNotChangeWithActivity(t *testing.T) {
	for _, language := range []string{"en", "zh-CN"} {
		t.Run(language, func(t *testing.T) {
			state := conversation.New()
			retry := &conversation.Retry{Attempt: 1, Limit: 9}
			turns := []conversation.Turn{{ID: "retry", User: "Task", Reply: conversation.Reply{Status: conversation.Running,
				Blocks: []conversation.Block{{Kind: conversation.RetryBlock, Retry: retry}},
			}}}
			tester := ui.NewTester(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.Light)
				ui.Column().Style(st.Size(st.Fill)).Children(func() { conversation.View(c, state, "session", turns, &conversation.Session{}, noActions{}) })
			}, 800, 500)
			tester.SetLocale(language)
			tester.SetPreferences(ui.Preferences{ReduceMotion: true})
			tester.Frame()
			first := i18n.In(language, "chat_model_reconnecting", "attempt", 1, "limit", 9)
			if !tester.HasText(first) {
				t.Fatalf("active retry has no label: %q", tester.Texts())
			}
			retry.Attempt = 3
			state.NotifySession("session")
			tester.Frame()
			latest := i18n.In(language, "chat_model_reconnecting", "attempt", 3, "limit", 9)
			if !tester.HasText(latest) || tester.HasText(first) {
				t.Fatalf("retry counter did not update its row: %q", tester.Texts())
			}
			turns[0].Reply.Status = conversation.Completed
			state.NotifySession("session")
			tester.Frame()
			work, ok := tester.AccessByRole(ui.RoleButton, i18n.In(language, "turn_completed"))
			if !ok {
				t.Fatal("the completed turn has no work disclosure")
			}
			tester.ClickAt(ui.Point{X: work.Bounds.X + work.Bounds.W/2, Y: work.Bounds.Y + work.Bounds.H/2})
			tester.Frame()
			if !tester.HasText(latest) || tester.HasText(i18n.In(language, "chat_model_retried", "attempt", 3, "limit", 9)) {
				t.Fatalf("finishing the request renamed its retry row: %q", tester.Texts())
			}
		})
	}
}
