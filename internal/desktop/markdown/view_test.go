package markdown

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func TestStreamRetainsEarlierBlocksAndCodeCache(t *testing.T) {
	const start = "Stable paragraph.\n\n```go\nvar x = 1\n"
	src, done := ui.NewSignal(start), ui.NewSignal(false)
	var v *ViewElement
	builds := 0
	o := &Options{Reveal: &Reveal{Unit: AtOnce}, Block: func(_ *ui.Context, _ *parser.Document, i int) bool {
		if i == 1 {
			builds++
		}
		return false
	}}
	tt := ui.NewTester(func() { v = Stream(src, done, o) }, 500, 240)
	defer tt.Close()
	tt.Frame()
	first, doc, code := v.st.targets[1], v.st.doc, v.st.codes[len("Stable paragraph.\n\n")]
	if !first.Valid() || code == nil || len(code.lines) != 1 {
		t.Fatal("initial paragraph or code cache missing")
	}
	if b, ok := tt.AccessByRole(ui.RoleButton, "Copy code"); !ok || !b.Disabled {
		t.Fatalf("unclosed block exposed active copy: %+v", b)
	}
	src.Set(start + "var y = 2\n```\n")
	done.Set(true)
	tt.Frame()
	if !v.Revealed().Get() || builds != 1 || v.st.doc != doc || first != v.st.targets[1] || !first.Valid() || len(code.lines) != 2 {
		t.Fatalf("stream remounted stable content or dropped cache: builds=%d, lines=%q", builds, code.lines)
	}
	b, ok := tt.AccessByRole(ui.RoleButton, "Copy code")
	if !ok || b.Disabled {
		t.Fatalf("closed block missing active copy action: %+v", b)
	}
	tt.MoveTo(ui.Point{X: b.Bounds.X + 5, Y: b.Bounds.Y + 5})
	tt.Frame()
	if err := tt.Click("Copy code"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != "var x = 1\nvar y = 2\n" {
		t.Fatalf("copied %q", got)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Copied"); !ok {
		t.Fatal("missing copy confirmation")
	}
	tt.Advance(2100 * time.Millisecond)
	if _, ok := tt.AccessByRole(ui.RoleButton, "Copy code"); !ok {
		t.Fatal("confirmation did not reset")
	}
	src.Set("Replacement")
	tt.Frame()
	if len(v.st.codes) != 0 || len(v.st.elems) != 1 {
		t.Fatalf("stale code or selection entries: %v, %v", v.st.codes, v.st.elems)
	}
}

func TestStreamRetainsListItems(t *testing.T) {
	const start = "- [ ] stable **task**\n- growing"
	src := ui.NewSignal(start)
	var v *ViewElement
	var line int
	o := &Options{Reveal: &Reveal{Unit: AtOnce, Fade: -1}, OnTask: func(n int, _ bool) { line = n }}
	tt := ui.NewTester(func() { v = Stream(src, false, o) }, 480, 320)
	defer tt.Close()
	tt.Frame()
	first, paragraph := v.st.targets[2], v.st.targets[3]
	for _, tail := range []string{" wording", " wording\n- third", " wording\n- third\n  - nested"} {
		src.Set(start + tail)
		tt.Frame()
		if !first.Valid() || !paragraph.Valid() || first != v.st.targets[2] || paragraph != v.st.targets[3] || !tt.HasText("growing wording") {
			t.Fatalf("stable item replaced or stale tail after %q: %q", tail, tt.Texts())
		}
	}
	if !tt.HasText("nested") {
		t.Fatal("missing nested item")
	}
	if err := tt.Click("stable task"); err != nil || line != 1 {
		t.Fatalf("retained checkbox: line=%d err=%v", line, err)
	}
	src.Set("- [x] edited **task**\n- revised")
	tt.Frame()
	if first.Valid() || tt.HasText("nested") || !tt.HasText("revised") {
		t.Fatalf("replacement retained stale items: %q", tt.Texts())
	}
}

func TestStreamRetainsSelectionDuringReveal(t *testing.T) {
	for _, tc := range []struct {
		name, start, appendText, tail string
		block                         int
	}{
		{"paragraph", "Selected words", " with more text", "Selected words with more text", 1},
		{"next block", "Selected words", "\n\nNew paragraph", "New paragraph", 1},
		{"list", "- Selected words\n- growing", " with more text", "growing with more text", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, done := ui.NewSignal(tc.start), ui.NewSignal(false)
			var v *ViewElement
			o := &Options{Reveal: &Reveal{Unit: ByCharacter}, DefaultLists: true}
			// A reply's embed policy can change at completion even when the
			// paragraph still falls through to the default renderer.
			o.Block = func(_ *ui.Context, d *parser.Document, i int) bool {
				if d.Block(i).Kind == parser.Paragraph {
					done.Get()
				}
				return false
			}
			tt := ui.NewTester(func() { v = Stream(src, done, o) }, 480, 200)
			defer tt.Close()
			for i := 0; i < 50 && !v.Revealed().Get(); i++ {
				tt.Advance(20 * time.Millisecond)
			}
			if !v.Revealed().Get() {
				t.Fatal("initial text did not settle")
			}
			box := v.st.targets[tc.block].LayoutBounds()
			tt.Drag(ui.Point{X: box.X + 1, Y: box.Center().Y}, ui.Point{X: box.X + 48, Y: box.Center().Y})
			tt.Frame()
			selected := v.SelectedTexts()
			if len(selected) != 1 || selected[0].Start == selected[0].End {
				t.Fatalf("missing initial selection: %+v", selected)
			}
			want := selected[0]
			checkSelection := func() {
				t.Helper()
				got := v.SelectedTexts()
				if len(got) != 1 || got[0].Element != want.Element || got[0].Start != want.Start || got[0].End != want.End {
					t.Fatalf("selection changed: %+v, want %+v", got, want)
				}
			}
			src.Set(tc.start + tc.appendText)
			tt.Frame()
			faded := false
			for i := 0; i < 50; i++ {
				tt.Advance(20 * time.Millisecond)
				checkSelection()
				if fade := v.st.fade; fade != nil && fade(len(tc.start)) < 1 {
					faded = true
					if fade(len(tc.start)-1) != 1 {
						t.Fatal("new reveal replayed the old text")
					}
				}
				if v.Revealed().Get() {
					break
				}
			}
			if !faded || !v.Revealed().Get() || !tt.HasText(tc.tail) {
				t.Fatalf("appended text did not fade in and settle: %q", tt.Texts())
			}
			done.Set(true)
			tt.Frame()
			checkSelection()
		})
	}
}

func TestStreamListResolvesLateReference(t *testing.T) {
	const start = "1. [late][ref]\n2. keep **me**\n\n"
	src := ui.NewSignal(start)
	var v *ViewElement
	var opened string
	o := &Options{Reveal: &Reveal{Unit: AtOnce, Fade: -1}, OnLink: func(dest string) { opened = dest }}
	tt := ui.NewTester(func() { v = Stream(src, false, o) }, 480, 240)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("[late][ref]") {
		t.Fatalf("missing unresolved reference: %q", tt.Texts())
	}
	src.Set(start + "[ref]: https://example.org\n")
	tt.Frame()
	// The paragraph has the same text as the link, but fills the row.
	link, ok := tt.AccessByRole(ui.RoleLink, "late")
	if !ok || link.Bounds.W <= 0 {
		t.Fatalf("missing resolved link: %q", tt.Texts())
	}
	tt.ClickAt(link.Bounds.Center())
	if opened != "https://example.org" {
		t.Fatalf("late reference in %q opened %q", v.st.doc.Source(), opened)
	}
}

func TestNativeReactiveTheme(t *testing.T) {
	light, dark := ui.LightTheme(), ui.DarkTheme()
	light.FontSize, dark.FontSize = 14, 14
	dark.Font, dark.Radius = light.Font, light.Radius
	light.Accent, dark.Accent = style.Hex("#de2233"), style.Hex("#2233de")
	theme := ui.NewSignal(light)
	var v *ViewElement
	const src = "A paragraph\n\n```go\nvar n = 1\n```\n\n| cell |\n| --- |\n| content |"
	tt := testWindow(t, func(c *ui.Context) {
		ui.Effect(func() { c.SetTheme(theme.Get()) })
		v = View(src, &Options{Theme: &Theme{CodeBlockBackground: style.Palette.Accent}})
	}, 480, 360)
	tt.Frame()
	root, doc, first := v.Element, v.st.doc, v.st.targets[1]
	height := first.LayoutBounds().H
	card := v.st.targets[2].LayoutBounds()
	pixel := func() (uint8, uint8) {
		p := tt.Image().RGBAAt(int(card.X+card.W/2), int(card.Y+8))
		return p.R, p.B
	}
	if r, b := pixel(); r <= b {
		t.Fatalf("light code background: red=%d blue=%d", r, b)
	}
	theme.Set(dark)
	tt.Frame()
	if r, b := pixel(); b <= r || v.st.targets[1] != first {
		t.Fatalf("palette switch remounted text or failed to repaint: red=%d blue=%d", r, b)
	}
	large := *dark
	large.FontSize, large.Radius = 24, 12
	theme.Set(&large)
	tt.Frame()
	if v.st.th.FontSize != 24 || v.st.th.TableRadius != 14 || v.st.targets[1].LayoutBounds().H <= height {
		t.Fatalf("stale Markdown metrics after theme change: font=%v radius=%v height=%v", v.st.th.FontSize, v.st.th.TableRadius, v.st.targets[1].LayoutBounds().H)
	}
	if v.Element != root || !root.Valid() || v.st.doc != doc {
		t.Fatal("theme change replaced the view or parser")
	}
}

func TestNativeReplacedDocumentReleasesCaches(t *testing.T) {
	ready := make(chan struct{})
	t.Cleanup(func() { close(ready) })
	o := &Options{LoadImage: func(string) (ui.ImageSource, error) { <-ready; return nil, nil }, OnTask: func(int, bool) {}}
	src := ui.NewSignal("- [ ] task\n\n```go\nvar n = 1\n```\n\n| cell |\n| --- |\n| content |\n\n![photo](pending.png)")
	var v *ViewElement
	tt := testWindow(t, func(*ui.Context) { v = View(src, o) }, 480, 360)
	tt.Frame()
	st := v.st
	entry, ok := o.images.Load("pending.png")
	if !ok || len(st.tables) != 1 || len(st.codes) != 1 || len(st.tasks) == 0 || len(st.paras) == 0 {
		t.Fatal("missing initial caches")
	}
	e := entry.(*imageEntry)
	waiters := func() int {
		e.mu.Lock()
		defer e.mu.Unlock()
		return len(e.wait)
	}
	if waiters() != 1 {
		t.Fatal("image subscription not registered")
	}
	src.Set("")
	tt.Frame()
	if waiters() != 0 || len(st.tables)+len(st.codes)+len(st.targets)+len(st.elems)+len(st.rows.Peek()) != 0 {
		t.Fatal("detached document retained subscriptions or mounted block state")
	}
	if st.sb.p != nil || st.sb.cur != nil || len(st.sb.in) != 0 {
		t.Fatal("span builder still references a detached paragraph")
	}
	for _, p := range st.paras {
		if p.ok || p.p.pieces != nil {
			t.Fatal("detached paragraph retained its text")
		}
	}
	for _, task := range st.tasks {
		if task.ok || task.text != "" {
			t.Fatal("detached task retained its label")
		}
	}
}

func TestNativeCopyAcrossPills(t *testing.T) {
	const src = "Intro\n\nA [file](file:///tmp/app.go) and **bold**."
	o := &Options{Theme: &Theme{LinkBackground: hex("#123456"), LinkPaddingX: 4, LinkMarginX: 3}, LinkIcon: func(_ string, size float32) (InlineObject, bool) {
		return InlineObject{Width: size, Height: size}, true
	}}
	tt := ui.NewTester(func() { View(src, o) }, 480, 180)
	defer tt.Close()
	if err := tt.Click("Intro"); err != nil {
		t.Fatal(err)
	}
	tt.Command("selectAll")
	tt.Command("copy")
	if got := tt.Clipboard(); got != "Intro\n\nA file and bold." {
		t.Errorf("plain copy included layout objects: %q", got)
	}
	if md, err := tt.ClipboardData().Read(transfer.Markdown); err != nil || string(md) != src {
		t.Errorf("Markdown copy = %q, %v", md, err)
	}
	if html, err := tt.ClipboardData().Read(transfer.HTML); err != nil || !strings.Contains(string(html), "<strong>bold</strong>") {
		t.Errorf("HTML copy = %q, %v", html, err)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyC)
	if got := tt.Clipboard(); got != src {
		t.Fatalf("copy shortcut = %q", got)
	}
}

func TestNativeImageSubscribers(t *testing.T) {
	var loads atomic.Int32
	ready := make(chan struct{})
	svg := ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="10"><rect width="20" height="10"/></svg>`))
	o := &Options{
		LoadImage: func(string) (ui.ImageSource, error) {
			loads.Add(1)
			<-ready
			return svg, nil
		},
		ImageSize: func(string) (float32, float32) { return 80, 0 },
		ImagePlaceholder: func(_ *ui.Context, label string, count int) {
			if count != 2 {
				t.Errorf("image count=%d", count)
			}
			ui.Text("pending " + label)
		},
	}
	tt := ui.NewTester(func() { View("![one](a.svg) ![two](a.svg)", o) }, 500, 200)
	defer tt.Close()
	_, ok := tt.Find("pending one")
	close(ready)
	if !ok {
		t.Fatal("missing placeholder")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		tt.Frame()
		a, aok := tt.AccessByRole(ui.RoleImage, "one")
		b, bok := tt.AccessByRole(ui.RoleImage, "two")
		if aok && bok {
			if a.Bounds.W != 80 || a.Bounds.H != 40 || b.Bounds.W != 80 || loads.Load() != 1 {
				t.Fatalf("image bounds %v %v, loads=%d", a.Bounds, b.Bounds, loads.Load())
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("images never replaced placeholders")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestNativeRouterAndPendingAnchor(t *testing.T) {
	router := ui.NewRouter("/")
	src := ui.NewSignal("[next](/next) [blocked](file:///tmp/hidden)")
	var v *ViewElement
	tt := ui.NewTester(func() { v = View(src, &Options{Router: router}) }, 420, 160)
	defer tt.Close()
	if err := tt.Click("next"); err != nil || router.Path() != "/next" {
		t.Fatalf("path navigation: %v, path=%q", err, router.Path())
	}
	if err := tt.Click("blocked"); err != nil || router.Path() != "/next" || len(tt.OpenedURLs()) != 0 {
		t.Fatalf("unexpected navigation: %v, path=%q, opened=%v", err, router.Path(), tt.OpenedURLs())
	}
	if v.ScrollToAnchor("#target") {
		t.Fatal("found a heading that has not arrived")
	}
	src.Set(src.Peek() + "\n\n# Target")
	tt.Frame()
	if v.st.pendingAnchor != "" || v.st.scrollTo != -1 || !v.ScrollToAnchor("target") {
		t.Fatal("anchor was not resolved after the heading arrived")
	}
}

func TestNativeTimedRevealAndTask(t *testing.T) {
	text := ui.NewSignal("- [ ] first task\n\n**streaming** words")
	var line int
	var checked bool
	var v *ViewElement
	tt := ui.NewTester(func() { v = Stream(text, false, &Options{OnTask: func(n int, on bool) { line, checked = n, on }}) }, 480, 200)
	defer tt.Close()
	if v.Revealed().Get() {
		t.Fatal("stream unexpectedly complete")
	}
	for i := 0; i < 100 && !v.Revealed().Get(); i++ {
		tt.Advance(20 * time.Millisecond)
	}
	if !v.Revealed().Get() {
		t.Fatal("reveal did not finish")
	}
	if err := tt.Click("first task"); err != nil {
		t.Fatal(err)
	}
	if line != 1 || !checked {
		t.Fatalf("task line=%d checked=%t", line, checked)
	}
}

func TestMountedImageFollowsSourceGeometry(t *testing.T) {
	source := ui.NewSignal[ui.ImageSource](nil)
	options := &Options{
		MountImage: func(*ui.Context, string) (ui.Reader[ui.ImageSource], float32, float32) { return source, 0, 0 },
		ImageSize:  func(string) (float32, float32) { return 90, 0 },
	}
	tt := ui.NewTester(func() { View("![Chart](plot.svg)", options) }, 480, 360)
	defer tt.Close()
	tt.Frame()
	show := func(w, h string, want float32) {
		t.Helper()
		source.Set(ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="` + w + `" height="` + h + `"><rect width="8" height="8"/></svg>`)))
		tt.Frame()
		if got, ok := tt.AccessByRole(ui.RoleImage, "Chart"); !ok || got.Bounds.W != 90 || got.Bounds.H != want {
			t.Fatalf("image %sx%s has bounds %+v", w, h, got.Bounds)
		}
	}
	show("40", "20", 45)
	before := len(tt.Remakes())
	show("80", "40", 45)
	show("30", "40", 120)
	for _, rec := range tt.Remakes()[before:] {
		if rec.Remade() && strings.Contains(rec.At, "/markdown/image_view.go:") {
			t.Fatalf("replaced image on source change: %+v", rec)
		}
	}
	if reads := tt.Untracked(); len(reads) != 0 {
		t.Fatalf("untracked image reads: %v", reads)
	}
}
