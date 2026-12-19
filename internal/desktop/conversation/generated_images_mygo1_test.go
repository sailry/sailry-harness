//go:build mygo1

package conversation

import (
	"image"
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestGeneratedImagePreviewRow(t *testing.T) {
	pictures := []Image{
		{ID: "a", Name: "first.png", Reference: "call/0", Width: 80, Height: 40, Source: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 80, 40)))},
		{ID: "b", Name: "next.png", Reference: "call/1", Source: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 90, 60)))},
	}
	for _, test := range []struct {
		name, tool string
		width      int
		count      int
	}{
		{"generated", "generate_image", 700, 2},
		{"narrow", "generate_image", 260, 2},
		{"single", "generate_image", 700, 1},
		{"screenshot", "take_screenshot", 700, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			call := Call{ID: "call", Name: test.tool, Label: "Inspect execution", EarlyPreview: test.tool == "generate_image",
				Output: &Output{Images: pictures[:test.count]}}
			state := New()
			tester := ui.NewTester(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.Light)
				ui.Column().Style(st.Size(st.Fill)).Children(func() { state.row(c, call) })
			}, float32(test.width), 600)
			tester.SetLocale("en")
			tester.Frame()
			if err := tester.Click(call.Label); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			tester.Frame()
			bounds := func(i int) ui.Rect {
				t.Helper()
				item, ok := tester.AccessByRole(ui.RoleButton, pictures[i].Name)
				if !ok {
					t.Fatalf("missing image button %d", i)
				}
				return item.Bounds
			}
			a := bounds(0)
			if test.count == 1 {
				if a.W != 80 || a.H != 40 {
					t.Fatalf("single image resized: %+v", a)
				}
				return
			}
			b := bounds(1)
			if test.tool != "generate_image" {
				if a.W != 160 || a.H != 160 || b.W != 160 || b.H != 160 {
					t.Fatalf("ordinary thumbnails resized: %+v %+v", a, b)
				}
				return
			}
			// Accessibility bounds clip the last button at the viewport edge.
			closeTo := func(x, y float32) bool { return max(x-y, y-x) <= 1 }
			if !closeTo(a.Y, b.Y) || b.X < a.X+a.W || a.W <= 0 || !closeTo(b.W, min(a.W, float32(test.width)-b.X)) ||
				!closeTo(a.H, a.W/2) || !closeTo(b.H, a.W/1.5) {
				t.Fatalf("expected one proportional image row: %+v %+v", a, b)
			}
			if err := tester.Click(pictures[1].Name); err != nil {
				t.Fatal(err)
			}
			viewer := state.viewOf(state.renderSession)
			if !viewer.Open || viewer.Index != 1 || len(viewer.Images) != 2 || viewer.Images[0].Reference != pictures[0].Reference || viewer.Images[1].Reference != pictures[1].Reference {
				t.Fatalf("wrong gallery after opening second image: %+v", viewer)
			}
		})
	}
}

func TestGeneratedImagePreviewInToolBeforeAnswer(t *testing.T) {
	for _, test := range []struct {
		name, tool string
		answer     bool
		want       int
	}{
		{"completed generation", "generate_image", true, 1},
		{"generation still processing", "generate_image", false, 1},
		{"screenshot details", "take_screenshot", true, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			picture := Image{ID: "picture", Name: "result.png", Reference: "call/0", Width: 80, Height: 60,
				Source: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 80, 60)))}
			call := Call{ID: "call", Name: test.tool, EarlyPreview: !test.answer, Label: "Inspect execution", Output: &Output{
				Text: "Execution parameters and status", Images: []Image{picture},
			}}
			state := New()
			tester := ui.NewTester(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.Light)
				ui.Column().Style(st.Size(st.Fill)).Children(func() {
					state.row(c, call)
					if test.answer {
						state.thumbnails(c, "answer-images", []Image{picture}, false)
					}
				})
			}, 900, 700)
			tester.SetLocale("en")
			tester.Frame()
			if err := tester.Click(call.Label); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			tester.Frame()
			if !tester.HasText(call.Output.Text) {
				t.Fatal("execution details disappeared with the generated preview")
			}
			count := 0
			for _, item := range tester.AccessAll() {
				if item.Role == ui.RoleButton && item.Name == picture.Name {
					count++
				}
			}
			if count != test.want {
				t.Fatalf("visible pictures = %d, want %d", count, test.want)
			}
			if len(call.Output.Images) != 1 || call.Output.Images[0].Reference != picture.Reference || call.Output.Images[0].Source != picture.Source {
				t.Fatal("hiding the execution preview changed its canonical view references")
			}
		})
	}
}
