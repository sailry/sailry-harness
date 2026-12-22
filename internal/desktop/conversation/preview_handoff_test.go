package conversation

import (
	"image"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestOpeningPreviewAdoptsFoldedWork(t *testing.T) {
	s, session, feed := New(), &Session{ReadOnly: true}, &previewFeed{preview: 1}
	turn := reviewTurn()
	work := turn.Reply.Blocks[0]
	turn.Reply.Blocks = turn.Reply.Blocks[1:]
	turn.Reply.Blocks[0].Text = "See [report](file.go) and the table below."
	turns := []Turn{turn}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, session, feed)
	}, 1080, 960, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	update := func() { s.UpdateSession("chat", turns, session, feed) }
	turns[0].Reply.Blocks = append([]Block{work}, turn.Reply.Blocks...)
	feed.generation, feed.revision, feed.preview = 1, 1, 0
	session.ReadOnly = false
	checkRowRefresh(t, tt, false, update)
	for range 4 {
		feed.generation++
		checkRowRefresh(t, tt, false, update)
	}
	if tt.HasText("Inspect sources") || !tt.HasText("Passed") {
		t.Fatal("work leaked into the answer or table vanished")
	}
	if err := tt.Click(i18n.In("en", StatusKey(Completed))); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Inspect sources") || !tt.HasText("Passed") {
		t.Fatal("the disclosure did not open the newly published work")
	}
}

func TestOpeningPreviewResourceChanges(t *testing.T) {
	table := "| Item | State |\n| --- | --- |\n" + strings.Repeat("| [file](file.go) | ok |\n", 8)
	for _, tc := range []struct {
		name, text string
		status     RunStatus
		replace    bool
	}{
		{"interrupted", table, Interrupted, false},
		{"failed", table, Failed, false},
		{"array", "values[0] and [1, 2]", Completed, false},
		{"code", "~~~go\nvar x []int\n~~~", Completed, false},
		{"standalone", "[report](report.html)", Completed, false},
		{"image", "Report ![chart](chart.png)", Completed, false},
		{"card", "~~~card\n{}\n~~~", Completed, true},
		{"plugin", "~~~fixture\nvalue\n~~~", Completed, true},
		{"changed", table, Completed, true},
		{"visible-tool", table, Completed, true},
		{"owner", table, Completed, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, session, feed := New(), &Session{ReadOnly: true}, &previewFeed{preview: 1}
			turns := []Turn{{ID: "report", User: "Question", Reply: Reply{Status: tc.status, Blocks: []Block{{Text: tc.text}}}}}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Dark)
				View(c, s, "chat", turns, session, feed)
			}, 1080, 960, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			session.ReadOnly = false
			switch tc.name {
			case "changed":
				turns[0].Reply.Blocks[0].Text = "New answer"
			case "visible-tool":
				work := reviewTurn().Reply.Blocks[0]
				work.Calls[0].Terminal = true
				turns[0].Reply.Blocks = append([]Block{work}, turns[0].Reply.Blocks...)
			case "plugin":
				session.MarkdownBlocks = map[string]func(*ui.Context, string, string) bool{
					"fixture": func(*ui.Context, string, string) bool { ui.Text("Live renderer"); return true },
				}
			case "owner":
				feed = &previewFeed{}
			}
			feed.generation, feed.revision, feed.preview = 1, 1, 0
			update := func() { s.UpdateSession("chat", turns, session, feed) }
			checkRowRefresh(t, tt, tc.replace, update)
			checkRowRefresh(t, tt, false, update)
			if tc.name == "changed" && !tt.HasText("New answer") || tc.name == "plugin" && !tt.HasText("Live renderer") {
				t.Fatalf("stale preview: %q", tt.Texts())
			}
		})
	}
}

func TestOpeningPreviewResolvesOnlyEmbeddedParagraphs(t *testing.T) {
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 42, 42)))
	defer bitmap.ReleasePixels()
	for _, initialResolver := range []bool{false, true} {
		s, session, feed := New(), &Session{ReadOnly: true}, &previewFeed{preview: 1}
		const text = "[Report](report.html)\n\n![Chart](chart.png)\n\n| Name | Status |\n| --- | --- |\n| [code](file.go) | Passing |"
		turns := []Turn{{ID: "r", Reply: Reply{Status: Completed, Blocks: []Block{{Text: text, SourceTurn: "r"}}}}}
		lookups := map[string]int{}
		resolve := func(id, turn, dest, label string, image bool) (Embed, bool) {
			if id != "chat" || turn != "r" {
				t.Fatalf("lookup on wrong owner: %s/%s", id, turn)
			}
			lookups[dest]++
			if feed.preview != 0 {
				return Embed{}, false
			}
			if image {
				return Embed{Image: &Image{ID: dest, Name: "Live chart", Source: bitmap}}, true
			}
			return Embed{File: &File{ID: dest, Path: "Live report.html"}}, true
		}
		if initialResolver {
			session.Embed = resolve
		}
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			View(c, s, "chat", turns, session, feed)
		}, 1080, 960, "en")
		defer tt.Close()
		defer uitest.CheckSignals(t, tt)
		tt.Frame()
		clear(lookups)
		session = &Session{Embed: resolve}
		feed.generation, feed.revision, feed.preview = 1, 1, 0
		update := func() { s.UpdateSession("chat", turns, session, feed) }
		checkRowRefresh(t, tt, false, update)
		for range 6 {
			feed.generation++
			checkRowRefresh(t, tt, false, update)
		}
		if lookups["report.html"] != 1 || lookups["chart.png"] != 1 || len(lookups) != 2 {
			t.Fatalf("unexpected live lookups (preview resolver %t): %v", initialResolver, lookups)
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, "Live chart"); !ok || !tt.HasText("Live report.html") || !tt.HasText("Passing") {
			t.Fatalf("missing live media or neighboring table: %q", tt.Texts())
		}
	}
}
