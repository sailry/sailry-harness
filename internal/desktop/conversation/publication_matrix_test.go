package conversation

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// Exercise the real list and its nested bindings. A stable row key alone
// cannot catch a child disclosure or rendered table starting over.
func TestUnchangedBlockPublications(t *testing.T) {
	cases := []struct {
		name  string
		block Block
	}{
		{"markdown", Block{Text: "Summary\n\n| Check | Result |\n| --- | --- |\n| First | Ready |"}},
		{"reasoning", Block{Kind: ReasoningBlock, Text: "Planning"}},
		{"tools", Block{Kind: ToolsBlock, Calls: []Call{{ID: "lookup", Label: "Lookup", Output: &Output{Text: "Done"}}}}},
		{"question", Block{Kind: QuestionBlock, Question: &Question{Prompt: "Keep?", Options: []string{"Yes", "No"}, Answers: []string{"Yes"}, State: QuestionAnswered}}},
		{"children", Block{Kind: ChildrenBlock, Children: []Child{{ID: "child", Title: "Inspect", Status: ChildCompleted}}}},
		{"progress", Block{Kind: ProgressBlock, Steps: []Step{{Text: "Check", State: StepCompleted}}}},
		{"failure", Block{Kind: ErrorBlock, Label: "Failure", Text: "Unable to load", Fields: [][2]string{{"code", "unavailable"}}}},
		{"images", Block{Kind: ImagesBlock, Images: []Image{{ID: "image", Name: "Preview", Width: 200, Height: 120}}}},
		{"files", Block{Kind: FilesBlock, Files: []File{{ID: "file", Path: "report.html", Size: 21}}}},
		{"search", Block{Kind: SearchBlock, Text: "Note", Sources: []Citation{{URI: "https://example.test/", Title: "Source"}}}},
		{"retry", Block{Kind: RetryBlock, Retry: &Retry{Request: "request", Stopped: true}}},
		{"visual", Block{Kind: VisualBlock, Visual: &Visual{Title: "Steps", Mermaid: "graph TD\nA-->B"}}},
		{"compaction", Block{Kind: CompactionBlock, Text: "Earlier summary"}},
		{"limit", Block{Kind: LimitBlock}},
		{"screen", Block{Kind: ScreenWaitBlock, Text: "screen"}},
	}
	if len(cases) != int(ScreenWaitBlock)+1 {
		t.Fatal("incomplete block coverage")
	}
	for k, tc := range cases {
		if tc.block.Kind != BlockKind(k) {
			t.Fatalf("missing kind %d", k)
		}
		for _, mode := range []string{"history", "stream"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				s, session, feed := New(), &Session{}, &movingFeed{}
				feed.generation, feed.revision = 1, 1
				r := Reply{Status: Completed, Blocks: []Block{tc.block, {Text: "Current reply"}}}
				if mode == "stream" {
					r.Status, r.Phase = Running, Generating
				}
				turns := []Turn{{ID: "current", User: "Current question", Reply: r}}
				tt := uitest.Fast(func(c *ui.Context) {
					theme.Apply(c, "", theme.Light)
					View(c, s, "chat", turns, session, feed)
				}, 1080, 1024, "en")
				defer tt.Close()
				defer uitest.CheckSignals(t, tt)
				tt.Frame()
				if partitionReply(r.Blocks, false).hasWork {
					s.setWork("chat", "work-current", true)
				}
				tt.Advance(time.Second)
				tt.Frame()
				before := len(tt.Remakes())
				if !tt.HasText("Current question") {
					t.Fatal("test row did not mount")
				}
				for i := range 6 {
					if i%2 == 0 {
						feed.generation++
						turns[0].Reply.Blocks = slices.Clone(turns[0].Reply.Blocks)
						s.UpdateSession("chat", turns, session, feed)
					} else {
						s.NotifySession("chat")
					}
					tt.Frame()
				}
				for _, r := range tt.Remakes()[before:] {
					if r.Remade() && (r.Retired != 0 || r.Exiting != 0) {
						t.Fatalf("unchanged block replaced nodes: %+v", r)
					}
				}
			})
		}
	}
}
