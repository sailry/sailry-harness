package node

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"lukechampine.com/blake3"
)

// Presented files carry their worktree path, media type, size and revision,
// once each; a missing, escaping or directory path refuses the whole call.
func TestPresentFiles(t *testing.T) {
	t.Parallel()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"report.docx": "docx", "out/page.html": "<p>page</p>", "data.unknownext": "x"} {
		filename := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(filename), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files, err := presentFiles(t.Context(), root, []string{"./report.docx", "out/page.html", "report.docx", " data.unknownext "})
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		path, mime string
		size       uint64
	}{
		{"report.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", 4},
		{"out/page.html", "text/html", 11},
		{"data.unknownext", "application/octet-stream", 1},
	}
	if len(files) != len(want) {
		t.Fatalf("presented %+v", files)
	}
	for index, file := range files {
		data, err := os.ReadFile(filepath.Join(root, want[index].path))
		revision := fmt.Sprintf("%x", blake3.Sum256(data))
		if err != nil {
			t.Fatal(err)
		}
		if file.Path != want[index].path || file.Mime != want[index].mime || file.Size == nil || *file.Size != want[index].size || file.Revision == nil || *file.Revision != revision {
			t.Fatalf("file %d is %+v, want %+v", index, file, want[index])
		}
	}
	for _, paths := range [][]string{{"report.docx", "missing.pdf"}, {"../outside.txt"}, {"out"}, {"/etc/hosts"}} {
		files, err := presentFiles(t.Context(), root, paths)
		if err == nil || files != nil {
			t.Fatalf("%v presented %+v, %v", paths, files, err)
		}
	}
}

// macOS changes file status metadata when another application attaches
// attributes to a file. This must not invalidate a delivered copy.
func TestPresentFilesUsesContentVersion(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"交付.html", "images.zip"} {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte("before"), 0600); err != nil {
			t.Fatal(err)
		}
		present := func() string {
			f, err := presentFiles(t.Context(), root, []string{name})
			if err != nil {
				t.Fatal(err)
			}
			return *f[0].Revision
		}
		original := present()
		if err := os.Chmod(path, 0400); err != nil {
			t.Fatal(err)
		}
		if present() != original {
			t.Fatal("metadata invalidated a delivered file")
		}
		if err := os.Chmod(path, 0600); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("after!"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		if present() == original {
			t.Fatal("same-size rewrite retained the delivered version")
		}
	}
}
