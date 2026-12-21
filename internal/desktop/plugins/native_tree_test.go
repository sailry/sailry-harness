package plugins

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func testTreeRows(t *testing.T) {
	for _, variant := range []string{"resource", "branch"} {
		t.Run(variant, func(t *testing.T) {
			native := NewNativeBinding(t.Context())
			items := []nativeTreeItem{
				{ID: "folder", Label: "Folder", Children: []nativeTreeItem{{ID: "child", Label: "Child"}}},
				{ID: "file", Label: "File"},
				{ID: "empty", Label: "Empty", Folder: true},
			}
			current := ""
			var selected []string
			revision := ui.NewSignal(0)
			tester := ui.NewTester(func() {
				view := ui.Current()
				theme.Apply(view, "", theme.Light)
				ui.Dynamic(func() {
					revision.Get()
					encoded, err := json.Marshal(items)
					if err != nil {
						t.Fatal(err)
					}
					props, err := json.Marshal([]any{"tree", map[string]any{
						"items": string(encoded), "variant": variant, "current": current, "selected": selected,
					}})
					if err != nil {
						t.Fatal(err)
					}
					ui.Column().Style(sty.Width(sty.Fill), sty.Height(300)).Children(func() {
						_, err = native.renderTree(view, NativeElement{ID: 1, Module: "sailry/ui", Export: "ResourceTree", Props: props}, nil, nil)
						if err != nil {
							t.Fatal(err)
						}
					})
				})
			}, 400, 360)
			t.Cleanup(tester.Close)
			frame := func() {
				tester.Frame()
				tester.Frame()
			}
			row := func(label string) ui.AccessInfo {
				t.Helper()
				info, exists := tester.AccessByRole(ui.RoleTreeItem, label)
				if !exists {
					t.Fatalf("tree item %q is not shown", label)
				}
				return info
			}
			event := func(id, kind string) {
				t.Helper()
				select {
				case body := <-native.queue("tree", 128).events:
					var got struct{ Tree, ID, Kind string }
					if err := json.Unmarshal(body, &got); err != nil || got.Tree != "tree" || got.ID != id || got.Kind != kind {
						t.Fatalf("tree event %s (%v), want %s %s", body, err, id, kind)
					}
				default:
					t.Fatalf("missing %s event for %s", kind, id)
				}
			}
			click := func(label, id string) {
				t.Helper()
				current = id
				selected = []string{id}
				info := row(label)
				tester.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
				frame()
				event(id, "select")
			}
			frame()
			if row("Folder").Expanded || tester.HasText("Child") || row("File").Level != 1 {
				t.Fatal("initial tree hierarchy is incorrect")
			}
			click("Folder", "folder")
			event("folder", "expand")
			if !row("Folder").Expanded || row("Child").Level != 2 {
				t.Fatal("expanding a folder did not show its child")
			}
			// A folder with no children still opens and closes.
			click("Empty", "empty")
			event("empty", "expand")
			if !row("Empty").Expanded {
				t.Fatal("an empty folder did not open")
			}
			click("Child", "child")
			event("child", "open")
			// The package can reorder its roots without moving the focused
			// child to another item. Expansion remains package-declared.
			items[0].Expanded = true
			items[0], items[1] = items[1], items[0]
			revision.Set(1)
			frame()
			if child := row("Child"); !child.Focused || !child.Selected || child.Level != 2 || row("File").Focused {
				t.Fatalf("reordered tree lost its child identity: %+v", child)
			}
			selected = []string{"child", "file"}
			revision.Set(2)
			frame()
			if !row("Child").Selected || !row("File").Selected || row("Folder").Selected {
				t.Fatal("multiple selected rows were replaced by the branch cursor")
			}
			click("Folder", "folder")
			event("folder", "collapse")
			if row("Folder").Expanded || tester.HasText("Child") {
				t.Fatal("collapsing a folder left its child visible")
			}
			for i := range 24 {
				id := fmt.Sprintf("item%d", i)
				items = append(items, nativeTreeItem{ID: id, Label: id})
			}
			revision.Set(3)
			frame()
			img := tester.Image()
			for y := 305; y < 350; y++ {
				for x := 10; x < 150; x++ {
					if img.RGBAAt(x, y) != img.RGBAAt(0, y) {
						t.Fatalf("item painted outside the viewport at %d,%d", x, y)
					}
				}
			}
			tester.Scroll(ui.Point{X: 120, Y: 150}, 0, 1000)
			tester.Advance(300 * time.Millisecond)
			frame()
			if b := row("item23").Bounds; b.Y < 0 || b.H != 29 || b.Y+b.H > 300 {
				t.Fatalf("last tree item not fully visible: %v", b)
			}
			click("item23", "item23")
			event("item23", "open")
		})
	}
	// open:"double" selects a file on a click and opens it on a double click,
	// as a file manager does.
	t.Run("double", func(t *testing.T) {
		native := NewNativeBinding(t.Context())
		encoded, err := json.Marshal([]nativeTreeItem{{ID: "file", Label: "File"}})
		if err != nil {
			t.Fatal(err)
		}
		props, err := json.Marshal([]any{"tree", map[string]any{"items": string(encoded), "variant": "resource", "open": "double", "current": "file", "selected": []string{"file"}}})
		if err != nil {
			t.Fatal(err)
		}
		tester := ui.NewTester(func() {
			view := ui.Current()
			theme.Apply(view, "", theme.Light)
			ui.Column().Style(sty.Size(sty.Fill)).Children(func() {
				ui.Dynamic(func() {
					if _, err := native.renderTree(view, NativeElement{ID: 1, Module: "sailry/ui", Export: "ResourceTree", Props: props}, nil, nil); err != nil {
						t.Fatal(err)
					}
				})
			})
		}, 400, 300)
		tester.Frame()
		tester.Frame()
		info, exists := tester.AccessByRole(ui.RoleTreeItem, "File")
		if !exists {
			t.Fatal("tree item File is not shown")
		}
		x, y := info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2
		kinds := func() []string {
			var got []string
			for {
				select {
				case body := <-native.queue("tree", 128).events:
					var event struct{ Kind string }
					if err := json.Unmarshal(body, &event); err != nil {
						t.Fatal(err)
					}
					got = append(got, event.Kind)
				default:
					return got
				}
			}
		}
		tester.ClickAt(ui.Point{X: x, Y: y})
		tester.Frame()
		if got := kinds(); len(got) != 1 || got[0] != "select" {
			t.Fatalf("a click sent %v, want only select", got)
		}
		tester.ClickCount(ui.Point{X: x, Y: y}, 2)
		tester.Frame()
		if got := kinds(); !slices.Contains(got, "open") {
			t.Fatalf("a double click sent %v, want open", got)
		}
	})
}
