package conversation

import (
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestFollowOutgoingOnlyMovesSendingSlot(t *testing.T) {
	s := New()
	s.Split = true
	turns := transcriptHistory(40)
	session := &Session{}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Row().Style(st.Size(st.Fill)).Children(func() {
			for _, slot := range []string{"chat", "dock"} {
				ui.Column().Style(st.Grow(1), st.MinWidth(0), st.Height(st.Fill)).Children(func() { DockedSlot(c, s, slot, "chat", turns, session, still{}, nil) })
			}
		})
	}, 1200, 620, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()
	main, dock := s.List("chat"), s.List("dock")
	main.ScrollTo(5, st.Start)
	dock.ScrollTo(8, st.Start)
	tt.Frame()
	tt.Frame()
	first, _ := main.Visible()
	if main.AtEnd() || dock.AtEnd() {
		t.Fatal("fixture did not leave the end")
	}
	s.FollowOutgoing("dock", "chat")
	turns = append(turns, Turn{ID: "sent", User: "Message with image", Images: []Image{{ID: "test", Name: "Photo", Width: 500, Height: 300}}, Arriving: true, InputOnly: true, Delivery: Sending})
	for _, slot := range []string{"chat", "dock"} {
		s.UpdateSlot(slot, "chat", turns, session, still{})
	}
	tt.Frame()
	if next, _ := main.Visible(); next != first || main.AtEnd() || !dock.AtEnd() {
		t.Fatalf("main %d -> %d, dock at end %t", first, next, dock.AtEnd())
	}
	sending, waiting := i18n.In("en", "turn_sending"), i18n.In("en", "turn_queued")
	if !tt.HasText(sending) || tt.HasText(waiting) {
		t.Fatalf("wrong initial delivery state: %q", tt.Texts())
	}
	turns[len(turns)-1].Delivery = WaitingToStart
	s.UpdateSlot("dock", "chat", turns, session, still{})
	tt.Frame()
	if !tt.HasText(waiting) || tt.HasText(sending) {
		t.Fatalf("delivery did not advance: %q", tt.Texts())
	}
	if next, _ := main.Visible(); next != first || !dock.AtEnd() {
		t.Fatal("admission moved the sibling pane or lost the outgoing message")
	}
}
