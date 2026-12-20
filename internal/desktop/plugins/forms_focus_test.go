package plugins

import (
	"encoding/json"
	"slices"
	"testing"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestNativeFormFocusAcrossSnapshots(t *testing.T) {
	for kind, options := range map[string]string{
		"input": `{"label":"Draft"}`,
		"modal": `{"label":"Draft"}`,
		"area":  `{"label":"Draft","multiline":true}`,
		"code":  `{"label":"Draft","multiline":true,"language":"sql"}`,
	} {
		t.Run(kind, func(t *testing.T) {
			native := NewNativeBinding(t.Context())
			defer native.close()
			id, err := native.formOperation(t.Context(), "createText", []json.RawMessage{json.RawMessage(`""`), json.RawMessage(options)})
			if err != nil {
				t.Fatal(err)
			}
			var events []string
			native.OnEmit = func(name string, value any) {
				if name == "text" {
					events = append(events, value.(map[string]any)["kind"].(string))
				}
			}
			revision := ui.NewSignal(0)
			tt := ui.NewTester(func() {
				view := ui.Current()
				theme.Apply(view, "", theme.Light)
				ui.Column().Style(sty.Size(sty.Fill)).Children(func() {
					ui.DynamicOn(revision.Get, func(n int) {
						if n == 4 {
							return
						}
						props, _ := json.Marshal([]any{id, map[string]bool{"disabled": n == 3}})
						field := NativeElement{ID: uint64(n + 1), Export: "TextField", Props: props}
						if kind == "modal" {
							modal := NativeElement{Children: []*NativeElement{&field}, RenderChild: func(c *ui.Context, child *NativeElement) (ui.Element, error) {
								return native.renderText(c, *child, nil, nil)
							}}
							if _, err := native.renderModal(view, modal, "dialog", map[string]json.RawMessage{"form": json.RawMessage(`true`), "open": json.RawMessage(`true`)}); err != nil {
								t.Fatal(err)
							}
							return
						}
						if _, err := native.renderText(view, field, nil, nil); err != nil {
							t.Fatal(err)
						}
					})
				})
			}, 600, 400)
			defer tt.Close()
			defer func() {
				for _, sites := range [][]string{tt.Untracked(), tt.OwnedWrites(), tt.StoreWrites(), tt.StaticEffects()} {
					if len(sites) != 0 {
						t.Errorf("unexpected signal diagnostics: %v", sites)
					}
				}
			}()
			tt.Frame()
			field, ok := tt.AccessNamed("Draft")
			if !ok {
				t.Fatal("missing text field")
			}
			tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + 10})
			tt.Frame()
			for i, text := range []string{"a", "b"} {
				revision.Set(i + 1)
				tt.Frame()
				tt.Type(text)
				tt.Frame()
			}
			value, err := native.formOperation(t.Context(), "readText", []json.RawMessage{id})
			if err != nil || string(value) != `"ab"` || !slices.Equal(events, []string{"focus", "change", "change"}) {
				t.Fatalf("after refresh: value=%s err=%v events=%v", value, err, events)
			}
			tt.Key(0, ui.KeyLeft)
			revision.Set(5)
			tt.Frame()
			tt.Type("X")
			tt.Frame()
			value, err = native.formOperation(t.Context(), "readText", []json.RawMessage{id})
			if err != nil || string(value) != `"aXb"` {
				t.Fatalf("refresh lost the insertion point: value=%s err=%v", value, err)
			}
			for _, n := range []int{3, 4} {
				revision.Set(n)
				tt.Frame()
				focused, err := native.formOperation(t.Context(), "isTextFocused", []json.RawMessage{id})
				if err != nil || string(focused) != "false" || !slices.Equal(events, []string{"focus", "change", "change", "change", "blur"}) {
					t.Fatalf("revision %d: focused=%s err=%v events=%v", n, focused, err, events)
				}
			}
		})
	}
}
