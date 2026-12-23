package output

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func BenchmarkSearchPreview(b *testing.B) {
	page := protocol.DefaultSearchResults()
	for i := range 500 {
		page.Matches = append(page.Matches, protocol.SearchMatch{Path: "src/search.go", LineNumber: uint64(i + 1), Line: "func example() { return }", Matched: true})
	}
	input := map[string]any{"data": page}
	source := map[string]any{"call": "search", "revision": strings.Repeat("a", 64)}
	b.ReportAllocs()
	for b.Loop() {
		if _, ok := searchPreview(input, source); !ok {
			b.Fatal("no preview")
		}
	}
}

func TestSearchPreviewBudget(t *testing.T) {
	source := map[string]any{"call": "search", "revision": strings.Repeat("a", 64)}
	// Compare against sizing the complete encoded candidate, including the
	// next-page footer and Unicode escapes, at both the byte and line limits.
	for _, test := range []struct {
		name, label string
		n           int
	}{
		{"bytes", strings.Repeat("中\"\\\u2028", 37), 120},
		{"lines", "x", MaxLines + 1},
		{"complete", "short", 7},
	} {
		t.Run(test.name, func(t *testing.T) {
			page := protocol.DefaultSearchResults()
			page.Mode, page.Offset = protocol.SearchModeFiles, 97
			for i := range test.n {
				page.Paths = append(page.Paths, fmt.Sprint(test.label, i))
			}
			actual, ok := searchPreview(map[string]any{"data": page}, source)
			if !ok {
				t.Fatal("missing preview")
			}
			n := strings.Count(actual, "\n"+test.label)
			if n == 0 {
				t.Fatal("missing result rows")
			}
			render := func(count int) string {
				return renderSearch(page, strings.Join(page.Paths[:count], "\n")+"\n", count, false, source)
			}
			if actual != render(n) || len(encoded(actual)) > 32*1024 || lineCount(actual) > MaxLines {
				t.Fatal("incorrect result or continuation")
			}
			if n < len(page.Paths) {
				if next := render(n + 1); len(encoded(next)) <= 32*1024 && lineCount(next) <= MaxLines {
					t.Fatal("stopped before the first overflowing row")
				}
			}
		})
	}
}

func BenchmarkFilePreview(b *testing.B) {
	page := protocol.FileLines{Path: "src/files.go", Revision: "rev"}
	for i := range 500 {
		page.Lines = append(page.Lines, protocol.FileLine{Number: uint64(i + 1), Text: "func example() { return }\n"})
	}
	input := map[string]any{"data": page}
	source := map[string]any{"call": "read", "revision": strings.Repeat("b", 64)}
	b.ReportAllocs()
	for b.Loop() {
		if _, ok := filePreview(input, source, nil); !ok {
			b.Fatal("no preview")
		}
	}
}
