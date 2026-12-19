//go:build mygo1

package composer_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestRunningSendModeKeys(t *testing.T) {
	t.Run("default Enter guides and Tab queues while running", func(t *testing.T) {
		uitest.Parallel(t)
		ctx := &composer.Context{EnterQueuesWhenRunning: false}
		tt, s, actions := recipientComposer(t, ctx)
		s.Running = true
		s.Refresh(composer.RunPart)
		tt.Frame()

		tt.Type("steer now")
		tt.Frame()
		recipientKey(tt, ui.KeyEnter)
		if len(actions.guided) != 1 || actions.guided[0].Text != "steer now" || len(actions.queued) != 0 {
			t.Fatalf("default Enter while running: guided=%v queued=%v, want guided=[steer now]", actions.guided, actions.queued)
		}

		tt.Type("queue next")
		tt.Frame()
		recipientKey(tt, ui.KeyTab)
		if len(actions.queued) != 1 || actions.queued[0].Text != "queue next" || len(actions.guided) != 1 {
			t.Fatalf("default Tab while running: guided=%v queued=%v, want queued=[queue next]", actions.guided, actions.queued)
		}
	})

	t.Run("swapped Enter queues and Tab guides while running", func(t *testing.T) {
		uitest.Parallel(t)
		ctx := &composer.Context{EnterQueuesWhenRunning: true}
		tt, s, actions := recipientComposer(t, ctx)
		s.Running = true
		s.Refresh(composer.RunPart)
		tt.Frame()

		tt.Type("queue on enter")
		tt.Frame()
		recipientKey(tt, ui.KeyEnter)
		if len(actions.queued) != 1 || actions.queued[0].Text != "queue on enter" || len(actions.guided) != 0 {
			t.Fatalf("swapped Enter while running: guided=%v queued=%v, want queued=[queue on enter]", actions.guided, actions.queued)
		}

		tt.Type("guide on tab")
		tt.Frame()
		recipientKey(tt, ui.KeyTab)
		if len(actions.guided) != 1 || actions.guided[0].Text != "guide on tab" || len(actions.queued) != 1 {
			t.Fatalf("swapped Tab while running: guided=%v queued=%v, want guided=[guide on tab]", actions.guided, actions.queued)
		}
	})

	t.Run("swapped still sends on Enter and queues on Tab when idle", func(t *testing.T) {
		uitest.Parallel(t)
		ctx := &composer.Context{EnterQueuesWhenRunning: true}
		tt, s, actions := recipientComposer(t, ctx)
		s.Running = false
		s.Refresh(composer.RunPart)
		tt.Frame()

		tt.Type("normal send")
		tt.Frame()
		recipientKey(tt, ui.KeyEnter)
		if len(actions.sent) != 1 || actions.sent[0].Text != "normal send" || len(actions.queued) != 0 || len(actions.guided) != 0 {
			t.Fatalf("idle Enter with swapped mode: sent=%v guided=%v queued=%v", actions.sent, actions.guided, actions.queued)
		}

		tt.Type("idle queue")
		tt.Frame()
		recipientKey(tt, ui.KeyTab)
		if len(actions.queued) != 1 || actions.queued[0].Text != "idle queue" || len(actions.guided) != 0 {
			t.Fatalf("idle Tab with swapped mode: sent=%v guided=%v queued=%v", actions.sent, actions.guided, actions.queued)
		}
	})
}

func TestLongTaskQueueAndGuidanceUseTheirOwnModel(t *testing.T) {
	for _, name := range []string{"default", "swapped"} {
		t.Run(name, func(t *testing.T) {
			uitest.Parallel(t)
			ctx := &composer.Context{EnterQueuesWhenRunning: name == "swapped", LongTaskMode: new(true)}
			tt, s, actions := recipientComposer(t, ctx)
			queue, guide := ui.KeyTab, ui.KeyEnter
			if ctx.EnterQueuesWhenRunning {
				queue, guide = guide, queue
			}
			s.Running = true
			s.Refresh(composer.RunPart)
			ctx.Models[0].NoTools = true
			s.Refresh(composer.ToolbarPart)
			tt.Frame()
			tt.Type("guidance")
			tt.Frame()
			recipientKey(tt, queue)
			if len(actions.queued) != 0 || s.Draft != "guidance" {
				t.Fatal("queued a normal turn despite the long task preference")
			}
			recipientKey(tt, guide)
			if len(actions.guided) != 1 || actions.guided[0].LongTask || actions.guided[0].Text != "guidance" {
				t.Fatalf("guidance changed or depended on the next model: %+v", actions.guided)
			}
			ctx.Models[0].NoTools = false
			s.Refresh(composer.ToolbarPart)
			tt.Frame()
			tt.Type("next turn")
			tt.Frame()
			recipientKey(tt, queue)
			if len(actions.queued) != 1 || !actions.queued[0].LongTask || !*ctx.LongTaskMode {
				t.Fatalf("queued turn lost the preference: %+v", actions.queued)
			}
		})
	}
}
