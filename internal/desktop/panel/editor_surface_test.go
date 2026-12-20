package panel

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestDocumentEditorLocalChanges(t *testing.T) {
	for _, path := range []string{"note.txt", "note.md"} {
		t.Run(path, func(t *testing.T) {
			pr := editorFixture(path, "Original text")
			pr.OpenDocumentEditor(path, 0)
			pr.SetFile("other.txt", "Other text")
			mounted := ui.NewSignal(true)
			var view *ui.Context
			var last DocumentEditorState
			changes, attempts := 0, 0
			save := func() {
				attempts++
				// Reject the first shortcut synchronously, then leave a save pending.
				if attempts == 2 {
					pr.SetFileStatus(path, true, false)
				}
			}
			// Only the surface callback may read the snapshot: polling DocumentEditor
			// would synchronize the draft even if the notification were missing.
			changed := func() {
				state, ok := pr.DocumentEditor(path, true, 1)
				if !ok {
					t.Fatal("the mounted document has no snapshot")
				}
				last = state
				changes++
			}
			tt := ui.NewTester(func() {
				view = ui.Current()
				theme.Apply(view, "", theme.Light)
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
					ui.DynamicOn(mounted.Get, func(show bool) {
						if show {
							pr.RenderDocumentEditor(view, path, func() bool { return true }, save, changed)
						}
					})
				})
			}, 800, 600)
			t.Cleanup(tt.Close)
			tt.SetLocale("en")
			tt.Frame()
			tt.Frame()
			label := "Code editor"
			if path == "note.md" {
				label = "Rich text"
			}
			field, ok := tt.AccessNamed(label)
			if !ok || !last.Editable || last.Dirty || last.CanSave {
				t.Fatalf("initial editor: present=%v, snapshot=%+v", ok, last)
			}
			tt.ClickAt(ui.Point{X: field.Bounds.X + 40, Y: field.Bounds.Y + 8})
			tt.Frame()
			before := changes
			tt.Type("X")
			tt.Frame()
			if changes == before || !last.Dirty || !last.CanSave {
				t.Fatalf("typing did not enable Save: callbacks=%d, snapshot=%+v", changes-before, last)
			}

			before = changes
			tt.Key(editorPrimaryModifier(), ui.KeyS)
			tt.Frame()
			if attempts != 1 || changes == before || !last.CanSave {
				t.Fatalf("rejected shortcut: attempts=%d callbacks=%d snapshot=%+v", attempts, changes-before, last)
			}
			tt.Key(editorPrimaryModifier(), ui.KeyS)
			tt.Frame()
			if attempts != 2 || !last.Saving || last.CanSave {
				t.Fatalf("pending shortcut: attempts=%d snapshot=%+v", attempts, last)
			}
			pr.SetFileStatus(path, false, false)
			tt.Frame()
			if last.Saving || !last.CanSave {
				t.Fatalf("failed save did not restore the action: %+v", last)
			}
			before = changes
			pr.FileChanged("other.txt", "Unrelated edit")
			tt.Frame()
			if changes != before {
				t.Fatal("editing another document notified the mounted surface")
			}
			pr.DocumentEditorAction(view, path, "undo", 0)
			tt.Frame()
			if changes == before || last.Dirty || last.CanSave {
				t.Fatalf("undo did not disable Save: callbacks=%d, snapshot=%+v", changes-before, last)
			}

			mounted.Set(false)
			tt.Frame()
			if _, ok := tt.AccessNamed(label); ok {
				t.Fatal("the document surface is still mounted")
			}
			before = changes
			pr.FileChanged(path, "Edit after unmount")
			tt.Frame()
			if changes != before {
				t.Fatal("the unmounted surface still receives document changes")
			}
			for _, sites := range [][]string{tt.Untracked(), tt.OwnedWrites(), tt.StoreWrites(), tt.StaticEffects()} {
				if len(sites) != 0 {
					t.Errorf("unexpected signal diagnostics: %v", sites)
				}
			}
		})
	}
}
