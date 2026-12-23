package conversation

import (
	"strings"
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestInPlaceNotificationKeepsUnchangedHistoryTable(t *testing.T) {
	s, session := New(), &Session{}
	feed := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	table := "| Result | Value |\n| --- | --- |\n" + strings.Repeat("| Report | 42 |\n", 20)
	turns := []Turn{
		{ID: "prior", User: "Earlier", Reply: Reply{Status: Interrupted, Blocks: []Block{{Text: table}}}},
		{ID: "active", Reply: Reply{Status: Running, Blocks: []Block{{Text: "Starting"}}}},
	}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, session, feed)
	}, 1000, 1800, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	for range 6 {
		turns[1].Reply.Blocks[0].Text += " more"
		checkRowRefresh(t, tt, false, func() { s.NotifySession("chat") })
	}
	if !tt.HasText("Report") || !tt.HasText(turns[1].Reply.Blocks[0].Text) {
		t.Fatalf("missing table or streaming reply: %q", tt.Texts())
	}
	turns[0].Reply.Blocks[0].Text = "Replaced history"
	checkRowRefresh(t, tt, true, func() { s.NotifySession("chat") })
	if !tt.HasText("Replaced history") || tt.HasText("Report") {
		t.Fatal("a notification with a real history edit was missed")
	}
}

func TestDisclosureLeavesPublishedSiblingMounted(t *testing.T) {
	s, session := New(), &Session{}
	feed := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	table := "| File | Owner | Cost |\n| --- | --- | --- |\n" + strings.Repeat("| Report | Team | 3 |\n", 16)
	turns := []Turn{
		{ID: "prior", User: "Earlier", Reply: Reply{Status: Interrupted, Blocks: []Block{{Text: table}}}},
		reviewTurn(),
	}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, session, feed)
	}, 1000, 1900, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	for _, open := range []bool{true, false, true} {
		before := len(tt.Remakes())
		if err := tt.Click(i18n.In("en", StatusKey(Completed))); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if tt.HasText("Inspect sources") != open || !tt.HasText("Report") {
			t.Fatalf("wrong disclosure state: %q", tt.Texts())
		}
		rows := 0
		for _, rec := range tt.Remakes()[before:] {
			if rec.Remade() && strings.Contains(rec.At, "transcript_list.go:") {
				rows++
			}
		}
		if rows != 0 {
			t.Fatalf("disclosure rebuilt %d transcript rows", rows)
		}
		checkRowRefresh(t, tt, false, func() {
			feed.generation++
			s.UpdateSession("chat", turns, session, feed)
		})
	}
}

func TestDisclosureFollowsSegmentAcrossMountedSlots(t *testing.T) {
	s := New()
	long := strings.Repeat("A long input line\n", 10)
	turns := []Turn{
		{ID: "prior", User: "Earlier", Reply: Reply{Status: Interrupted, Blocks: []Block{{Text: "History"}}}},
		{ID: "guided", Segments: []Segment{
			{Inputs: []Input{{ID: "guided", User: "First"}}},
			{From: 1, Inputs: []Input{{ID: "follow", User: long}}},
		}, Reply: Reply{Blocks: []Block{
			{Kind: ToolsBlock, Calls: []Call{{ID: "read", Label: "Inspect", Detail: "demo.go", Standalone: true}}},
			{Text: "Last answer"},
		}}},
	}
	type builds struct{ previous, guided int }
	var made [3]builds
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Row().Style(st.Size(st.Fill)).Children(func() {
			for i, id := range []string{"chat", "chat", "other"} {
				session := &Session{RenderTurnResult: func(_ *ui.Context, turn string) {
					if turn == "prior" {
						made[i].previous++
					} else {
						made[i].guided++
					}
				}}
				ui.Column().Style(st.Width(600), st.Height(st.Fill)).Children(func() {
					DockedSlot(c, s, []string{"chat", "copy", "other"}[i], id, turns, session, still{}, nil)
				})
			}
		})
	}, 1800, 1200, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	check := func(update func()) {
		t.Helper()
		before := made
		update()
		tt.Frame()
		for i := range made {
			if made[i].previous != before[i].previous || (made[i].guided > before[i].guided) != (i < 2) {
				t.Fatalf("disclosure reached the wrong rows: %v -> %v", before, made)
			}
		}
	}
	check(func() { s.setWork("chat", "work-guided-segment-0", true) })
	check(func() { s.setWork("chat", "work-guided-segment-0", false) })
	before := made
	tt.Frame()
	for _, b := range rowButtons(tt, i18n.In("en", "message_expand")) {
		if b.Bounds.W > 0 && b.Bounds.Center().X < 600 {
			tt.ClickAt(b.Bounds.Center())
			break
		}
	}
	tt.Frame()
	expanded := rowButtons(tt, i18n.In("en", "message_collapse"))
	collapsed := rowButtons(tt, i18n.In("en", "message_expand"))
	if made != before || len(expanded) != 2 || len(collapsed) != 1 || collapsed[0].Bounds.Center().X < 1200 {
		t.Fatalf("input fold: builds %v -> %v, expanded %d, collapsed %d", before, made, len(expanded), len(collapsed))
	}
	s.NotifySession("chat")
	tt.Frame()
	if made[0].previous <= before[0].previous || made[1].previous <= before[1].previous || made[2] != before[2] {
		t.Fatalf("external notification lost its scope: %v -> %v", before, made)
	}
}
