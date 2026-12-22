package conversation

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// A mounted desk has its own feed identity. Live returns zero for the
// ordinary generation and rebinds the same action target on each delivery.
type dockedLiveActions struct {
	dockedFeedActions
	quote func(string)
}

func (*dockedLiveActions) TranscriptGeneration() uint64 { return 0 }
func (a *dockedLiveActions) Quote(text string)          { a.quote(text) }

func TestDockedSelectionDuringOutput(t *testing.T) {
	const slot, id = "desk/chat", "chat"
	const selected = "Keep this sentence selected"
	for _, row := range []string{"completed", "streaming"} {
		t.Run(row, func(t *testing.T) {
			s, a := New(), &dockedLiveActions{}
			a.generation, a.catalog = 1, 7
			session := Session{DefaultSpeaker: "Group", HideTurnMenus: true, HideTurnChanges: true}
			session.DefaultSpeakerAvatar = func(*ui.Context, float32) { t.Fatal("named speaker used default avatar") }
			turns := []Turn{
				{ID: "first", User: "Previous", Reply: Reply{Blocks: []Block{{Label: "Sender", SpeakerRole: "role", SourceTurn: "first", Text: selected}}}},
				{ID: "last", User: "Continue", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Label: "Sender", SpeakerRole: "role", SourceTurn: "last", Text: "Streaming"}}}},
			}
			if row == "streaming" {
				turns[0].Reply.Blocks[0].Text = "Earlier answer"
				turns[1].Reply.Blocks[0].Text = selected + "\n\nStreaming"
			}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				DockedSlot(c, s, slot, id, turns, &session, a, nil)
			}, 960, 720, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			tt.Frame()
			line, ok := tt.Find(selected)
			if !ok {
				t.Fatal(tt.Texts())
			}
			before := len(tt.Remakes())
			update := func() {
				a.generation++
				next := session
				turns[1].Reply.Blocks[0].Text += " step"
				s.UpdateSlot(slot, id, turns, &next, a)
				tt.Frame()
				tt.Frame()
			}
			end := ui.Point{X: line.X + line.W - 1, Y: line.Center().Y}
			tt.Press(ui.Point{X: line.X + 1, Y: end.Y}, 0)
			tt.MoveTo(line.Center())
			update()
			tt.MoveTo(end)
			tt.Frame()
			tt.Release(end)
			tt.Frame()
			tt.Frame()
			quote := func(disabled bool) ui.Rect {
				t.Helper()
				b, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "message_quote"))
				if !ok || b.Disabled != disabled {
					t.Fatalf("quote found=%v disabled=%v, want disabled=%v", ok, b.Disabled, disabled)
				}
				return b.Bounds
			}
			bounds := quote(false)
			for range 3 {
				update()
				if quote(false) != bounds {
					t.Fatal("quote moved while streaming")
				}
			}
			session.ReadOnly = true
			update()
			quote(true)
			session.ReadOnly = false
			update()
			point := quote(false).Center()
			tt.Press(point, 0)
			tt.Frame()
			update()
			var quoted string
			a.quote = func(text string) { quoted = text }
			tt.Release(point)
			tt.Frame()
			tail := strings.TrimPrefix(turns[1].Reply.Blocks[0].Text, selected+"\n\n")
			if quoted != Quote(selected) || !tt.HasText(tail) {
				t.Fatalf("quoted=%q texts=%q", quoted, tt.Texts())
			}
			for _, r := range tt.Remakes()[before:] {
				if strings.Contains(r.At, "/conversation/transcript_list.go:") && r.Remade() {
					t.Fatalf("named reply replaced during append: %+v", r)
				}
			}
		})
	}
}

func TestDockedStreamProjectionChanges(t *testing.T) {
	const slot, id = "desk/chat", "chat"
	s, a := New(), &dockedLiveActions{}
	a.generation, a.catalog = 1, 7
	session := Session{DefaultSpeaker: "Group", HideTurnMenus: true, HideTurnChanges: true}
	source := Block{Label: "Sender", SpeakerRole: "role", SourceTurn: "turn", Text: "Open [report](app://42) here."}
	turns := []Turn{{ID: "turn", User: "Task", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{source}}}}
	var role string
	s.SpeakerRoleAvatar = func(_ *ui.Context, _, id string, _ float32) bool { role = id; return true }
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		DockedSlot(c, s, slot, id, turns, &session, a, nil)
	}, 960, 720, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	update := func(remake bool) {
		t.Helper()
		before := len(tt.Remakes())
		next := session
		s.UpdateSlot(slot, id, turns, &next, a)
		tt.Frame()
		tt.Frame()
		changed := false
		for _, r := range tt.Remakes()[before:] {
			if strings.Contains(r.At, "/conversation/transcript_list.go:") && r.Remade() {
				changed = true
			}
		}
		if changed != remake {
			t.Fatalf("row replaced=%v, want %v: %+v", changed, remake, tt.Remakes()[before:])
		}
	}
	r := &turns[0].Reply
	var opened string
	session.OpenTurnLink = func(_ *ui.Context, session, turn, link string) bool {
		opened = session + "/" + turn + "/" + link
		return true
	}
	a.generation++
	r.Blocks[0].Text += " Next."
	update(false)
	link, ok := tt.AccessByRole(ui.RoleLink, "report")
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.ClickAt(link.Bounds.Center())
	if opened != "chat/turn/app://42" {
		t.Fatalf("link delivered to %q", opened)
	}
	session.Diagnostic = &Diagnostic{Title: "First failure"}
	update(false)
	session.Diagnostic.Title = "Updated failure"
	update(false)
	if !tt.HasText("Updated failure") || tt.HasText("First failure") {
		t.Fatal(tt.Texts())
	}
	session.Diagnostic = nil
	update(false)
	a.catalog++
	update(true)
	r.Blocks[0].SpeakerRole = "new-role"
	update(true)
	if role != "new-role" {
		t.Fatal("stale speaker identity")
	}
	r.Blocks[0].Label = "Another"
	update(true)
	if !tt.HasText("Another") {
		t.Fatal(tt.Texts())
	}
	previous := a
	a = &dockedLiveActions{dockedFeedActions: previous.dockedFeedActions}
	update(true)
	r.Status, r.Phase = Completed, PhaseNone
	update(true)
	if !tt.HasText(i18n.In("en", StatusKey(Completed))) {
		t.Fatal(tt.Texts())
	}
	a.generation++
	update(false)
	turns[0].Controls.NoEdit = true
	update(false)
	if edit, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "message_edit")); !ok || !edit.Disabled {
		t.Fatal("edit permission did not change")
	}
	turns[0].Controls.NoEdit = false
	update(false)
	if err := tt.Click(i18n.In("en", "message_edit")); err != nil {
		t.Fatal(err)
	}
	if previous.edited != "" || a.edited != "turn" {
		t.Fatal("stale action target")
	}
	r.Status, r.Phase = Running, Generating
	update(true)
	a.generation = 0
	update(true)
	update(true)
	a.generation = 3
	update(true)
	// An embed can become recognizable across a delta boundary.
	r.Blocks[0].Text += "\n\n!"
	update(false)
	r.Blocks[0].Text += "[preview](file:///image)"
	update(true)
	update(true)
	r.Blocks[0].Text = "Plain text"
	update(true)
	update(false)
	r.Blocks[0].Label = ""
	session.DefaultSpeakerAvatar = func(*ui.Context, float32) { ui.Text("Old") }
	update(true)
	session.DefaultSpeaker = "New group"
	session.DefaultSpeakerAvatar = func(*ui.Context, float32) { ui.Text("New") }
	update(true)
	if !tt.HasText("New group") || !tt.HasText("New") || tt.HasText("Old") {
		t.Fatal(tt.Texts())
	}
}
