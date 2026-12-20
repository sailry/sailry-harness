package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestCommandNavigationAndFiltering(t *testing.T) {
	open, query, sel := ui.NewSignal(false), ui.NewSignal(""), ui.NewSignal(5)
	folder := ui.NewSignal(true)
	picked := -1
	tt := uitest.Fast(func(c *ui.Context) {
		Command(c, "picker", open, query, sel, func() []CommandItem {
			if query.Get() != "" {
				return nil
			}
			if !folder.Get() {
				return []CommandItem{{Label: "Root"}}
			}
			return []CommandItem{{Label: "First", Group: "Files"}, {Label: "Last", Group: "Other", Disabled: true}}
		}, CommandProps{Placeholder: "Filter", Empty: "No match", Back: func() bool {
			was := folder.Peek()
			folder.Set(false)
			return was
		}}, func(i int) { picked = i })
	}, 680, 480, "en")
	t.Cleanup(tt.Close)
	open.Set(true)
	tt.Frame()
	key := func(k ui.Key) { tt.Key(0, k); tt.Frame() }
	if sel.Peek() != 0 || !tt.HasText("Files") || !tt.HasText("Other") {
		t.Fatalf("initial selection %d, rows %v", sel.Peek(), tt.Texts())
	}
	key(ui.KeyUp)
	key(ui.KeyEnter)
	if sel.Peek() != 1 || picked != -1 {
		t.Fatalf("disabled row: selection %d, picked %d", sel.Peek(), picked)
	}
	key(ui.KeyDown)
	key(ui.KeyEnter)
	if picked != 0 {
		t.Fatalf("wrapped submit picked %d", picked)
	}
	key(ui.KeyDown)
	tt.Type("x")
	tt.Frame()
	if sel.Peek() != 0 || !tt.HasText("No match") {
		t.Fatalf("filter: selection %d, rows %v", sel.Peek(), tt.Texts())
	}
	key(ui.KeyEscape)
	if query.Peek() != "" || !folder.Peek() || !open.Peek() || !tt.HasText("First") {
		t.Fatalf("Escape did not clear only the query: %q %v", query.Peek(), tt.Texts())
	}
	key(ui.KeyBackspace)
	if !open.Peek() || !tt.HasText("Root") {
		t.Fatalf("Backspace did not navigate: %v", tt.Texts())
	}
	folder.Set(true)
	tt.Frame()
	key(ui.KeyEscape)
	if !open.Peek() || !tt.HasText("Root") {
		t.Fatalf("Escape did not navigate: %v", tt.Texts())
	}
	key(ui.KeyEscape)
	if open.Peek() {
		t.Fatal("Escape did not close at the root")
	}
	if writes := tt.OwnedWrites(); len(writes) != 0 {
		t.Fatalf("command selection wrote while rendering: %v", writes)
	}
}
