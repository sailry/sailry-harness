//go:build mygo1

package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestFilePreviewHostUpdates(t *testing.T) {
	app := shell.NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}})
	var current *previewDialog
	closed := 0
	app.Hooks.FilePreview = func(c *ui.Context) {
		mountFilePreview(c, app, func() *previewDialog { return current }, func() {
			closed++
			current = nil
			app.Notify()
		})
	}
	tt := uitest.Fast(app.View, 1000, 700, "en")
	t.Cleanup(tt.Close)
	p := &previewDialog{open: true, file: conversation.File{ID: "file-preview", Path: "notes.txt", State: conversation.PreviewLoading}}
	current = p
	app.Notify()
	tt.Frame()
	p.view.Progress = .5
	app.Notify()
	tt.Frame()
	if bar, ok := tt.AccessByRole(ui.RoleProgress, i18n.In("en", "artifact_preview_loading")); !ok || bar.Now != .5 {
		t.Fatalf("progress did not follow the read: %+v", bar)
	}
	p.file.State, p.file.Text = conversation.PreviewReady, "loaded"
	app.Notify()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	app.Notify()
	tt.Frame()
	if !tt.HasText("Find") || !tt.HasText("Code editor") {
		t.Fatalf("host update replaced the editor: %q", tt.Texts())
	}
	current = &previewDialog{open: true, file: conversation.File{ID: p.file.ID, Path: "next.txt", State: conversation.PreviewLoading}}
	p.open = false
	app.Notify()
	tt.Frame()
	if closed != 0 || !tt.HasText("next.txt") || tt.HasText("notes.txt") {
		t.Fatalf("late close retired a replacement: %d, %q", closed, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if closed != 1 || current != nil || tt.HasText("next.txt") {
		t.Fatalf("dismissal did not release the current read exactly once: %d", closed)
	}
}
