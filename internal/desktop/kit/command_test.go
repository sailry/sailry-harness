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

func TestCommandRetainsPressOnEquivalentResults(t *testing.T) {
	open, query, sel := ui.NewSignal(true), ui.NewSignal(""), ui.NewSignal(0)
	rows := []CommandItem{{ID: "1", Label: "History"}, {ID: "2", Label: "Next"}}
	version := ui.NewSignal(struct{}{})
	picked := -1
	tt := uitest.Fast(func(c *ui.Context) {
		Command(c, "history", open, query, sel, func() []CommandItem {
			version.Get()
			return rows
		}, CommandProps{Placeholder: "Search"}, func(i int) { picked = i })
	}, 680, 480, "en")
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	row, ok := tt.AccessByRole(ui.RoleButton, "History")
	if !ok {
		t.Fatal("missing history row")
	}
	at := row.Bounds.Center()
	tt.Press(at, 0)
	tt.Frame()
	for range 4 {
		rows = append([]CommandItem(nil), rows...)
		version.Notify()
		tt.Frame()
	}
	tt.Release(at)
	tt.Frame()
	if picked != 0 {
		t.Fatalf("unchanged results lost press: %d", picked)
	}
	rows[0].Label = "Renamed"
	rows[0].Disabled = true
	version.Notify()
	tt.Frame()
	if item, found := tt.AccessByRole(ui.RoleButton, "Renamed"); !found || !item.Disabled {
		t.Fatal("in-place edit did not refresh the row")
	}
}
