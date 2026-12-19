//go:build !mygo1

package conversation

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestStreamedAnswerReusesOnlyStableToolHistory(t *testing.T) {
	blocks := []Block{
		{Kind: ToolsBlock, Calls: []Call{{ID: "1"}}},
		{Kind: ToolsBlock, Calls: []Call{{ID: "2", Running: true}}},
		{Kind: TextBlock, Text: "partial"},
	}
	var cache replyPartitionCache
	first := cache.partition(blocks, "", true)
	blocks[2] = Block{Kind: TextBlock, Text: "complete", Label: "Alice"}
	next := cache.partition(blocks, "", true)
	if &first.work[0].Calls[0] != &next.work[0].Calls[0] || next.answer[0].Text != "complete" || next.answer[0].Label != "Alice" {
		t.Fatal("answer update did not reuse history or missed the latest text")
	}
	blocks[1].Calls[0].Running = false
	if cache.partition(blocks, "", true).runningToolVisible() {
		t.Fatal("tool state was stale after streaming")
	}
	blocks[2].Text = " "
	if len(cache.partition(blocks, "", true).answer) != 0 {
		t.Fatal("blank tail retained the old answer")
	}
}

func BenchmarkStreamingToolHistory(b *testing.B) {
	blocks := make([]Block, 401)
	for i := range 400 {
		blocks[i] = Block{Kind: ToolsBlock, Calls: []Call{{Name: "read_file"}}}
	}
	for _, reuse := range []bool{false, true} {
		name := "rebuild"
		if reuse {
			name = "reuse"
		}
		b.Run(name, func(b *testing.B) {
			var cache replyPartitionCache
			blocks[400] = Block{Kind: TextBlock, Text: "answer"}
			cache.partition(blocks, "", true)
			b.ReportAllocs()
			text := [2]string{"answer", "answer continued"}
			i := 0
			for b.Loop() {
				i ^= 1
				blocks[400].Text = text[i]
				if !reuse {
					cache.valid = false
				}
				if len(cache.partition(blocks, "", true).answer) != 1 {
					b.Fatal("answer missing")
				}
			}
		})
	}
}

func TestCachedPartitionReplyReusesAndInvalidatesOnMutation(t *testing.T) {
	blocks := []Block{
		{Kind: ToolsBlock, Calls: []Call{{ID: "c1", Name: "read", Label: "Read", Detail: "a.go"}}},
		{Kind: ProgressBlock, Steps: make([]Step, 1)},
		{Kind: ToolsBlock, Calls: []Call{{ID: "c2", Name: "read", Label: "Read", Detail: "b.go", Running: true}}},
		{Kind: TextBlock, Text: "Answer body"},
	}
	if isCompact(blocks) {
		t.Fatal("fixture must require Compact so the partition cache is exercised")
	}
	expanded := true
	stripSpeaker := ""
	var got replySections
	tester := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		col := ui.Column(c.Key("reply"))
		got = cachedPartitionReply(col, blocks, stripSpeaker, expanded)
	}, 320, 240)

	tester.Frame()
	if len(got.work) != 2 || len(got.work[0].Calls) != 2 || !got.work[0].Calls[1].Running {
		t.Fatalf("unexpected initial partition: %+v", got)
	}
	firstWork := &got.work[0]
	firstCalls := &got.work[0].Calls[0]

	// Repeated unchanged frames reuse the exact compacted slices.
	for range 5 {
		tester.Frame()
		if &got.work[0] != firstWork || &got.work[0].Calls[0] != firstCalls {
			t.Fatal("unchanged frame rebuilt partitioned reply blocks")
		}
	}

	// Changing stripSpeaker invalidates once, then repeated frames reuse cache without cloning.
	blocks[3].Label = "Alice"
	stripSpeaker = "Alice"
	tester.Frame()
	strippedWork := &got.work[0]
	for range 3 {
		tester.Frame()
		if &got.work[0] != strippedWork {
			t.Fatal("unchanged speaker-stripped frame rebuilt partitioned reply blocks")
		}
	}
	stripSpeaker = ""
	blocks[3].Label = ""
	tester.Frame()
	firstWork = &got.work[0]
	firstCalls = &got.work[0].Calls[0]

	// An in-place Call mutation invalidates the cache immediately.
	blocks[2].Calls[0].Running = false
	blocks[2].Calls[0].Output = &Output{Text: "done"}
	tester.Frame()
	if got.work[0].Calls[1].Running || got.work[0].Calls[1].Output == nil || got.work[0].Calls[1].Output.Text != "done" {
		t.Fatalf("in-place call mutation was not observed: %+v", got.work[0].Calls[1])
	}

	// Folding toggles expanded state and updates the cached sections.
	expanded = false
	tester.Frame()
	if len(got.work) != 0 || !got.hasWork || len(got.answer) != 1 || got.answer[0].Text != "Answer body" {
		t.Fatalf("folded partition = %+v", got)
	}
}

func TestGroupedChildrenRefreshAfterSessionDetailsArrive(t *testing.T) {
	blocks := []Block{
		{Kind: ChildrenBlock, Children: []Child{{ID: "first", Status: ChildRunning}}},
		{Kind: ChildrenBlock, Children: []Child{{ID: "second", Status: ChildRunning}}},
		{Kind: TextBlock, Text: "In progress"},
	}
	var cache replyPartitionCache
	children := func() []Child {
		t.Helper()
		p := cache.partition(blocks, "", true)
		if len(p.work) != 1 || len(p.work[0].Children) != 2 {
			t.Fatal("expected two launches in one group")
		}
		return p.work[0].Children
	}
	first := children()
	if &first[0] != &children()[0] {
		t.Fatal("unchanged children rebuilt the group")
	}
	// The child session can arrive after the parent's launch events.
	second := &blocks[1].Children[0]
	second.Model = "Review model"
	if children()[1] != *second {
		t.Fatal("late model did not reach the grouped row")
	}
	second.Bot, second.Avatar = "Reviewer", "review"
	if children()[1] != *second {
		t.Fatal("late Bot identity did not reach the grouped row")
	}
	second.Status = ChildCompleted
	if children()[1] != *second {
		t.Fatal("group retained a completed child's running state")
	}
}
