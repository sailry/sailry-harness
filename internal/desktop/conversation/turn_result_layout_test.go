package conversation

import (
	"testing"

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
