package conversation

import (
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestTurnResultRendersAboveAssistantFooter(t *testing.T) {
	s := New()
	sess := &Session{
		RenderTurnResult: func(c *ui.Context, turnID string) {
			if turnID == "turn-1" {
				ui.Box().Key("card").Style(st.Padding(8)).Children(func() {
					ui.Text("展示短片卡片")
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
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Dynamic(func() { s.turn(c, "sess-1", 0, &turn, 1, sess, still{}) })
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
				ui.Text("仅输入回合卡片")
			}
		},
	}
	turn := Turn{
		ID:        "turn-input-only",
		User:      "用户输入",
		InputOnly: true,
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Dynamic(func() { s.turn(c, "sess-1", 0, &turn, 1, sess, still{}) })
	}, 720, 420)
	tt.SetLocale("en")
	tt.Frame()

	if !tt.HasText("仅输入回合卡片") {
		t.Fatalf("expected fallback RenderTurnResult on InputOnly turn: %v", tt.Texts())
	}
}

func TestLiveResultKeepsCompletedReplySpacing(t *testing.T) {
	s := New()
	sess := &Session{RenderTurnResult: func(c *ui.Context, id string) { ui.Text("Result") }}
	turn := Turn{ID: "t", User: "Request", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: "Answer"}}}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		View(c, s, "session", []Turn{turn}, sess, still{})
	}, 720, 560)
	gap := func() float32 {
		tt.Frame()
		answerText := "Answer"

		reply, a := tt.Find(answerText)
		result, b := tt.Find("Result")
		if !a || !b {
			t.Fatal(tt.Texts())
		}
		return result.Y - reply.Y - reply.H
	}
	live := gap()
	turn.Reply.Status = Completed
	s.UpdateSession("session", []Turn{turn}, sess, still{})
	if done := gap(); live != done || live > workGap {
		t.Fatalf("live gap %v, completed %v", live, done)
	}
}

func TestTurnResultOutsideWorkDisclosure(t *testing.T) {
	s := New()
	sess := &Session{RenderTurnResult: func(c *ui.Context, id string) { ui.Text("Result") }}
	turn := Turn{ID: "t", User: "Request", Reply: Reply{Status: Running, Phase: WaitingChildren, Waiting: 1, Blocks: []Block{{Kind: ReasoningBlock, Text: "Intermediate reasoning"}, {Kind: TextBlock, Text: "Answer"}}}}
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		View(c, s, "session", []Turn{turn}, sess, still{})
	}, 720, 560)
	tt.SetLocale("en")
	tt.Frame()
	header, h := tt.Find(i18n.In("en", "chat_running"))
	phase, p := tt.Find(i18n.In("en", "turn_waiting_child"))
	if !h || !p || phase.Y < header.Y+header.H {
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

func TestPhaseOutsideTimedDisclosure(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en"} {
		s := New()
		turn := Turn{ID: "t", User: "Request", Reply: Reply{
			Status: Running, Phase: Compacting, Elapsed: 110 * time.Second, PhaseElapsed: 92 * time.Second,
			Blocks: []Block{{Kind: ReasoningBlock, Text: "Intermediate reasoning"}, {Kind: TextBlock, Text: "Answer"}},
		}}
		sess := &Session{RenderTurnResult: func(c *ui.Context, id string) { ui.Text("Result") }}
		tt := ui.NewTester(func() {
			c := ui.Current()
			theme.Apply(c, "", theme.Dark)
			View(c, s, "session", []Turn{turn}, sess, still{})
		}, 360, 420)
		tt.SetLocale(locale)
		for _, open := range []bool{true, false, true} {
			s.setWork("session", "work-t", open)
			tt.Frame()
			header, h := tt.Find(i18n.In(locale, "chat_running"))
			elapsed, e := tt.Find(Elapsed(turn.Reply.Elapsed))
			label := i18n.In(locale, "turn_compacting") + " " + Elapsed(turn.Reply.PhaseElapsed)
			phase, p := tt.Find(label)
			answer, a := tt.Find("Answer")
			result, hasResult := tt.Find("Result")
			if !a || !hasResult || !p || result.Y < answer.Y+answer.H || phase.Y < result.Y+result.H {
				t.Fatalf("open=%v: answer %v, result %v, phase %v: %v", open, answer, result, phase, tt.Texts())
			}
			count := 0
			for _, text := range tt.Texts() {
				if text == label {
					count++
				}
			}
			if !h || !e || !p || count != 1 || phase.Y < max(header.Y+header.H, elapsed.Y+elapsed.H) || tt.HasText(i18n.In(locale, "turn_reasoning")) != open {
				t.Fatalf("open=%v: header %v, elapsed %v, phase %v: %v", open, header, elapsed, phase, tt.Texts())
			}
		}
		turn.Reply.Phase = WaitingController
		s.UpdateSession("session", []Turn{turn}, sess, still{})
		tt.Frame()
		phase, p := tt.Find(i18n.In(locale, "turn_waiting_controller"))
		header, h := tt.Find(i18n.In(locale, "chat_running"))
		if !h || !p || phase.Y < header.Y+header.H {
			t.Fatal(tt.Texts())
		}
		turn.Reply.Status, turn.Reply.Phase = Completed, Compacting
		s.UpdateSession("session", []Turn{turn}, sess, still{})
		tt.Frame()
		if tt.HasText(i18n.In(locale, "turn_compacting") + " " + Elapsed(turn.Reply.PhaseElapsed)) {
			t.Fatal(tt.Texts())
		}
	}
}

func TestWaitingChildrenBelowTimedStatusWithoutAnswer(t *testing.T) {
	for _, waiting := range []int{1, 2} {
		s := New()
		turn := Turn{ID: "t", User: "Request", Reply: Reply{
			Status: Running, Phase: WaitingChildren, Waiting: waiting, Elapsed: 9*time.Minute + 6*time.Second,
		}}
		tt := ui.NewTester(func() {
			c := ui.Current()
			theme.Apply(c, "", theme.Dark)
			View(c, s, "session", []Turn{turn}, &Session{}, still{})
		}, 720, 300)
		tt.SetLocale("en")
		tt.Frame()
		header, h := tt.Find(i18n.In("en", "chat_running"))
		elapsed, e := tt.Find(Elapsed(turn.Reply.Elapsed))
		label := "turn_waiting_child"
		if waiting > 1 {
			label = "turn_waiting_children"
		}
		phase, p := tt.Find(i18n.In("en", label, "count", waiting))
		if !h || !e || !p || header.Y != elapsed.Y || phase.Y < header.Y+header.H || phase.Y > header.Y+header.H+rowHeight(14) {
			t.Fatalf("waiting=%d: header %v, elapsed %v, phase %v: %v", waiting, header, elapsed, phase, tt.Texts())
		}
	}
}

// The initial model activity belongs on its own line. Once the first
// output arrives it leaves no empty row ahead of the turn result.
func TestModelPhaseBelowStatus(t *testing.T) {
	for _, phase := range []Phase{PhaseNone, Thinking, AwaitingResponse, Generating} {
		s := New()
		turn := Turn{ID: "t", User: "Request", Reply: Reply{Status: Running, Phase: phase, Elapsed: 5 * time.Second}}
		tt := ui.NewTester(func() {
			c := ui.Current()
			theme.Apply(c, "", theme.Dark)
			View(c, s, "session", []Turn{turn}, &Session{}, still{})
		}, 720, 300)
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
		turn.Reply.Blocks = []Block{{Kind: TextBlock, Text: "Earlier"}}
		s.UpdateSession("session", []Turn{turn}, &Session{}, still{})
		tt.Frame()
		answer, ok := tt.Find("Earlier")
		if !ok {
			answer, ok = tt.Find("Ear")
		}
		activity, a = tt.Find(i18n.In("zh-CN", label))
		wantTrailing := phase == PhaseNone || phase == Thinking
		if !ok || wantTrailing != a || wantTrailing && activity.Y < answer.Y+answer.H {
			t.Fatalf("phase %v trailing activity = %v at %v after answer %v: %v", phase, a, activity, answer, tt.Texts())
		}
	}
}
