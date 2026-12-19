//go:build !mygo1

package fileview

import (
	"image"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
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
		tester := ui.NewTester(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			if open {
				Dialog(c, "preview", view, f, &open, cb)
			}
		}, 1200, 800)
		tester.SetLocale("en")
		tester.SetPreferences(ui.Preferences{ReduceMotion: true})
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
		if _, copy := tester.Access(text("content_copy")); !copy {
			t.Error("a text file has no Copy")
		}
		if _, external := tester.Access(text("files_open_system")); external {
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
		if _, external := tester.Access(text("files_open_system")); !external {
			t.Fatal("no Open for a file its owner can open")
		}
	})
	t.Run("large", func(t *testing.T) {
		tester, _ := draw(conversation.File{ID: "f", Path: "/srv/huge.log", Kind: conversation.TextFile, State: conversation.PreviewLarge}, Callbacks{})
		if !tester.HasText(text("artifact_preview_large")) {
			t.Fatalf("no too-large state: %q", tester.Texts())
		}
		if _, copy := tester.Access(text("content_copy")); copy {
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
	tester := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		Dialog(c, "preview", view, file, &open, cb)
	}, 1200, 800)
	tester.SetLocale("en")
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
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
	tester.Frame()
	assertViewer()
	if !tester.HasText("125%") {
		t.Fatal("finishing the image read reset the viewer's zoom")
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
			open, view, opens := true, &View{}, 0
			tester := ui.NewTester(func(c *ui.Context) {
				theme.Apply(c, "", mode.mode)
				// An opener underneath the modal where the click lands, so its
				// release must not open another preview.
				ui.ButtonBase(c.Key("opener")).Label("Open picture").Absolute().Top(0).Right(0).Size(80, 80).OnClick(func() {
					open = true
					opens++
				})
				Dialog(c, "preview", view, file, &open, Callbacks{})
			}, 1200, 800)
			tester.SetLocale("en")
			tester.SetPreferences(ui.Preferences{ReduceMotion: true, ReduceTransparency: true})
			tester.Frame()
			tester.Frame()
			if _, ok := tester.AccessByRole(ui.RoleButton, i18n.In("en", "close")); ok {
				t.Fatal("the image viewer still has a close button")
			}
			// A click on the picture keeps the viewer open.
			tester.ClickAt(600, 400)
			tester.Frame()
			tester.Frame()
			if !open || !view.images.Open {
				t.Fatal("a click on the picture closed the viewer")
			}
			for round := range 2 {
				tester.Press(1160, 40)
				if !open {
					t.Fatal("the viewer closed before release")
				}
				tester.Release(1160, 40)
				tester.Frame()
				tester.Frame()
				if open || view.images.Open || opens != round {
					t.Fatalf("closing reopened the preview: owner=%v viewer=%v opens=%d", open, view.images.Open, opens)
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
	tester := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		if open {
			Dialog(c, "preview", &view, file, &open, Callbacks{})
		}
	}, 520, 340)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	for round := range 16 {
		open = true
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

func TestDocumentPanelPageWidth(t *testing.T) {
	bitmap := ui.NewBitmap(image.NewNRGBA(image.Rect(0, 0, 100, 120)))
	defer bitmap.Update(image.NewRGBA(image.Rectangle{}))
	doc := Document{pages: []*ui.Bitmap{bitmap}}
	for _, width := range []int{360, 700} {
		tt := ui.NewTester(func(c *ui.Context) { theme.Apply(c, "", theme.Dark); doc.DrawPanel(c, "pdf") }, width, 1000)
		tt.SetLocale("en")
		tt.Frame()
		tt.Frame()
		page, ok := tt.AccessByRole(ui.RoleImage, i18n.In("en", "artifact_preview_page", "page", "1"))
		if !ok || page.Bounds.X != 0 || page.Bounds.W != float32(width) || page.Bounds.H != float32(width*120/100) {
			t.Fatalf("page does not fill %d DIP: %v", width, page.Bounds)
		}
	}
}
