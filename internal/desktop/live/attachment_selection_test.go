package live

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/composer"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
)

func TestComposerNativeAttachmentSelection(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	a, b := filepath.Join(dir, "notes.md"), filepath.Join(sub, "notes.md")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, []byte("abc"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		mode  view.AttachmentPickMode
		paths []string
		want  view.AttachmentSelection
	}{{view.PickSingleFile, []string{a}, view.AttachmentSelection{Files: 1, Bytes: 3}}, {view.PickMultipleFiles, []string{a, b}, view.AttachmentSelection{Files: 2, Bytes: 6}}, {view.PickDirectory, []string{dir}, view.AttachmentSelection{Directories: 1}}, {view.PickDirectory, nil, view.AttachmentSelection{}}} {
		batch, err := collectPicked(t.Context(), tc.mode, tc.paths, composer.MaxAttachments)
		if err != nil || batch.AttachmentSelection != tc.want {
			t.Fatalf("selection %#v: %v, %v", tc, batch, err)
		}
		if tc.mode == view.PickDirectory && len(tc.paths) > 0 && (len(batch.folders) != 1 || batch.folders[0] != dir || len(batch.cards) != 0) {
			t.Fatal("expected only the chosen folder")
		}
		for _, card := range batch.cards {
			file, err := card.OpenPicked()
			if err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(file)
			file.Close()
			if err != nil || string(got) != "abc" {
				t.Fatal(got, err)
			}
		}
	}
	batch, err := collectPicked(t.Context(), view.PickSingleFile, []string{a}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(a, a+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a, []byte("xyz"), 0600); err != nil {
		t.Fatal(err)
	}
	if f, err := batch.cards[0].OpenPicked(); err == nil {
		f.Close()
		t.Fatal("replaced source admitted")
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "outside")); err != nil {
		t.Skip(err)
	}
	if got, err := collectPicked(t.Context(), view.PickDirectory, []string{dir}, 0); err != nil || got.Directories != 1 || len(got.cards) != 0 {
		t.Fatal("selection inspected a link inside the folder", got, err)
	}
}

func TestMixedDropRejectsWholeSelection(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "direct.txt")
	folder := filepath.Join(dir, "nested")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{file, filepath.Join(folder, "one"), filepath.Join(folder, "two")} {
		if err := os.WriteFile(p, []byte("sample"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		path  string
		slots int
	}{
		{folder, 0}, {filepath.Join(dir, "missing"), 8}, {"relative", 8},
	} {
		if batch, err := collectEntries(t.Context(), []string{file, tc.path}, tc.slots); err == nil || len(batch.cards) != 0 || len(batch.folders) != 0 {
			t.Fatalf("partial selection for %q: %v, %v", tc.path, batch, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if batch, err := collectEntries(ctx, []string{file, folder}, 3); err != context.Canceled || len(batch.cards) != 0 || len(batch.folders) != 0 {
		t.Fatal(batch, err)
	}
}

func TestComposerNativeAttachmentLimits(t *testing.T) {
	dir := t.TempDir()
	create := func(name string, size int64) string {
		t.Helper()
		p := filepath.Join(dir, name)
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = f.Truncate(size); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := create("a", attachmentMaximum), create("b", 1)
	for _, tc := range []struct {
		mode     view.AttachmentPickMode
		paths    []string
		capacity int
	}{{view.PickSingleFile, []string{a, b}, 8}, {view.PickMultipleFiles, []string{a, b}, 8}, {view.PickDirectory, []string{a}, 8}, {view.PickSingleFile, []string{"relative"}, 8}, {view.PickSingleFile, []string{dir}, 8}} {
		got, err := collectPicked(t.Context(), tc.mode, tc.paths, tc.capacity)
		if err == nil || len(got.cards) != 0 || got.Files != 0 {
			t.Fatalf("partially accepted %#v: %#v %v", tc, got, err)
		}
	}
	if _, err := collectPicked(t.Context(), view.PickSingleFile, []string{a}, 1); err != nil {
		t.Fatal(err)
	}
	many := t.TempDir()
	for i := range 100 {
		if err := os.Mkdir(filepath.Join(many, fmt.Sprint(i)), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(many, "file"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{many, dir, t.TempDir()} {
		got, err := collectEntries(t.Context(), []string{folder}, 0)
		if err != nil || got.Files != 0 || got.Bytes != 0 || got.Directories != 1 || len(got.cards) != 0 || got.folders[0] != folder {
			t.Fatal("folder used an upload slot or exposed children", got, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := collectPicked(ctx, view.PickSingleFile, []string{a}, 1); err != context.Canceled {
		t.Fatal(err)
	}
}
