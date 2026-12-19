//go:build mygo1

package fileview

import (
	"image"
	"slices"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// TestDialog asserts the preview dialog draws a file as the panel does: its
// path over its text with Copy, a file it cannot draw by name, a file past
// the limit by its state, and Open only where the owner gives it.
func TestDialog(t *testing.T) {
	text := func(key string) string { return i18n.In("en", key) }
	draw := func(f conversation.File, cb Callbacks, progress ...float64) (*ui.Tester, *bool) {
		open, view := true, &View{}
		if len(progress) > 0 {
			view.Progress = progress[0]
		}
		tester := uitest.New(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			if open {
				Dialog(c, "preview", view, f, &open, cb)
			}
		}, 1200, 800, 1, "en", uitest.Quiet)
		t.Cleanup(tester.Close)
		tester.Frame()
		tester.Frame()
		return tester, &open
	}
	t.Run("code", func(t *testing.T) {
		tester, open := draw(conversation.File{ID: "f", Path: "/srv/main.go", Kind: conversation.CodeFile, Text: "package main"}, Callbacks{})
		// The code shows in Kit's read-only code editor, which names itself.
		if !tester.HasText("/srv/main.go") || !tester.HasText("Code editor") {
			t.Fatalf("missing path or text: %q", tester.Texts())
		}
		if _, copy := tester.AccessNamed(text("content_copy")); !copy {
			t.Error("a text file has no Copy")
		}
		if _, external := tester.AccessNamed(text("files_open_system")); external {
			t.Error("Open shows without an owner to open the file")
		}
		// ⌘F opens the editor's find bar over the text.
		tester.Key(ui.Cmd, ui.KeyF)
		tester.Frame()
		if !tester.HasText("Find") {
			t.Fatalf("⌘F opened no find bar: %q", tester.Texts())
		}
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
		if !*open || tester.HasText("Find") {
			t.Fatalf("first Escape must dismiss only the editor's find bar, open=%v texts=%q", *open, tester.Texts())
		}
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
		if *open {
			t.Error("Escape left the preview open")
		}
	})
	t.Run("loading", func(t *testing.T) {
		tester, _ := draw(conversation.File{ID: "f", Path: "/srv/main.go", Kind: conversation.CodeFile, State: conversation.PreviewLoading}, Callbacks{}, 0.4)
		bar, ok := tester.AccessByRole(ui.RoleProgress, text("artifact_preview_loading"))
		if !ok || bar.Now < 0.39 || bar.Now > 0.41 {
			t.Fatalf("no progress bar while loading: %+v %q", bar, tester.Texts())
		}
	})
	t.Run("unsupported", func(t *testing.T) {
		tester, _ := draw(conversation.File{ID: "f", Path: "/srv/app.bin", Kind: conversation.OtherFile}, Callbacks{OpenExternal: func() {}})
		if !tester.HasText("app.bin") || tester.HasText(text("content_copy")) {
			t.Fatalf("an unsupported file is not named alone: %q", tester.Texts())
		}
		if _, external := tester.AccessNamed(text("files_open_system")); !external {
			t.Fatal("no Open for a file its owner can open")
		}
	})
	t.Run("large", func(t *testing.T) {
		tester, _ := draw(conversation.File{ID: "f", Path: "/srv/huge.log", Kind: conversation.TextFile, State: conversation.PreviewLarge}, Callbacks{})
		if !tester.HasText(text("artifact_preview_large")) {
			t.Fatalf("no too-large state: %q", tester.Texts())
		}
		if _, copy := tester.AccessNamed(text("content_copy")); copy {
			t.Error("Copy shows for a file with no text read")
		}
	})
}

func TestImageDialog(t *testing.T) {
	file := conversation.File{ID: "picture", Path: "picture.png", Kind: conversation.ImageFile, State: conversation.PreviewLoading}
	open, view := true, &View{}
	var actions []kit.ImageAction
	cb := Callbacks{Image: func(action kit.ImageAction, shown conversation.Image) {
		if shown.ID != file.ID || shown.Source != file.Image.Source {
			t.Error("image action lost the picture's captured source")
		}
		actions = append(actions, action)
	}}
	tester := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		Dialog(c, "preview", view, file, &open, cb)
	}, 1200, 800, 1, "en", uitest.Quiet)
	t.Cleanup(tester.Close)
	tester.Frame()
	tester.Frame()
	assertViewer := func() {
		t.Helper()
		dialog, ok := tester.AccessByRole(ui.RoleDialog, i18n.In("en", "chat_image_preview"))
		if !ok || dialog.Bounds.W != 1200 || dialog.Bounds.H != 800 {
			t.Fatalf("picture did not open in the window's image viewer: %+v, %q", dialog, tester.Texts())
		}
	}
	assertViewer()
	tester.Key(0, ui.KeyEqual)
	tester.Frame()
	bitmap := ui.NewBitmap(image.NewNRGBA(image.Rect(0, 0, 400, 300)))
	file.State = conversation.PreviewReady
	file.Image = &conversation.Image{ID: file.ID, Name: file.Name(), Width: 400, Height: 300, Source: bitmap}
	view.UpdateDialog(file, cb)
	tester.Frame()
	assertViewer()
	if !tester.HasText("125%") {
		t.Fatal("finishing the image read reset the viewer's zoom")
	}
	if picture, ok := tester.AccessNamed(file.Name()); !ok || picture.Bounds.W != 500 || picture.Bounds.H != 375 {
		t.Fatalf("finished image did not appear at 125%%: %+v", picture)
	}
	for _, key := range []string{"content_copy", "files_download", "files_open_system"} {
		if err := tester.Click(i18n.In("en", key)); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(actions, []kit.ImageAction{kit.ImageCopy, kit.ImageSave, kit.ImageOpen}) {
		t.Fatalf("image toolbar actions = %v", actions)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	tester.Frame()
	if open {
		t.Fatal("Escape left the image viewer open")
	}
	if len(view.images.Images) != 0 {
		t.Fatal("the closed viewer kept the decoded picture")
	}
	if _, ok := tester.AccessByRole(ui.RoleDialog, i18n.In("en", "chat_image_preview")); ok {
		t.Fatal("a closed image viewer reopened on the next frame")
	}
	if len(tester.Untracked()) != 0 || len(tester.OwnedWrites()) != 0 {
		t.Fatalf("untracked=%v, owned writes=%v", tester.Untracked(), tester.OwnedWrites())
	}
}

func TestImageDialogClickOutside(t *testing.T) {
	for _, mode := range []struct {
		name string
		mode theme.Mode
	}{{"light", theme.Light}, {"dark", theme.Dark}} {
		t.Run(mode.name, func(t *testing.T) {
			bitmap := ui.NewBitmap(image.NewNRGBA(image.Rect(0, 0, 400, 300)))
			file := conversation.File{ID: "picture", Path: "picture.png", Kind: conversation.ImageFile, State: conversation.PreviewReady,
				Image: &conversation.Image{ID: "picture", Name: "picture.png", Width: 400, Height: 300, Source: bitmap}}
			open, view, opens := true, &View{}, ui.NewSignal(0)
			tester := uitest.New(func(c *ui.Context) {
				theme.Apply(c, "", mode.mode)
				// An opener underneath the modal where the click lands, so its
				// release must not open another preview.
				ui.ButtonBase().Key("opener").Label("Open picture").Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Size(80)).OnClick(func() {
					open = true
					opens.Set(opens.Peek() + 1)
				})
				ui.DynamicOn(opens.Get, func(_ int) { Dialog(c, "preview", view, file, &open, Callbacks{}) })
			}, 1200, 800, 1, "en", uitest.Quiet)
			t.Cleanup(tester.Close)
			tester.Frame()
			tester.Frame()
			if _, ok := tester.AccessByRole(ui.RoleButton, i18n.In("en", "close")); ok {
				t.Fatal("the image viewer still has a close button")
			}
			// A click on the picture keeps the viewer open.
			tester.ClickAt(ui.Point{X: 600, Y: 400})
			tester.Frame()
			tester.Frame()
			if !open || !view.images.Open {
				t.Fatal("a click on the picture closed the viewer")
			}
			for round := range 2 {
				tester.Press(ui.Point{X: 1160, Y: 40}, 0)
				if !open {
					t.Fatal("the viewer closed before release")
				}
				tester.Release(ui.Point{X: 1160, Y: 40})
				tester.Frame()
				tester.Frame()
				if open || view.images.Open || opens.Peek() != round {
					t.Fatalf("closing reopened the preview: owner=%v viewer=%v opens=%d", open, view.images.Open, opens.Peek())
				}
				if _, ok := tester.AccessByRole(ui.RoleDialog, i18n.In("en", "chat_image_preview")); ok {
					t.Fatal("a closed image viewer is still visible")
				}
				if len(view.images.Images) != 0 {
					t.Fatal("the dismissed viewer kept the decoded picture")
				}
				if round == 0 {
					if err := tester.Click("Open picture"); err != nil {
						t.Fatal(err)
					}
					tester.Frame()
					tester.Frame()
				}
			}
		})
	}
}

func TestPreviewDialogReleasesEditorOnClose(t *testing.T) {
	var view View
	file := conversation.File{ID: "preview", Path: "preview.txt", Kind: conversation.TextFile, Text: "notes"}
	open := true
	opening := ui.NewSignal(0)
	tester := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.DynamicOn(opening.Get, func(_ int) { Dialog(c, "preview", &view, file, &open, Callbacks{}) })
	}, 520, 340, 1, "en", uitest.Quiet)
	t.Cleanup(tester.Close)
	for round := range 16 {
		open = true
		opening.Set(round)
		tester.Frame()
		if view.editor == nil {
			t.Fatalf("preview %d has no editor", round)
		}
		tester.Key(0, ui.KeyEscape)
		tester.Frame()
		if open || view.editor != nil {
			t.Fatalf("preview %d still owns its editor after dismissal", round)
		}
	}
}

func TestPreviewReadAndResize(t *testing.T) {
	var view View
	file := conversation.File{ID: "f", Path: "notes.txt", Kind: conversation.TextFile, State: conversation.PreviewLoading}
	open, downloads := true, 0
	tt := uitest.New(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		Dialog(c, "preview", &view, file, &open, Callbacks{})
	}, 660, 420, 1, "en", uitest.Quiet)
	t.Cleanup(tt.Close)
	view.SetProgress(.6)
	tt.Frame()
	if bar, ok := tt.AccessByRole(ui.RoleProgress, i18n.In("en", "artifact_preview_loading")); !ok || bar.Now != .6 {
		t.Fatalf("progress not updated: %+v", bar)
	}
	file.State, file.Text = conversation.PreviewReady, "ready"
	view.UpdateDialog(file, Callbacks{Download: func() { downloads++ }})
	tt.Frame()
	st := view.editor
	if st == nil || st.Buffer.String() != file.Text || !st.ReadOnly {
		t.Fatal("read completion did not bind its read-only buffer")
	}
	if err := tt.Click(i18n.In("en", "files_download")); err != nil || downloads != 1 {
		t.Fatalf("new download action: %d, %v", downloads, err)
	}
	before, ok := tt.AccessByRole(ui.RoleTextField, "Code editor")
	tt.Resize(900, 620)
	tt.Frame()
	after, visible := tt.AccessByRole(ui.RoleTextField, "Code editor")
	if !ok || !visible || after.Bounds.W <= before.Bounds.W || after.Bounds.H <= before.Bounds.H || st != view.editor {
		t.Fatalf("resize did not retain and grow the editor: %v to %v", before.Bounds, after.Bounds)
	}
	if err := tt.Click(i18n.In("en", "close")); err != nil {
		t.Fatal(err)
	}
	view.UpdateDialog(file, Callbacks{})
	tt.Frame()
	if open || view.editor != nil || tt.HasText("Code editor") {
		t.Fatal("late read reopened the dismissed dialog")
	}
	if len(tt.Untracked()) != 0 || len(tt.OwnedWrites()) != 0 {
		t.Fatalf("untracked=%v, owned writes=%v", tt.Untracked(), tt.OwnedWrites())
	}
}

func TestDocumentPanelPageWidth(t *testing.T) {
	bitmap := ui.NewBitmap(image.NewNRGBA(image.Rect(0, 0, 100, 120)))
	defer bitmap.Update(image.NewRGBA(image.Rectangle{}))
	doc := Document{pages: []*ui.Bitmap{bitmap}}
	for _, width := range []int{360, 700} {
		tt := uitest.New(func(c *ui.Context) { theme.Apply(c, "", theme.Dark); doc.DrawPanel(c, "pdf") }, width, 1000, 1, "en", uitest.Quiet)
		t.Cleanup(tt.Close)
		tt.Frame()
		tt.Frame()
		page, ok := tt.AccessByRole(ui.RoleImage, i18n.In("en", "artifact_preview_page", "page", "1"))
		if !ok || page.Bounds.X != 0 || page.Bounds.W != float32(width) || page.Bounds.H != float32(width*120/100) {
			t.Fatalf("page does not fill %d DIP: %v", width, page.Bounds)
		}
	}
}
