package conversation

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestTurnResultRendersAboveAssistantFooter(t *testing.T) {
	s := New()
	sess := &Session{
		RenderTurnResult: func(c *ui.Context, turnID string) {
			if turnID == "turn-1" {
				ui.Box(c.Key("card")).Padding(8).Children(func() {
					ui.Text(c, "展示短片卡片")
				})
			}
		},
	}
	turn := Turn{
		ID:   "turn-1",
		User: "生成短片",
		Reply: Reply{
			Status: Completed,
			Blocks: []Block{{Text: "已生成 4 秒产品推进展示短片。"}},
		},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		s.turn(c, "sess-1", 0, &turn, 1, sess, still{})
	}, 720, 560)
	tt.SetLocale("en")
	tt.Frame()

	replyBox, okReply := tt.Find("已生成 4 秒产品推进展示短片。")
	cardBox, okCard := tt.Find("展示短片卡片")
	copyBox, okCopy := tt.Find(i18n.In("en", "turn_copy"))
	if !okReply || !okCard || !okCopy {
		t.Fatalf("missing elements: reply=%v card=%v copy=%v texts=%v", okReply, okCard, okCopy, tt.Texts())
	}
	if !(replyBox.Y < cardBox.Y && cardBox.Y < copyBox.Y) {
		t.Fatalf("expected card between reply text and footer action bar: reply.Y=%.1f card.Y=%.1f copy.Y=%.1f", replyBox.Y, cardBox.Y, copyBox.Y)
	}
}

func TestTurnResultFallbackOnInputOnlyTurn(t *testing.T) {
	s := New()
	sess := &Session{
		RenderTurnResult: func(c *ui.Context, turnID string) {
			if turnID == "turn-input-only" {
				ui.Text(c, "仅输入回合卡片")
			}
		},
	}
	turn := Turn{
		ID:        "turn-input-only",
		User:      "用户输入",
		InputOnly: true,
	}
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		s.turn(c, "sess-1", 0, &turn, 1, sess, still{})
	}, 720, 420)
	tt.SetLocale("en")
	tt.Frame()

	if !tt.HasText("仅输入回合卡片") {
		t.Fatalf("expected fallback RenderTurnResult on InputOnly turn: %v", tt.Texts())
	}
}

func TestLiveResultKeepsCompletedReplySpacing(t *testing.T) {
	s := New()
	sess := &Session{RenderTurnResult: func(c *ui.Context, id string) { ui.Text(c, "Result") }}
	turn := Turn{ID: "t", User: "Request", Reply: Reply{Status: Running, Blocks: []Block{{Text: "Answer"}}}}
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		s.turn(c, "session", 0, &turn, 1, sess, still{})
	}, 720, 560)
	gap := func() float32 {
		tt.Frame()
		reply, a := tt.Find("Answer")
		result, b := tt.Find("Result")
		if !a || !b {
			t.Fatal(tt.Texts())
		}
		return result.Y - reply.Y - reply.H
	}
	live := gap()
	turn.Reply.Status = Completed
	if done := gap(); live != done || live > workGap {
		t.Fatalf("live gap %v, completed %v", live, done)
	}
}

func TestTurnResultOutsideWorkDisclosure(t *testing.T) {
	s := New()
	sess := &Session{RenderTurnResult: func(c *ui.Context, id string) { ui.Text(c, "Result") }}
	turn := Turn{ID: "t", User: "Request", Reply: Reply{Status: Running, Phase: WaitingChildren, Waiting: 1, Blocks: []Block{{Kind: ReasoningBlock, Text: "Intermediate reasoning"}, {Kind: TextBlock, Text: "Answer"}}}}
	tt := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		s.turn(c, "session", 0, &turn, 1, sess, still{})
	}, 720, 560)
	tt.SetLocale("en")
	tt.Frame()
	header, h := tt.Find(i18n.In("en", "chat_running"))
	phase, p := tt.Find(i18n.In("en", "turn_waiting_child"))
	if !h || !p || phase.Y >= header.Y+header.H || header.Y >= phase.Y+phase.H {
		t.Fatalf("status %v, phase %v: %v", header, phase, tt.Texts())
	}
	for _, open := range []bool{true, false, true} {
		s.setWork("session", "work-t", open)
		tt.Frame()
		if !tt.HasText("Result") || !tt.HasText("Answer") || tt.HasText(i18n.In("en", "turn_reasoning")) != open {
			t.Fatalf("open=%v: %v", open, tt.Texts())
		}
	}
}

// The initial model activity belongs on its own line. Once the first
// output arrives it leaves no empty row ahead of the turn result.
func TestModelPhaseBelowStatus(t *testing.T) {
	for _, phase := range []Phase{PhaseNone, Thinking, AwaitingResponse, Generating} {
		s := New()
		turn := Turn{ID: "t", User: "Request", Reply: Reply{Status: Running, Phase: phase, Elapsed: 5 * time.Second}}
		tt := ui.NewTester(func(c *ui.Context) {
			theme.Apply(c, "", theme.Dark)
			s.turn(c, "session", 0, &turn, 1, &Session{}, still{})
		}, 360, 300)
		tt.SetLocale("zh-CN")
		tt.Frame()
		label := "turn_thinking"
		if phase == AwaitingResponse {
			label = "turn_awaiting_response"
		} else if phase == Generating {
			label = "turn_generating"
		}
		header, h := tt.Find(i18n.In("zh-CN", "chat_running"))
		elapsed, e := tt.Find("5s")
		activity, a := tt.Find(i18n.In("zh-CN", label))
		rowOffset := header.Y - elapsed.Y
		if !h || !e || !a || rowOffset < -4 || rowOffset > 4 || activity.Y < header.Y+header.H {
			t.Fatalf("phase %v: header %v, elapsed %v, activity %v: %v", phase, header, elapsed, activity, tt.Texts())
		}
		turn.Reply.Blocks = []Block{{Kind: TextBlock, Text: "OK"}}
		tt.Frame()
		answer, ok := tt.Find("OK")
		if !ok || tt.HasText(i18n.In("zh-CN", label)) || answer.Y > activity.Y+activity.H {
			t.Fatalf("phase %v left space ahead of reply: %v %v", phase, answer, tt.Texts())
		}
	}
}
