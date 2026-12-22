package markdown

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestStreamRetainsTableCellSelection(t *testing.T) {
	const start = "| Name | Value |\n| --- | --- |\n| Earlier words | stable |\n| Neighbor words | Growing words"
	for _, label := range []string{"Earlier words", "Neighbor words", "Growing words"} {
		t.Run(label, func(t *testing.T) {
			src, done := ui.NewSignal(start), ui.NewSignal(false)
			prefix := start
			o := &Options{Reveal: &Reveal{Unit: ByCharacter}, RevealedPrefix: &prefix}
			var v *ViewElement
			tt := ui.NewTester(func() { v = Stream(src, done, o) }, 580, 320)
			defer tt.Close()
			tt.Frame()
			cell, ok := tt.AccessByRole(ui.RoleText, label)
			if !ok {
				t.Fatal(tt.Texts())
			}
			box := cell.Bounds
			tt.Drag(ui.Point{X: box.X + 1, Y: box.Center().Y}, ui.Point{X: box.X + 45, Y: box.Center().Y})
			tt.Frame()
			selected := v.SelectedTexts()
			if len(selected) != 1 || selected[0].Start == selected[0].End || selected[0].Text != label {
				t.Fatalf("initial selection: %+v", selected)
			}
			want := selected[0]
			text, markdown := v.st.copyText(selected), v.st.copyMarkdown(selected)
			check := func() {
				t.Helper()
				got := v.SelectedTexts()
				if len(got) != 1 || got[0].Element != want.Element || got[0].Start != want.Start || got[0].End != want.End {
					t.Fatalf("selection changed at %q: %+v, want %+v", v.st.doc.Source(), got, want)
				}
				if v.st.copyText(got) != text || v.st.copyMarkdown(got) != markdown {
					t.Fatalf("copy changed: text=%q markdown=%q", v.st.copyText(got), v.st.copyMarkdown(got))
				}
			}
			src.Set(start + " continue |\n| Added | tail |\n")
			tt.Frame()
			check()
			for range 50 {
				tt.Advance(20 * time.Millisecond)
				check()
				if v.Revealed().Get() {
					break
				}
			}
			if !v.Revealed().Get() || !tt.HasText("Growing words continue") || !tt.HasText("Added") {
				t.Fatalf("missing tail: %v", tt.Texts())
			}
			done.Set(true)
			tt.Frame()
			check()
			if len(tt.OwnedWrites())+len(tt.Untracked())+len(tt.DisposedMemos()) != 0 {
				t.Fatalf("unexpected diagnostics: owned=%v untracked=%v disposed=%v", tt.OwnedWrites(), tt.Untracked(), tt.DisposedMemos())
			}
		})
	}
}

func TestStreamTableRetainsLinkWhenNeighborChanges(t *testing.T) {
	const start = "| Name | Value |\n| --- | --- |\n| [Kept](https://example.org) |"
	src := ui.NewSignal(start)
	var opened string
	o := &Options{Reveal: &Reveal{Unit: AtOnce, Fade: -1}, OnLink: func(dest string) { opened = dest }}
	tt := ui.NewTester(func() { Stream(src, false, o) }, 600, 250)
	defer tt.Close()
	tt.Frame()
	link, ok := tt.AccessByRole(ui.RoleLink, "Kept")
	if !ok {
		t.Fatalf("missing link: %v", tt.Texts())
	}
	at := link.Bounds.Center()
	tt.Press(at, 0)
	tt.Frame()
	for _, tail := range []string{" plain", " plain text", " plain text |\n| next | row |\n"} {
		src.Set(start + tail)
		tt.Frame()
	}
	if !tt.HasText("plain text") || !tt.HasText("next") {
		t.Fatalf("missing content: %v", tt.Texts())
	}
	tt.Release(at)
	tt.Frame()
	if opened != "https://example.org" {
		t.Fatalf("link target: %q", opened)
	}
}
