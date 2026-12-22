package conversation

import (
	"image"
	"strings"
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestGeneratedPromptFoldsByVisibleLine(t *testing.T) {
	const three = "One\nTwo\nThree"
	long := strings.Repeat("透明背景的人物 concept art with clean details. ", 3)
	for _, test := range []struct {
		name, tool, text string
		fold             bool
	}{
		{"three", "generate_image", three, false},
		{"four", "generate_image", three + "\nFour", true},
		{"wrapped", "generate_image", long, true},
		{"other tool", "take_screenshot", long, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := New()
			call := Call{ID: "a", Name: test.tool, Label: "Inspect", Output: &Output{Text: test.text}}
			s.setOpen("", "tools-a", true)
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				ui.Column().Style(st.Size(st.Fill)).Children(func() { s.row(c, call) })
			}, 300, 700, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			frame := func() { tt.Frame(); tt.Frame() }
			frame()
			button, ok := foldButton(tt)
			if ok != test.fold || button.Expanded {
				t.Fatalf("unexpected prompt disclosure: %+v", button)
			}
			if !test.fold {
				return
			}
			collapsed, ok := tt.Find(test.text)
			if !ok || collapsed.H < 62 || collapsed.H > 64 {
				t.Fatalf("expected three 21 DIP lines, got %+v", collapsed)
			}
			copyLabel := i18n.In("en", "tool_copy")
			copyButton, ok := tt.AccessByRole(ui.RoleButton, copyLabel)
			if !ok {
				t.Fatal("missing copy")
			}
			tt.MoveTo(copyButton.Bounds.Center())
			tt.Frame()
			if err := tt.Click(copyLabel); err != nil {
				t.Fatal(err)
			}
			frame()
			if tt.Clipboard() != test.text {
				t.Fatal("copy lost the folded part of the prompt")
			}
			if err := tt.Click(button.Name); err != nil {
				t.Fatal(err)
			}
			frame()
			button, ok = foldButton(tt)
			if full, found := tt.Find(test.text); !found || full.H <= collapsed.H || !ok || !button.Expanded {
				t.Fatalf("expanded prompt: %+v, button: %+v", full, button)
			}
			if err := tt.Click(button.Name); err != nil {
				t.Fatal(err)
			}
			frame()
			if again, _ := tt.Find(test.text); again.H != collapsed.H {
				t.Fatalf("failed to collapse: %+v", again)
			}
			if test.text == long {
				tt.Resize(950, 700)
				frame()
				if _, ok := foldButton(tt); ok {
					t.Fatal("short prompt still has an expand button")
				}
				tt.Resize(300, 700)
				frame()
				if _, ok := foldButton(tt); !ok {
					t.Fatal("narrow prompt lost the expand button")
				}
			}
		})
	}
}

func TestGeneratedPromptFoldsIndependentlyAfterLoad(t *testing.T) {
	s := New()
	picture := Image{ID: "preview", Name: "result.png", Reference: "a/0", Width: 80, Height: 60,
		Source: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 80, 60)))}
	const first = "sky\nwater\ntrees\nhills"
	const second = "a\nb\nc\nd"
	var deliver func(*Output)
	loads := 0
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(st.Size(st.Fill)).Children(func() {
			s.row(c, Call{ID: "a", Name: "generate_image", Label: "First", EarlyPreview: true,
				Output: &Output{Images: []Image{picture}}, Load: func(apply func(*Output)) func() {
					loads++
					deliver = apply
					return nil
				}})
			s.row(c, Call{ID: "b", Name: "generate_image", Label: "Second", Output: &Output{Text: second}})
		})
	}, 600, 600, "zh-CN")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
	}
	tt.Frame()
	click("First")
	if deliver == nil {
		t.Fatal("prompt was not requested")
	}
	deliver(&Output{Text: first})
	tt.Frame()
	tt.Frame()
	click("Second")
	expand := i18n.In("zh-CN", "message_expand")
	if rows := rowButtons(tt, expand); len(rows) != 2 {
		t.Fatalf("got %d prompt controls, want two", len(rows))
	}
	click(expand)
	a, firstShown := tt.Find(first)
	b, secondShown := tt.Find(second)
	if !firstShown || !secondShown || a.H <= b.H || loads != 1 {
		t.Fatalf("prompt expansion spread to another call or repeated loading: %v %v, loads=%d", a, b, loads)
	}
	click(i18n.In("zh-CN", "message_collapse"))
	if a, _ := tt.Find(first); a.H != b.H || loads != 1 {
		t.Fatalf("prompt did not fold in place: %v, loads=%d", a, loads)
	}
	click(picture.Name)
	if viewer := s.viewOf(s.renderSession); !viewer.Open || len(viewer.Images) != 1 || viewer.Images[0].Reference != picture.Reference {
		t.Fatal("folding the prompt lost the preview")
	}
}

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
