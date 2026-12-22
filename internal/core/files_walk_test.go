package core

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func BenchmarkFindFiles(b *testing.B) {
	root, err := filepath.EvalSymlinks(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	files, err := OpenFiles(root, RestrictedFiles)
	if err != nil {
		b.Fatal(err)
	}
	defer files.Close()
	files.globalConfigs = nil
	files.defaultIgnore = ""
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("*.tmp\n/bin/\n**/build/\n*.cache\n"), 0600); err != nil {
		b.Fatal(err)
	}
	for i := range 24 {
		dir := filepath.Join(root, "pkg", "lib", "src", fmt.Sprintf("module-%02d", i))
		if err := os.MkdirAll(dir, 0700); err != nil {
			b.Fatal(err)
		}
		for j := range 200 {
			ext := "txt"
			if j%10 == 0 {
				ext = "go"
			}
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("name-%03d.%s", j, ext)), nil, 0600); err != nil {
				b.Fatal(err)
			}
		}
	}
	for _, pattern := range []string{"*.go", "**/*"} {
		b.Run(pattern, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				page, err := files.FindFiles(b.Context(), []string{pattern}, "", 50, 0)
				if err != nil || len(page.Paths) != 50 || page.NextOffset == nil || page.Partial {
					b.Fatalf("page %+v, err %v", page, err)
				}
			}
		})
	}
}

func TestFindFilesPageMatchesFullListing(t *testing.T) {
	fs, root := testFiles(t)
	putFileFixture(t, root, ".gitignore", "/src/omit/\n*.tmp\n")
	putFileFixture(t, root, "src/.ignore", "!keep.tmp\n")
	putFileFixture(t, root, "src/keep.tmp", "")
	putFileFixture(t, root, "src/drop.tmp", "")
	putFileFixture(t, root, "src/omit/file.go", "")
	putFileFixture(t, root, ".sailry/worktrees/task/file.go", "")
	putFileFixture(t, root, ".git/private.go", "")
	for i := range 530 {
		name := fmt.Sprintf("src/dir-%d/test-%03d.go", i%3, i)
		putFileFixture(t, root, name, "")
		stamp := time.Unix(1700000000+int64((i*7)%11), 0)
		if err := os.Chtimes(filepath.Join(root, name), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	globs, err := CompileFileGlobs([]string{"*.go", "*.tmp"})
	if err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"", "src", "src/dir-1", "src/dir-1/test-001.go"} {
		full, err := fs.CollectFiles(t.Context(), scope, math.MaxUint64, globs)
		if err != nil {
			t.Fatal(err)
		}
		if scope == "" && len(full.Entries) != 531 {
			t.Fatalf("ignored files or metadata escaped: %d matches", len(full.Entries))
		}
		slices.SortFunc(full.Entries, func(a, b FoundFile) int {
			if cmp := b.Modified.Compare(a.Modified); cmp != 0 {
				return cmp
			}
			return strings.Compare(a.Path, b.Path)
		})
		for _, test := range []struct{ offset, limit uint64 }{{0, 1}, {0, 37}, {59, 120}, {500, 200}, {0, math.MaxUint64}, {math.MaxUint64, 50}, {530, 1}, {531, 100}} {
			got, err := fs.FindFiles(t.Context(), []string{"*.go", "*.tmp"}, scope, test.limit, test.offset)
			if err != nil {
				t.Fatal(err)
			}
			n := uint64(len(full.Entries))
			start := min(n, test.offset)
			end := start + min(test.limit, uint64(protocol.MAX_FIND_MATCHES), n-start)
			var want []string
			for _, item := range full.Entries[start:end] {
				want = append(want, item.Path)
			}
			if !slices.Equal(got.Paths, want) || got.Offset != test.offset || got.Visited != full.Report.Visited || got.Skipped != full.Report.Skipped || got.Truncated != (end < n) || got.Partial || (got.NextOffset != nil) != (end < n) || got.NextOffset != nil && *got.NextOffset != end {
				t.Fatalf("scope %q page %+v: got %d matches (next %v), want %d", scope, test, len(got.Paths), got.NextOffset, len(want))
			}
		}
	}
}
