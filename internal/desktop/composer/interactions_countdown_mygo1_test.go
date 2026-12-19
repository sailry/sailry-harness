//go:build mygo1

package composer

import (
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestInteractionCountdownKeepsQuestionFocus(t *testing.T) {
	uitest.Parallel(t)
	s := New("")
	q := &Ask{ID: "timed", Prompt: "Enter a name"}
	mounts := 0
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		q.AutoAtMs = c.Now().Add(2 * time.Second).UnixMilli()
		ui.Column().Style(style.Size(style.Fill), style.Justify(style.End)).Children(func() {
			ui.Dynamic(func() {
				mounts++
				s.ask(c, q, nil)
			})
		})
	}, 480, 400, "en")
	t.Cleanup(tt.Close)
	if err := tt.Click(i18n.In("en", "question_auto_choice", "seconds", 2)); err != nil {
		t.Fatal(err)
	}
	input := i18n.In("en", "interaction_input")
	if err := tt.Focus(input); err != nil {
		t.Fatal(err)
	}
	tt.Type("Ada")
	for _, label := range []string{i18n.In("en", "question_auto_choice", "seconds", 1), i18n.In("en", "question_reply")} {
		tt.Advance(time.Second)
		if mounts != 1 || !tt.Focused(input) || !tt.HasText(label) {
			t.Fatalf("mounts=%d focus=%v want %q in %q", mounts, tt.Focused(input), label, tt.Texts())
		}
	}
	if answer := s.answer(q); answer == nil || answer.Text != "Ada" {
		t.Fatalf("countdown lost draft: %+v", answer)
	}
}
