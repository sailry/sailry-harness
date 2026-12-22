package markdown

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func TestStreamRetainsCompositeRowsDuringReveal(t *testing.T) {
	for _, tc := range []struct {
		name, prefix, tail string
	}{
		{"table", "| Title | Value |\n| --- | ---: |\n" + strings.Repeat("| fixed | row |\n", 24) + "| last | growing", " longer |\n| added | more |\n"},
		{"quote", strings.Repeat("> paragraph\n>\n", 16) + strings.Repeat("> - fixed\n", 20) + "> - growing", " longer\n> - added\n"},
		{"nested quote", "> [!NOTE]\n>\n" + strings.Repeat("> > fixed\n> >\n", 32) + "> > growing", " longer\n> >\n> > added\n"},
		{"ordered list", "999975. fixed\n" + strings.Repeat("1. row\n", 23) + "1. growing", " longer\n1. added\n"},
		{"block fallback", "- fixed\n" + strings.Repeat("- row\n", 23) + "- growing", " longer\n\n- added\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefix := tc.prefix
			src, done := ui.NewSignal(prefix), ui.NewSignal(false)
			var v *ViewElement
			o := &Options{Reveal: &Reveal{Unit: ByCharacter}, RevealedPrefix: &prefix, DefaultLists: tc.name != "block fallback"}
			o.Block = func(_ *ui.Context, _ *parser.Document, _ int) bool { return false }
			tt := ui.NewTester(func() { v = Stream(src, done, o) }, 540, 240)
			defer tt.Close()
			tt.Frame()
			container := v.st.targets[1]
			stable := make(map[int]uint64)
			for _, el := range v.st.elems {
				if el.block < v.st.doc.Len()-4 {
					stable[el.block] = el.id
				}
			}
			if len(stable) < 20 || !container.Valid() {
				t.Fatalf("missing initial content: %d text elements", len(stable))
			}
			check := func() {
				t.Helper()
				if !container.Valid() || container != v.st.targets[1] {
					t.Fatal("tail update replaced the whole container")
				}
				matched := 0
				for _, el := range v.st.elems {
					if id, ok := stable[el.block]; ok && id == el.id {
						matched++
					}
				}
				if matched != len(stable) {
					t.Fatalf("only %d of %d stable text elements survived", matched, len(stable))
				}
			}
			before := len(tt.Remakes())
			src.Set(tc.prefix + tc.tail)
			tt.Frame()
			for range 50 {
				tt.Advance(20 * time.Millisecond)
				check()
				if v.Revealed().Get() {
					break
				}
			}
			if !v.Revealed().Get() || !tt.HasText("growing longer") || !tt.HasText("added") {
				t.Fatalf("missing appended content: %q", tt.Texts())
			}
			done.Set(true)
			tt.Frame()
			check()
			for _, remake := range tt.Remakes()[before:] {
				if remake.Remade() && remake.Made >= len(stable) {
					t.Fatalf("tail update rebuilt a container: %+v", remake)
				}
			}
		})
	}
}

func TestStreamTableInvalidation(t *testing.T) {
	const start = "| Name | Value |\n| --- | --- |\n| [late][ref] | value |\n| kept | |\n\n"
	src, custom := ui.NewSignal(start), ui.NewSignal(false)
	var v *ViewElement
	var opened string
	o := &Options{Reveal: &Reveal{Unit: AtOnce, Fade: -1}, OnLink: func(dest string) { opened = dest }}
	o.Block = func(_ *ui.Context, d *parser.Document, i int) bool {
		if d.Block(i).Kind == parser.Table && custom.Get() {
			ui.Text("Custom table")
			return true
		}
		return false
	}
	tt := ui.NewTester(func() { v = Stream(src, false, o) }, 500, 240)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("[late][ref]") {
		t.Fatalf("missing initial reference: %q", tt.Texts())
	}
	src.Set(start + "[ref]: https://example.org\n")
	tt.Frame()
	link, ok := tt.AccessByRole(ui.RoleLink, "late")
	if !ok {
		t.Fatalf("missing late reference: %q", tt.Texts())
	}
	tt.ClickAt(link.Bounds.Center())
	if opened != "https://example.org" {
		t.Fatalf("link target = %q", opened)
	}
	custom.Set(true)
	tt.Frame()
	if !tt.HasText("Custom table") || tt.HasText("kept") {
		t.Fatalf("stale default table: %q", tt.Texts())
	}
	custom.Set(false)
	tt.Frame()
	if tt.HasText("Custom table") || !tt.HasText("kept") {
		t.Fatalf("stale override: %q", tt.Texts())
	}
	old := v.st.targets[1]
	src.Set("| Replacement |\n| --- |\n| fresh |\n")
	tt.Frame()
	if old.Valid() || tt.HasText("kept") || !tt.HasText("fresh") || v.st.tables[0] == nil || len(v.st.tables[0].widths) != 1 {
		t.Fatalf("replacement retained previous rows or widths: %q", tt.Texts())
	}
}

func TestCodeCopySurvivesRevealFrames(t *testing.T) {
	src := ui.NewSignal("")
	var v *ViewElement
	tt := ui.NewTester(func() {
		v = Stream(src, false, &Options{Reveal: &Reveal{Unit: ByCharacter, CatchUp: time.Millisecond, Fade: time.Second}})
	}, 540, 240)
	defer tt.Close()
	tt.Frame()
	src.Set("```go\nvar answer = 42\n```\n")
	tt.Frame()
	for range 5 {
		if v.st.doc.Source() == src.Peek() {
			break
		}
		tt.Advance(20 * time.Millisecond)
	}
	click, ok := tt.AccessByRole(ui.RoleButton, "Copy code")
	if !ok || click.Disabled || !v.st.reveal.fading() {
		t.Fatalf("expected a closed code block during fade: %v", tt.Texts())
	}
	target := v.st.targets[1]
	point := click.Bounds.Center()
	tt.MoveTo(point)
	tt.Frame()
	tt.Press(point, 0)
	tt.Frame()
	for range 4 {
		tt.Advance(20 * time.Millisecond)
	}
	if !target.Valid() || target != v.st.targets[1] {
		t.Error("opacity-only frames replaced the code block")
	}
	tt.Release(point)
	tt.Frame()
	if got := tt.Clipboard(); got != "var answer = 42\n" {
		t.Fatalf("fade interrupted copy: %q", got)
	}
	tt.Advance(time.Second)
	if _, ok := tt.AccessByRole(ui.RoleButton, "Copied"); !ok || !v.Revealed().Get() {
		t.Fatal("fade completion lost the copy confirmation")
	}
}

func TestQuoteFadesWithoutReplacingContents(t *testing.T) {
	src := ui.NewSignal("")
	var v *ViewElement
	tt := ui.NewTester(func() {
		v = Stream(src, false, &Options{Reveal: &Reveal{Unit: ByCharacter, CatchUp: time.Millisecond, Fade: time.Second}})
	}, 540, 300)
	defer tt.Close()
	tt.Frame()
	src.Set("> [!NOTE]\n>\n> First\n>\n" + strings.Repeat("> Next\n>\n", 60))
	tt.Frame()
	tt.Advance(20 * time.Millisecond)
	if !tt.HasText("Note") || !tt.HasText("First") || !v.st.reveal.fading() {
		t.Fatalf("expected a fading alert: %v", tt.Texts())
	}
	box := v.st.targets[1]
	first, ok := tt.AccessNamed("First")
	if !ok {
		t.Fatal("missing alert text")
	}
	before := len(tt.Remakes())
	for range 5 {
		tt.Advance(20 * time.Millisecond)
		text, found := tt.AccessNamed("First")
		if !box.Valid() || box != v.st.targets[1] || !found || text.Bounds != first.Bounds {
			t.Fatal("opacity-only frame replaced or moved the alert")
		}
	}
	for _, r := range tt.Remakes()[before:] {
		if r.Remade() && r.Made >= 60 {
			t.Fatalf("a reveal frame rebuilt the quote: %+v", r)
		}
	}
	tt.Advance(time.Second)
	if !v.Revealed().Get() || !box.Valid() {
		t.Fatal("alert did not finish fading in place")
	}
	src.Set("> Replacement\n")
	tt.Frame()
	if !tt.HasText("Replacement") || tt.HasText("Note") || tt.HasText("First") || box.Valid() {
		t.Fatalf("edited quote retained its alert or previous text: %v", tt.Texts())
	}
}

func TestParagraphFadesWithoutRerunningBlockHooks(t *testing.T) {
	src := ui.NewSignal("")
	var builds int
	var v *ViewElement
	o := &Options{Reveal: &Reveal{Unit: ByCharacter, CatchUp: time.Millisecond, Fade: time.Second}}
	o.Block = func(_ *ui.Context, _ *parser.Document, _ int) bool {
		builds++
		return false
	}
	tt := ui.NewTester(func() { v = Stream(src, false, o) }, 540, 300)
	defer tt.Close()
	tt.Frame()
	src.Set("# Heading\n\n- One\n- Two\n\n> First\n>\n> [Link](https://example.org)\n>\n> Last")
	tt.Frame()
	tt.Advance(20 * time.Millisecond)
	src.Set(src.Peek() + " words")
	tt.Frame()
	tt.Advance(20 * time.Millisecond)
	if !tt.HasText("Last words") || !v.st.reveal.fading() || builds == 0 {
		t.Fatalf("missing fading paragraphs: %v", tt.Texts())
	}
	marks := v.st.reveal.marks
	if len(marks) != 2 {
		t.Fatalf("expected overlapping reveals, got %d marks", len(marks))
	}
	tail := v.st.paras[v.st.doc.Len()-1].p.pieces[0].spans
	first, last := tail[0].opacity, tail[len(tail)-1].opacity
	if first != marks[0].opacity || last != marks[1].opacity || first == last {
		t.Fatal("the appended words did not bind their own opacity")
	}
	before, initial := builds, last.Peek()
	for range 5 {
		tt.Advance(20 * time.Millisecond)
	}
	if last.Peek() <= initial {
		t.Fatal("the appended words did not fade in")
	}
	tt.Advance(time.Second)
	if first.Peek() != 1 || last.Peek() != 1 {
		t.Fatal("a completed paragraph retained faded text")
	}
	if builds != before || !v.Revealed().Get() {
		t.Fatalf("opacity-only frames invoked %d block hooks", builds-before)
	}
}

func TestQuoteOverrideTracksSourceAndRestoresChildren(t *testing.T) {
	src := ui.NewSignal("> | Item |\n> | --- |\n> | first |\n")
	custom := ui.NewSignal(false)
	o := &Options{Reveal: &Reveal{Unit: AtOnce}}
	o.Block = func(_ *ui.Context, d *parser.Document, i int) bool {
		if d.Block(i).Kind != parser.Quote || !custom.Get() {
			return false
		}
		ui.Text("Override: " + strings.TrimSpace(d.Source()))
		return true
	}
	tt := ui.NewTester(func() { Stream(src, false, o) }, 540, 300)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("first") {
		t.Fatalf("missing quoted table: %v", tt.Texts())
	}
	custom.Set(true)
	tt.Frame()
	src.Set(src.Peek() + "> | second |\n")
	tt.Frame()
	if !tt.HasText("Override: "+strings.TrimSpace(src.Peek())) || tt.HasExactText("first") {
		t.Fatalf("stale quote override: %v", tt.Texts())
	}
	custom.Set(false)
	tt.Frame()
	if !tt.HasExactText("first") || !tt.HasExactText("second") || tt.HasText("Override:") {
		t.Fatalf("stale quoted table: %v", tt.Texts())
	}
}

func TestStreamEditDuringFadeRestartsAppendOffsets(t *testing.T) {
	const initial = "First paragraph"
	src, done := ui.NewSignal(initial), ui.NewSignal(false)
	var v *ViewElement
	tt := ui.NewTester(func() {
		v = Stream(src, done, &Options{Reveal: &Reveal{Unit: ByCharacter, CatchUp: time.Millisecond, Fade: time.Second}})
	}, 540, 240)
	defer tt.Close()
	tt.Frame()
	src.Set(initial + " still growing")
	tt.Frame()
	tt.Advance(20 * time.Millisecond)
	if len(v.st.reveal.marks) < 2 || v.st.doc.Source() != src.Peek() {
		t.Fatal("the original text should have two overlapping fades")
	}

	// An edit is visible immediately, even if the old text was still fading.
	const shortened = "First"
	src.Set(shortened)
	tt.Frame()
	if !v.Revealed().Get() || !tt.HasExactText(shortened) || v.st.fade != nil {
		t.Errorf("the edit inherited old fade marks: %v", v.st.reveal.marks)
	}
	target := v.st.targets[1]
	src.Set(shortened + " again")
	tt.Frame()
	tt.Advance(20 * time.Millisecond)
	if !tt.HasExactText(src.Peek()) || !target.Valid() || v.st.fade == nil || v.st.fade(0) != 1 || v.st.fade(len(shortened)) >= 1 {
		t.Fatalf("only the appended text should fade: %v, marks=%v", tt.Texts(), v.st.reveal.marks)
	}
	done.Set(true)
	tt.Frame()
	if v.Revealed().Get() {
		t.Fatal("finishing the stream skipped the appended text's fade")
	}
	tt.Advance(time.Second)
	if !v.Revealed().Get() || !target.Valid() || v.st.fade != nil {
		t.Fatal("the edited stream did not settle in place")
	}
}
