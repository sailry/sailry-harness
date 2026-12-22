package conversation

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestRetryProgressKeepsDisclosure(t *testing.T) {
	for _, lang := range []string{"zh-CN", "en"} {
		t.Run(lang, func(t *testing.T) {
			s, session, actions := New(), &Session{}, &publishedFeed{}
			actions.generation, actions.revision = 1, 1
			retry := &Retry{Request: "model", Attempt: 1, Limit: 10, Detail: "provider busy", Reason: "chat_model_quota_wait"}
			turns := []Turn{{ID: "task", User: "Hello", Reply: Reply{Status: Running, Phase: AwaitingResponse,
				Blocks: []Block{{Kind: RetryBlock, Retry: retry}},
			}}}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				View(c, s, "chat", turns, session, actions)
			}, 900, 620, lang)
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			update := func() {
				t.Helper()
				actions.generation++
				checkRowRefresh(t, tt, false, func() { s.UpdateSession("chat", turns, session, actions) })
			}
			quota := i18n.In(lang, retry.Reason)
			count := i18n.In(lang, "chat_model_reconnecting", "attempt", 1, "limit", 10)
			if !tt.HasText(quota) {
				t.Fatalf("missing initial quota wait: %q", tt.Texts())
			}
			retry.Progress = "chat_model_retry_sending"
			update()
			buttons := rowButtons(tt, count)
			if len(buttons) != 1 || !tt.HasText(i18n.In(lang, retry.Progress)) || tt.HasText(quota) {
				t.Fatalf("resend kept the quota wait: %q", tt.Texts())
			}
			point := buttons[0].Bounds.Center()
			tt.Press(point, 0)
			retry.Progress = "chat_model_retry_waiting"
			update()
			tt.Release(point)
			tt.Frame()
			if !tt.HasText(retry.Detail) || !tt.HasText(i18n.In(lang, retry.Progress)) {
				t.Fatalf("press lost across response headers: %q", tt.Texts())
			}
			for _, step := range []struct {
				phase Phase
				key   string
			}{{Thinking, "turn_thinking"}, {Generating, "turn_generating"}} {
				turns[0].Reply.Phase, retry.Progress = step.phase, step.key
				if step.phase == Generating {
					turns[0].Reply.Blocks = append(turns[0].Reply.Blocks, Block{Kind: TextBlock, Text: "Hello!"})
				}
				update()
				if !tt.HasText(count) || !tt.HasText(retry.Detail) || !tt.HasText(i18n.In(lang, step.key)) || tt.HasText(i18n.In(lang, "chat_model_retry_waiting")) {
					t.Fatalf("wrong retry state during %s: %q", step.key, tt.Texts())
				}
			}
			start := len(tt.Remakes())
			for range 12 {
				turns[0].Reply.Blocks[1].Text += " more"
				update()
			}
			for _, remake := range tt.Remakes()[start:] {
				if remake.Remade() && strings.Contains(remake.At, "tools.go:") {
					t.Fatalf("token replaced the retry header: %+v", remake)
				}
			}
			retry.Progress = ""
			update()
			if !tt.HasText(retry.Detail) || !tt.HasText(count) || tt.HasText(i18n.In(lang, "turn_generating")) {
				t.Fatalf("lost history or retained draft progress: %q", tt.Texts())
			}
		})
	}
}
