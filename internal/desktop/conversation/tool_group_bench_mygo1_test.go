//go:build mygo1

package conversation

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func benchmarkToolCalls(n int) []Call {
	names := [...]string{"read_file", "search_files", "read_skill_resource", "list_directory", "run_command", "write_file", "read_file"}
	calls := make([]Call, n)
	for i := range calls {
		name := names[i%len(names)]
		calls[i] = Call{ID: fmt.Sprint(i), Name: name, Label: name, Detail: fmt.Sprintf("src/file-%d.go", i%64)}
	}
	return calls
}

func BenchmarkToolGrouping(b *testing.B) {
	for _, n := range []int{32, 1024} {
		calls := benchmarkToolCalls(n)
		b.Run(fmt.Sprintf("segments/%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				detailedSegments(calls)
			}
		})
		b.Run(fmt.Sprintf("kinds/%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				toolKindRuns(calls)
			}
		})
		b.Run(fmt.Sprintf("tallies/%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				conciseTallies(calls)
			}
		})
		for _, mode := range []string{"folded", "expanded", "compact"} {
			b.Run(fmt.Sprintf("%s/%d", mode, n), func(b *testing.B) {
				s := New()
				s.CompactDisplay = mode == "compact"
				if mode == "expanded" {
					s.setOpen(s.renderSession, "tool-run-"+calls[0].ID, true)
				}
				tester := ui.NewTester(func() {
					c := ui.Current()
					theme.Apply(c, "", theme.Light)
					s.tools(c, calls, true)
				}, 1024, 720)
				tester.SetLocale("en")
				tester.SetPreferences(ui.Preferences{ReduceMotion: true})
				tester.Frame()
				b.ReportAllocs()
				for b.Loop() {
					tester.Frame()
				}
			})
		}
	}
}
