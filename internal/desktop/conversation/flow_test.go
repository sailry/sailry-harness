package conversation

import (
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// Detail display folds each tool into one row, in the order it first ran,
// counting its distinct inputs.
func TestToolKindRunsGatherEachToolInItsFirstPlace(t *testing.T) {
	calls := []Call{
		{ID: "a", Name: "read", Label: "Read", Detail: "a.go"},
		{ID: "b", Name: "read", Label: "Read", Detail: "a.go"},
		{ID: "c", Name: "search", Label: "Search", Detail: "busy", Running: true},
		{ID: "d", Name: "read", Label: "Read", Detail: "c.go", Failed: true},
		{ID: "q", Name: "ask", Label: "Ask", Terminal: true},
	}
	runs := toolKindRuns(calls)
	if len(runs) != 3 || len(runs[0]) != 3 || runs[1][0].ID != "c" || runs[2][0].ID != "q" {
		t.Fatalf("runs = %+v", runs)
	}
	read := toolKindHead(runs[0])
	// a.go twice and c.go once are two files.
	if read.count != 2 || read.Detail != "c.go" || !read.Failed || read.Running || read.Output != nil {
		t.Fatalf("read row = %+v", read)
	}
	if !toolKindHead(runs[1]).Running {
		t.Fatal("a running search reads as running")
	}
}

// Concise display sums a run of any tools: files and directories counted
// once each, searches and commands each time, other tools by name.
func TestConciseTalliesSumARunOfAnyTools(t *testing.T) {
	run := []Call{
		{ID: "a", Name: "read_file", Detail: "a.go"},
		{ID: "b", Name: "search_files", Detail: "x"},
		{ID: "c", Name: "read_file", Detail: "a.go"},
		{ID: "d", Name: "read_file", Detail: "b.go"},
		{ID: "e", Name: "search_files", Detail: "x"},
	}
	tallies, explore := conciseTallies(run)
	if !explore || len(tallies) != 2 || tallies[0].kind != conciseRead || tallies[0].count != 2 || tallies[1].kind != conciseSearch || tallies[1].count != 2 {
		t.Fatalf("tallies = %+v, explore %v", tallies, explore)
	}
	run = append(run, Call{ID: "f", Name: "run_command", Icon: "terminal"}, Call{ID: "g", Name: "write_file", Label: "Write"})
	tallies, explore = conciseTallies(run)
	if explore || len(tallies) != 4 || tallies[2].kind != conciseCommand || tallies[3].kind != conciseOther || tallies[3].call.Label != "Write" {
		t.Fatalf("tallies = %+v, explore %v", tallies, explore)
	}
	segments := conciseSegments([]Call{{ID: "a"}, {ID: "b"}, {ID: "q", Terminal: true}, {ID: "c"}})
	if len(segments) != 3 || len(segments[0]) != 2 || segments[1][0].ID != "q" || segments[2][0].ID != "c" {
		t.Fatalf("segments = %+v", segments)
	}
}

func TestGroupedToolColorFollowsLastCallAndRetainsActiveState(t *testing.T) {
	cases := []struct {
		name    string
		run     []Call
		failed  bool
		running bool
	}{
		{
			name: "failure followed by success",
			run: []Call{
				{ID: "failed", Name: "read_file", Label: "Read", Detail: "a.go", Failed: true},
				{ID: "success", Name: "read_file", Label: "Read", Detail: "b.go"},
			},
		},
		{
			name: "last call failed",
			run: []Call{
				{ID: "success", Name: "read_file", Label: "Read", Detail: "a.go"},
				{ID: "failed", Name: "read_file", Label: "Read", Detail: "b.go", Failed: true},
			},
			failed: true,
		},
		{
			name: "running call after failure",
			run: []Call{
				{ID: "failed", Name: "read_file", Label: "Read", Detail: "a.go", Failed: true},
				{ID: "running", Name: "read_file", Label: "Read", Detail: "b.go", Running: true},
			},
			running: true,
		},
		{
			name: "last failure while another call runs",
			run: []Call{
				{ID: "running", Name: "read_file", Label: "Read", Detail: "a.go", Running: true},
				{ID: "failed", Name: "read_file", Label: "Read", Detail: "b.go", Failed: true},
			},
			failed:  true,
			running: true,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var concise Call
			kind := toolKindHead(toolKindRuns(test.run)[0])
			var conciseColor, kindColor, failedRowColor, muted, danger st.Color
			tester := ui.NewTester(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.Light)
				ui.Dynamic(func() {
					p := theme.Of(c)
					muted, danger = p.SecondaryInk(), p.Danger
					concise = conciseSummary(c, test.run)
					conciseColor = rowColor(p, concise, false)
					kindColor = rowColor(p, kind, false)
					for _, call := range test.run {
						if call.Failed {
							failedRowColor = rowColor(p, call, false)
							break
						}
					}
				})
			}, 640, 180)
			tester.SetLocale("en")
			tester.Frame()
			for name, got := range map[string]Call{"concise": concise, "same-tool": kind} {
				if got.Failed != test.failed || got.Running != test.running {
					t.Errorf("%s summary = %+v, want failed=%v running=%v", name, got, test.failed, test.running)
				}
			}
			wantColor := muted
			if test.failed {
				wantColor = danger
			}
			if conciseColor != wantColor || kindColor != wantColor {
				t.Errorf("group colors concise=%v same-tool=%v, want %v", conciseColor, kindColor, wantColor)
			}
			if failedRowColor != danger {
				t.Errorf("earlier failed call lost its own danger color: %v", failedRowColor)
			}
		})
	}
}

func TestToolGroupKeepsEarlierFailureOnItsOwnRow(t *testing.T) {
	state := New()
	calls := []Call{
		{ID: "first", Name: "read_file", Label: "Read", Detail: "first.go", Failed: true, Output: &Output{Failure: "first read failed"}},
		{ID: "last", Name: "read_file", Label: "Read", Detail: "last.go", Output: &Output{Text: "read successfully"}},
	}
	tester := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		state.detailedTools(c, calls)
	}, 800, 360)
	tester.SetLocale("en")
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	tester.Frame()
	if !tester.HasText("Read files: 2") || tester.HasText("first read failed") {
		t.Fatalf("folded tool group exposed the wrong state: %q", tester.Texts())
	}
	if err := tester.Click("Read files: 2"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("first.go") || !tester.HasText("last.go") {
		t.Fatalf("expanding group hid one of its tool rows: %q", tester.Texts())
	}
	if err := tester.Click("first.go"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !tester.HasText("first read failed") {
		t.Fatalf("the earlier failed tool lost its own result: %q", tester.Texts())
	}
}

func TestCompactDisplayNeitherOpensRowsNorShowsReasoning(t *testing.T) {
	state := New()
	state.CompactDisplay = true
	out := &Output{Text: "full command output"}
	turns := []Turn{{ID: "turn", User: "Task", Reply: Reply{Status: Running, Blocks: []Block{
		{Kind: ReasoningBlock, Text: "private reasoning"},
		{Kind: ToolsBlock, Calls: []Call{
			{ID: "r1", Name: "read_file", Label: "Read", Detail: "a.go", Output: out},
			{ID: "r2", Name: "read_file", Label: "Read", Detail: "b.go", Output: out},
			{ID: "cmd", Name: "run_command", Label: "Command", Detail: "make check", Code: true, Output: out},
		}},
		{Kind: TextBlock, Text: "Working"},
	}}}}
	tester := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(st.Size(st.Fill)).Children(func() { View(c, state, "session", turns, &Session{}, still{}) })
	}, 800, 500)
	tester.SetLocale("en")
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	tester.Frame()
	// One row sums the run up: two files read, one command run.
	summary := "Read files: 2, Commands run: 1"
	if !tester.HasText("Worked") || !tester.HasText(summary) {
		t.Fatalf("missing the run's summary in %q", tester.Texts())
	}
	for _, hidden := range []string{"a.go", "b.go", "make check", "private reasoning"} {
		if tester.HasText(hidden) {
			t.Fatalf("compact display shows %q: %q", hidden, tester.Texts())
		}
	}
	_ = tester.Click(summary)
	tester.Frame()
	if tester.HasText("full command output") {
		t.Fatalf("a compact row opened its output: %q", tester.Texts())
	}
}

func TestSettledRowsSayHitsAndLines(t *testing.T) {
	state := New()
	turns := []Turn{{ID: "turn", User: "Task", Reply: Reply{Status: Running, Blocks: []Block{
		{Kind: ToolsBlock, Calls: []Call{
			{ID: "s", Name: "search", Label: "Search", Detail: "ErrBusy", Hits: 6, Standalone: true},
			{ID: "r", Name: "read", Label: "Read", Detail: "a.go", Lines: 188, Standalone: true},
			{ID: "w", Name: "open", Label: "Open", Detail: "b.go", Lines: 40, Running: true, Standalone: true},
		}},
	}}}}
	tester := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(st.Size(st.Fill)).Children(func() { View(c, state, "session", turns, &Session{}, still{}) })
	}, 800, 500)
	tester.SetLocale("en")
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	tester.Frame()
	if !tester.HasText("6 matches") || !tester.HasText("188 lines") {
		t.Fatalf("settled rows lack their counts: %q", tester.Texts())
	}
	if tester.HasText("40 lines") {
		t.Fatalf("a running row says a count: %q", tester.Texts())
	}
}

func TestDetailedDisplayCollapsesRunsLikeConciseAndExpandsOnClick(t *testing.T) {
	state := New()
	out := &Output{Text: "full command output"}
	turns := []Turn{{ID: "turn", User: "Task", Reply: Reply{Status: Running, Blocks: []Block{
		{Kind: ToolsBlock, Calls: []Call{
			{ID: "r1", Name: "read_file", Label: "Read", Detail: "a.go", Output: out},
			{ID: "r2", Name: "read_file", Label: "Read", Detail: "b.go", Output: out},
			{ID: "cmd", Name: "run_command", Label: "Command", Detail: "make check", Code: true, Output: out},
		}},
		{Kind: TextBlock, Text: "Working"},
	}}}}
	tester := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(st.Size(st.Fill)).Children(func() { View(c, state, "session", turns, &Session{}, still{}) })
	}, 800, 600)
	tester.SetLocale("en")
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	tester.Frame()

	summary := "Read files: 2, Commands run: 1"
	if !tester.HasText("Worked") || !tester.HasText(summary) {
		t.Fatalf("detailed mode should start collapsed with concise summary, got %q", tester.Texts())
	}
	if tester.HasText("make check") || tester.HasText("b.go") {
		t.Fatalf("detailed mode should not sprawl tool rows before expanding: %q", tester.Texts())
	}
	if err := tester.Click(summary); err != nil {
		t.Fatalf("click summary row: %v", err)
	}
	tester.Frame()
	if !tester.HasText("make check") || !tester.HasText("b.go") {
		t.Fatalf("expanding detailed summary row did not reveal tool groups: %q", tester.Texts())
	}
	if err := tester.Click("make check"); err != nil {
		t.Fatalf("click expanded command row: %v", err)
	}
	tester.Frame()
	if !tester.HasText("full command output") {
		t.Fatalf("expanding command row inside summary did not reveal output: %q", tester.Texts())
	}
}

func TestReferenceTokenSupportsHashEntityLabels(t *testing.T) {
	if got := referenceToken("#16"); got != "#16" {
		t.Fatalf("referenceToken(#16) = %q, want #16", got)
	}
	if got := referenceToken("Dev Squad"); got != "@Dev Squad" {
		t.Fatalf("referenceToken(Dev Squad) = %q, want @Dev Squad", got)
	}
	pieces, detached := referencePieces("@Dev Squad #16 please continue", []Reference{
		{Label: "Dev Squad", Open: func() {}},
		{Label: "#16", Open: func() {}},
	})
	if len(detached) != 0 {
		t.Fatalf("expected inline #16 and @Dev Squad without detached refs, got %+v", detached)
	}
	linked := 0
	for _, p := range pieces {
		if p.target != nil {
			linked++
		}
	}
	if linked != 2 {
		t.Fatalf("expected 2 inline linked reference pieces, got %+v", pieces)
	}
}
