package conversation

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type dockedResourceActions struct {
	dockedLiveActions
	revision uint64
	scope    string
}

func (a *dockedResourceActions) DockedResourceRevision() (uint64, string) {
	return a.revision, a.scope
}

func TestDockedHistoryFenceDuringToolUpdates(t *testing.T) {
	const id, slot = "session", "panel/session"
	for _, fence := range []string{"card\n{}", "mermaid\ngraph TD\n A --> B"} {
		t.Run(strings.Split(fence, "\n")[0], func(t *testing.T) {
			s, a := New(), &dockedResourceActions{scope: "left", revision: 1}
			a.generation, a.catalog = 1, 1
			render := func(text string) map[string]func(*ui.Context, string, string) bool {
				return map[string]func(*ui.Context, string, string) bool{"widget": func(*ui.Context, string, string) bool { ui.Text(text); return true }}
			}
			session := Session{MarkdownBlocks: render("First renderer")}
			body := "| File | Status |\n| --- | --- |\n" + strings.Repeat("| [test](file.go) | Pass |\n", 20) + "\n```" + fence + "\n```\n\nPrevious report"
			turns := []Turn{
				{ID: "old", Reply: Reply{Status: Completed, Blocks: []Block{{Text: body}}}},
				{ID: "active", Reply: Reply{Status: Running, Phase: AwaitingResponse, Blocks: []Block{{Text: "Streaming"}}}},
			}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				DockedSlot(c, s, slot, id, turns, &session, a, nil)
			}, 960, 900, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			tt.Frame()
			if !tt.HasText("Previous report") {
				t.Fatal("history not mounted")
			}
			update := func(remake bool) {
				t.Helper()
				next := session
				a.generation++
				checkRowRefresh(t, tt, remake, func() { s.UpdateSlot(slot, id, turns, &next, a) })
			}
			for i := range 12 {
				turns[1].Reply.Phase = []Phase{ExecutingTool, AwaitingResponse, Generating}[i%3]
				turns[1].Reply.Blocks[0].Text += " more"
				update(false)
			}
			a.scope = "right"
			update(true)
			a.revision++
			update(true)
			update(false)
			session.MarkdownBlocks = nil
			turns[0].Reply.Blocks[0].Text = body + "\n\n```widget\nvalue\n```"
			update(true)
			update(false)
			session.MarkdownBlocks = render("First renderer")
			update(true)
			if !tt.HasText("First renderer") {
				t.Fatal("missing new custom fence")
			}
			session.MarkdownBlocks = render("Updated renderer")
			update(false)
			if !tt.HasText("Updated renderer") || tt.HasText("First renderer") {
				t.Fatal("stale custom fence")
			}
		})
	}
}

func TestDockedPendingAndStoppedRows(t *testing.T) {
	const id, slot = "session", "ssh/session"
	for _, pending := range []bool{true, false} {
		s, a := New(), &dockedResourceActions{scope: "first"}
		session := Session{HideTurnMenus: true, HideTurnChanges: true}
		turns := []Turn{{ID: "turn", User: "Question"}}
		if pending {
			turns[0].InputOnly, turns[0].Arriving, turns[0].Delivery = true, true, Sending
		} else {
			a.generation, a.revision = 1, 1
			turns[0].Reply.Status = Cancelled
		}
		name := "stopped"
		if pending {
			name = "pending"
		}
		t.Run(name, func(t *testing.T) {
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				DockedSlot(c, s, slot, id, turns, &session, a, nil)
			}, 960, 800, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			tt.Frame()
			update := func(remake bool) {
				t.Helper()
				next := session
				checkRowRefresh(t, tt, remake, func() { s.UpdateSlot(slot, id, turns, &next, a) })
			}
			for range 6 {
				update(false)
			}
			if pending {
				turns[0].Delivery = WaitingToStart
				update(false)
				turns[0].InputOnly, turns[0].Arriving, turns[0].Delivery = false, false, NoDelivery
				turns[0].Reply.Status = Running
				a.generation, a.revision = 1, 1
				update(true)
			} else {
				a.generation++
				update(false)
				turns[0].Reply.Blocks = []Block{{Text: "Partial reply"}}
				a.generation++
				update(true)
				if !tt.HasText("Partial reply") {
					t.Fatal(tt.Texts())
				}
			}
			a.scope = "other"
			update(true)
			turns[0].User = "Edited"
			update(true)
			if !tt.HasText("Edited") {
				t.Fatal(tt.Texts())
			}
		})
	}
}

func TestDockedResourceOwnership(t *testing.T) {
	const id, slot = "session", "desk/session"
	for _, status := range []RunStatus{Running, Completed} {
		t.Run(StatusKey(status), func(t *testing.T) {
			s, a := New(), &dockedResourceActions{revision: 1, scope: "left"}
			a.generation = 1
			session := Session{DefaultSpeaker: "Team", HideTurnMenus: true, HideTurnChanges: true}
			avatar := func(text string) func(*ui.Context, float32) { return func(*ui.Context, float32) { ui.Text(text) } }
			session.DefaultSpeakerAvatar = avatar("Old")
			reply := Reply{Status: status, Blocks: []Block{{Text: "\x60\x60\x60go\nvar item = 1\n\x60\x60\x60\n\nAnswer"}}}
			if status == Running {
				reply.Phase = Generating
			}
			turns := []Turn{{ID: "turn", User: "Check", Files: []File{{ID: "sample", Path: "report.txt"}}, Reply: reply}}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				DockedSlot(c, s, slot, id, turns, &session, a, nil)
			}, 960, 800, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			tt.Frame()
			update := func(remake bool) {
				t.Helper()
				a.generation++
				next := session
				checkRowRefresh(t, tt, remake, func() { s.UpdateSlot(slot, id, turns, &next, a) })
			}
			session.DefaultSpeakerAvatar = avatar("New")
			update(false)
			if !tt.HasText("New") || tt.HasText("Old") {
				t.Fatal(tt.Texts())
			}
			draws := 0
			session.DefaultSpeakerAvatarKey = "team"
			session.DefaultSpeakerAvatar = func(*ui.Context, float32) { draws++; ui.Text("Team avatar") }
			update(false)
			update(false)
			if draws != 1 || !tt.HasText("Team avatar") {
				t.Fatalf("unchanged avatar drew %d times", draws)
			}
			session.DefaultSpeakerAvatarKey = "changed"
			session.DefaultSpeakerAvatar = avatar("New avatar")
			update(false)
			if !tt.HasText("New avatar") || tt.HasText("Team avatar") {
				t.Fatal("member change did not refresh the avatar")
			}
			a.scope = "right"
			update(true)
			a.revision++
			update(true)
			update(false)
			turns[0].Files[0].Path = "changed.txt"
			update(true)
			if !tt.HasText("changed.txt") {
				t.Fatal(tt.Texts())
			}
			session.DefaultSpeaker = "Another team"
			update(true)
			if !tt.HasText("Another team") {
				t.Fatal(tt.Texts())
			}
			a.revision = 0
			update(true)
			update(true)
		})
	}
}
