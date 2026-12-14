package panel

import (
	"strings"
	"testing"
)

func TestEditorDraftTextLifecycle(t *testing.T) {
	const path = "preview.md"
	pr := editorFixture(path, "body\r\n")
	pr.Files.Show(path)
	check := func(want string, dirty bool) {
		t.Helper()
		if got, changed := pr.FileDraft(path); got != want || changed != dirty {
			t.Fatalf("draft = %q, dirty = %v; want %q, %v", got, changed, want, dirty)
		}
	}
	check("body\r\n", false)
	pr.SetFile(path, "body\n\n") // Same draft, different suffix of the same length.
	check("body\n\n", false)
	pr.FileChanged(path, "edit")
	check("edit\n\n", true)
	pr.SetFile(path, "disk\r\n")
	check("edit\n\n", true)
	pr.FileChanged(path, "next")
	check("next\n\n", true)
	pr.SavedFile(path, "edit\n\n") // The previous save completed after another edit.
	check("next\n\n", true)
	pr.FileChanged(path, "edit")
	check("edit\n\n", false)
	pr.FileChanged(path, "line\n")
	pr.SavedFile(path, "line\n\n\n")
	check("line\n\n\n", false)
	pr.FileChanged(path, "more")
	check("more\n\n", true)
	pr.DropFileDraft(path)
	check("line\n\n\n", false)
	pr.SetFile(path, "\r\n")
	check("\r\n", false)
	pr.FileChanged(path, "old")
	check("old\r\n", true)
	pr.Files.Close(path)
	check("", false)
	pr.Files.Show(path)
	pr.SetFile(path, "new")
	check("new", false)
	pr.FileChanged(path, "")
	check("", true)
}

func TestEditorDraftTextAllocations(t *testing.T) {
	const path = "preview.md"
	base := strings.Repeat("# Title\n", 8192)
	pr := editorFixture(path, base)
	item := pr.Files.item(path)
	var got string
	if n := testing.AllocsPerRun(100, func() {
		pr.SetFile(path, base)
		got = item.draftText()
	}); n != 0 || got != base {
		t.Fatalf("loaded preview: %v allocations, %d bytes", n, len(got))
	}
	pr.FileChanged(path, "edited"+item.draft)
	if n := testing.AllocsPerRun(100, func() { got = item.draftText() }); n != 0 || got != "edited"+base {
		t.Fatalf("repeated edited preview: %v allocations, %d bytes", n, len(got))
	}
}

func BenchmarkEditorDraftText(b *testing.B) {
	const path = "preview.md"
	pr := editorFixture(path, strings.Repeat("# Title\n", 8192))
	item := pr.Files.item(path)
	b.Run("concat", func(b *testing.B) {
		b.ReportAllocs()
		var text string
		for b.Loop() {
			text = item.draft + item.suffix
		}
		if text != item.base {
			b.Fatal("wrong concatenated text")
		}
	})
	for _, name := range []string{"loaded", "edited"} {
		b.Run(name, func(b *testing.B) {
			if name == "edited" {
				pr.FileChanged(path, "!"+item.draft[1:])
			}
			want := item.draftText()
			b.ReportAllocs()
			var text string
			for b.Loop() {
				text = item.draftText()
			}
			if text != want {
				b.Fatal("wrong preview text")
			}
		})
	}
}
