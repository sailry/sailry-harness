package conversation

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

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
