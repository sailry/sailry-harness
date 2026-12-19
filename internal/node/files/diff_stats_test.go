package files

import (
	"strings"
	"testing"
)

func TestTextDiffStats(t *testing.T) {
	texts := []string{"", "a", "a\n", "\n\n", "a\r\nb\r\n", "a\nb\nc", "a\nβ\nc\n", "β\n\nβ"}
	for _, before := range texts {
		for _, after := range texts {
			_, added, deleted := TextDiff("test", before, after)
			a, d := TextDiffStats(before, after)
			if a != added || d != deleted {
				t.Fatalf("%q to %q: got +%d -%d, want +%d -%d", before, after, a, d, added, deleted)
			}
		}
	}
}

func BenchmarkCheckpointDiff(b *testing.B) {
	content := strings.Repeat("file contents\n", 8192)
	for _, sample := range []struct{ name, before, after string }{
		{"create", "", content}, {"edit", content, content + "last line"},
	} {
		b.Run(sample.name+"/patch", func(b *testing.B) {
			for b.Loop() {
				TextDiff("test", sample.before, sample.after)
			}
		})
		b.Run(sample.name+"/stats", func(b *testing.B) {
			for b.Loop() {
				TextDiffStats(sample.before, sample.after)
			}
		})
	}
}
