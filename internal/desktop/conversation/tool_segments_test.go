package conversation

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestToolSegmentsKeepBoundariesAndBorrowFrame(t *testing.T) {
	calls := []Call{
		{ID: "a"}, {ID: "b"}, {ID: "c", Pending: true}, {ID: "d", Standalone: true},
		{ID: "e"}, {ID: "f", Terminal: true}, {ID: "g", Output: &Output{Publications: []File{{}}}},
		{ID: "h", EarlyPreview: true, Output: &Output{Images: []Image{{}}}}, {ID: "i"}, {ID: "j"},
	}
	check := func(runs [][]Call, want []string) {
		t.Helper()
		var got []string
		index := 0
		for _, run := range runs {
			if len(run) == 0 || cap(run) != len(run) || &run[0] != &calls[index] {
				t.Fatalf("row at %d does not borrow a bounded slice", index)
			}
			var ids string
			for i := range run {
				ids += run[i].ID
			}
			got = append(got, ids)
			index += len(run)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("segments %v, want %v", got, want)
		}
	}
	check(detailedSegments(calls), []string{"ab", "c", "d", "e", "f", "ghij"})
	check(conciseSegments(calls), []string{"abcde", "f", "g", "h", "ij"})
	check(detailedSegments(nil), nil)
	check(conciseSegments(nil), nil)
}

func TestToolTallyNamespacesAndEmptyDetails(t *testing.T) {
	calls := []Call{
		{Name: "ext", Label: "One"}, {Name: "read_file", Detail: "x"}, {Name: "list_directory", Detail: "x"},
		{Name: "read_skill_resource", Detail: "x"}, {Name: "read_file"}, {Name: "read_file"},
		{Name: "ext", Label: "Two"}, {Name: "ext", Label: "One", Icon: "another"}, {Icon: "terminal"},
	}
	got, explore := conciseTallies(calls)
	if explore || len(got) != 5 {
		t.Fatalf("tallies=%v explore=%v", got, explore)
	}
	for i, count := range []int{2, 3, 1, 1, 1} {
		if got[i].count != count || got[i].call != &calls[[]int{0, 1, 2, 6, 8}[i]] {
			t.Errorf("tally %d = %+v", i, got[i])
		}
	}
	if groups := toolKindRuns(calls); len(groups) != 7 || groups[5][0] != &calls[7] {
		t.Fatal("different tool icons should have separate detailed rows")
	}
}

func TestToolGroupRetainsOpenCallAcrossKindChange(t *testing.T) {
	s := New()
	calls := []Call{{ID: "a", Name: "read_file", Label: "Read", Detail: "a.go", Output: &Output{Text: "kept output"}}, {ID: "b", Name: "read_file", Label: "Read", Detail: "b.go"}}
	projection := ui.NewSignal(0)
	tester := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, nil)
		theme.Apply(c, "", theme.Light)
		ui.DynamicOn(projection.Get, func(int) { s.detailedTools(c, calls) })
	}, 800, 600)
	defer tester.Close()
	defer uitest.CheckSignals(t, tester)
	tester.SetLocale("en")
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	s.setOpen("", "tool-run-a", true)
	s.setOpen("", "tools-a", true)
	projection.Set(len(calls))
	tester.Frame()
	if !tester.HasText("kept output") {
		t.Fatalf("missing original call: %q", tester.Texts())
	}
	calls = append(calls, Call{ID: "c", Name: "run_command", Label: "Command", Detail: "make test"})
	projection.Set(len(calls))
	tester.Frame()
	if !tester.HasText("kept output") || !tester.HasText("make test") || !s.opened("tool-kind-a") {
		t.Fatalf("lost open call after adding another tool: %q", tester.Texts())
	}
}
