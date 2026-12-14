package markdown

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func TestLinkStrongAndCodePillsWithMargins(t *testing.T) {
	linkBg := ui.Hex("#60a5fa").Alpha(0.12)
	strongBg := ui.Hex("#60a5fa").Alpha(0.11)
	codeBg := ui.Hex("#262626")
	th := Theme{
		FontSize:         14,
		Link:             ui.Hex("#60a5fa"),
		LinkBackground:   linkBg,
		LinkRadius:       6,
		LinkPaddingX:     5,
		LinkPaddingY:     1,
		LinkMarginX:      4,
		Strong:           ui.Hex("#60a5fa"),
		StrongWeight:     400,
		StrongBackground: strongBg,
		StrongRadius:     5,
		StrongPaddingX:   4,
		StrongPaddingY:   0.5,
		StrongMarginX:    3,
		Code:             ui.Hex("#e5e5e5"),
		CodeBackground:   codeBg,
		CodeSize:         0.9,
		CodePaddingX:     4,
		CodePaddingY:     0.5,
		CodeMarginX:      3,
	}

	src := "已安排[开发小队](sample-contact://team:1)对`aula`做**只读复核**，详见[文档](https://example.com)。"
	doc := parser.Parse(src)
	paraBlock := -1
	for i := 1; i < doc.Block(0).Next; i++ {
		if doc.Block(i).Kind == parser.Paragraph {
			paraBlock = i
			break
		}
	}
	if paraBlock < 0 {
		t.Fatal("paragraph block not found")
	}
	var p para
	sb := spanBuilder{
		d:     doc,
		th:    &th,
		block: paraBlock,
		linkIcon: func(dest string, size float32) (InlineObject, bool) {
			return InlineObject{Width: size + 4, Height: size * 0.85, Depth: size * 0.15}, true
		},
	}
	sb.build(&p, spanStyle{})

	var foundLinkText, foundIconObj, foundTailPad, foundStrong, foundCode bool
	var spacerCount int
	for _, pc := range p.pieces {
		for _, sp := range pc.spans {
			if pc.link == -1 && sp.Text == "\uFFFC" && (sp.ObjectWidth == th.LinkMarginX || sp.ObjectWidth == th.StrongMarginX || sp.ObjectWidth == th.CodeMarginX) {
				spacerCount++
			}
			if pc.iconPill && sp.Text == "\uFFFC" {
				if sp.ObjectWidth == th.LinkPaddingX+18 {
					foundIconObj = true
				}
				if sp.ObjectWidth == th.LinkPaddingX {
					foundTailPad = true
				}
			}
			switch sp.Text {
			case "开发小队":
				foundLinkText = true
				if !pc.iconPill || sp.PaddingStart != 0 || sp.Background != (ui.Color{}) {
					t.Fatalf("icon pill link span = %+v (iconPill=%v), want paragraph-drawn pill with full icon hit width", sp, pc.iconPill)
				}
			case "只读复核":
				foundStrong = true
				if sp.Background != strongBg || sp.PaddingX != 4 || sp.Weight != 400 || sp.Radius != 5 {
					t.Fatalf("strong span = %+v, want non-bold pill highlight", sp)
				}
			case "aula":
				foundCode = true
				if sp.Background != codeBg || sp.PaddingX != 4 {
					t.Fatalf("code span = %+v, want padded code chip", sp)
				}
			}
		}
	}
	if !foundLinkText || !foundIconObj || !foundTailPad || !foundStrong || !foundCode {
		t.Fatalf("missing expected spans: link=%v iconObj=%v tailPad=%v strong=%v code=%v", foundLinkText, foundIconObj, foundTailPad, foundStrong, foundCode)
	}
	// Outer spacers around 开发小队 (both sides), aula (both sides), 只读复核 (left only, comma right), 文档 (left only, period right).
	if spacerCount < 5 {
		t.Fatalf("spacerCount = %d, want >= 5 breathing spacers", spacerCount)
	}
}

func TestFadingPillDoesNotSplitPaddingAcrossFadeMarks(t *testing.T) {
	th := &Theme{
		FontSize:         14,
		Text:             ui.Hex("#e4e4e7"),
		Strong:           ui.Hex("#60a5fa"),
		StrongWeight:     400,
		StrongBackground: ui.Hex("#60a5fa").Alpha(0.14),
		StrongRadius:     5,
		StrongPaddingX:   4,
		StrongPaddingY:   0.5,
		Code:             ui.Hex("#e4e4e7"),
		CodeBackground:   ui.Hex("#27272a"),
		CodeSize:         0.9,
		CodePaddingX:     5,
		CodePaddingY:     0.5,
	}

	src := "**技能与工具发现**：`load_skill`"
	doc := parser.Parse(src)
	var p para
	sb := spanBuilder{
		d:     doc,
		th:    th,
		block: 1,
		// Simulate distinct fade opacities at every byte offset (mid-stream reveal).
		fade: func(offset int) float32 {
			return 0.2 + 0.02*float32(offset%20)
		},
	}
	sb.build(&p, spanStyle{})

	strongSpans, codeSpans := 0, 0
	for _, pc := range p.pieces {
		for _, sp := range pc.spans {
			if sp.PaddingX == th.StrongPaddingX && sp.Text == "技能与工具发现" {
				strongSpans++
			}
			if sp.PaddingX == th.CodePaddingX && sp.Text == "load_skill" {
				codeSpans++
			}
		}
	}
	if strongSpans != 1 || codeSpans != 1 {
		t.Fatalf("fading pills split into multiple padded spans (causes streaming width jitter): strong=%d code=%d pieces=%+v", strongSpans, codeSpans, p.pieces)
	}
}

func TestLinkHoverIncludesLeadingIcon(t *testing.T) {
	linkBg := ui.Hex("#60a5fa").Alpha(0.12)
	linkHoverBg := ui.Hex("#60a5fa").Alpha(0.24)
	var iconRect ui.Rect
	o := &Options{
		Theme: &Theme{
			FontSize:            14,
			Link:                ui.Hex("#60a5fa"),
			LinkHover:           ui.Hex("#bfdbfe"),
			LinkBackground:      linkBg,
			LinkHoverBackground: linkHoverBg,
			LinkRadius:          6,
			LinkPaddingX:        5,
			LinkPaddingY:        1,
			LinkMarginX:         4,
		},
		LinkIcon: func(dest string, size float32) (InlineObject, bool) {
			return InlineObject{
				Width:  size + 4,
				Height: size * 0.85,
				Depth:  size * 0.15,
				Draw: func(_ *ui.Painter, r ui.Rect) {
					iconRect = r
				},
			}, true
		},
		OnLink: func(string) {},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, "查看[#T-17](sample-work://17)结果", o)
	}, 400, 120)
	tt.Frame()
	tt.Frame()

	link, ok := tt.AccessByRole(ui.RoleLink, "#T-17")
	if !ok {
		t.Fatal("link #T-17 not found")
	}
	t.Logf("iconRect=%+v linkBounds=%+v", iconRect, link.Bounds)
	if iconRect.X < link.Bounds.X || iconRect.X+14 > link.Bounds.X+link.Bounds.W {
		t.Fatalf("icon rect %+v is outside link bounds %+v", iconRect, link.Bounds)
	}
	clicked := 0
	o.OnLink = func(string) { clicked++ }
	// Sample a pill background pixel inside the icon region before hovering.
	px, py := int(iconRect.X+2), int(iconRect.Y+iconRect.H/2)
	normalPx := tt.Image().RGBAAt(px, py)
	// Hovering directly over the leading icon must activate link hover state
	// and brighten the pill background behind the icon.
	tt.Move(iconRect.X+7, iconRect.Y+7)
	tt.Frame()
	tt.Frame()
	hoverPx := tt.Image().RGBAAt(px, py)
	t.Logf("pill pixel behind icon: normal=%+v hover=%+v", normalPx, hoverPx)
	if hoverPx == normalPx {
		t.Fatalf("hovering leading icon did not brighten pill background (normal=%+v hover=%+v)", normalPx, hoverPx)
	}
	// Clicking text and clicking the leading icon must both trigger OnLink.
	tt.ClickAt(link.Bounds.X+link.Bounds.W-10, link.Bounds.Y+10)
	tt.Frame()
	tt.ClickAt(iconRect.X+7, iconRect.Y+7)
	tt.Frame()
	if clicked != 2 {
		t.Fatalf("clicking text and leading icon triggered OnLink %d times, want 2", clicked)
	}
}

type identityEffect struct{}

func (identityEffect) EffectMargin() ui.Point { return ui.Point{} }
func (identityEffect) PaintEffect(p *ui.Painter, box ui.Rect, content *ui.Bitmap, _ ui.Point) {
	p.Image(content, box, 0)
}

func TestLinkIconPillOffsetInsideEffectLayer(t *testing.T) {
	linkBg := ui.Hex("#60a5fa").Alpha(0.20)
	linkHoverBg := ui.Hex("#60a5fa").Alpha(0.45)
	var iconRect ui.Rect
	clicked := 0
	o := &Options{
		Theme: &Theme{
			FontSize:            14,
			Link:                ui.Hex("#60a5fa"),
			LinkHover:           ui.Hex("#bfdbfe"),
			LinkBackground:      linkBg,
			LinkHoverBackground: linkHoverBg,
			LinkRadius:          6,
			LinkPaddingX:        5,
			LinkPaddingY:        1,
			LinkMarginX:         4,
		},
		LinkIcon: func(dest string, size float32) (InlineObject, bool) {
			return InlineObject{
				Width:  size + 4,
				Height: size * 0.85,
				Depth:  size * 0.15,
				Draw: func(_ *ui.Painter, r ui.Rect) {
					iconRect = r
				},
			}, true
		},
		OnLink: func(string) { clicked++ },
	}
	var listState ui.ListState
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Fill().Children(func() {
			ui.Box(c).Width(200).FillHeight()
			ui.Column(c).Grow(1).FillHeight().Children(func() {
				ui.Box(c).FillWidth().Height(80)
				ui.List(c, &listState, 1, func(_ int) {
					View(c.Key("item"), "查看[#T-17](sample-work://17)结果", o)
				}).Fill().Effect(identityEffect{}).Cache()
			})
		})
	}, 600, 300)
	tt.Frame()
	tt.Frame()

	link, ok := tt.AccessByRole(ui.RoleLink, "#T-17")
	if !ok {
		t.Fatal("link #T-17 not found")
	}
	// Note: iconRect inside an Effect layer is reported in layer-local space,
	// whereas link.Bounds is in window space. Check the window pixel directly
	// behind the icon inside link.Bounds!
	iconWindowX := link.Bounds.X + 7
	iconWindowY := link.Bounds.Y + link.Bounds.H/2
	bgPx := tt.Image().RGBAAt(int(iconWindowX), int(iconWindowY))
	shiftedPx := tt.Image().RGBAAt(int(iconWindowX+200), int(iconWindowY+80))
	t.Logf("layerIconRect=%+v linkBounds=%+v bgPx=%+v shiftedPx=%+v", iconRect, link.Bounds, bgPx, shiftedPx)
	if bgPx.B <= bgPx.R {
		t.Fatalf("pill background missing behind icon inside Effect layer: bgPx=%+v shiftedPx=%+v", bgPx, shiftedPx)
	}
	if shiftedPx.B > shiftedPx.R {
		t.Fatalf("pill background leaked to shifted offset (+200,+80): shiftedPx=%+v", shiftedPx)
	}
	// Hovering over the leading icon inside the Effect layer must brighten the pill.
	tt.Move(iconWindowX+4, iconWindowY)
	tt.Frame()
	tt.Frame()
	hoverPx := tt.Image().RGBAAt(int(iconWindowX), int(iconWindowY))
	if hoverPx == bgPx {
		t.Fatalf("hovering leading icon inside Effect layer did not brighten pill (normal=%+v hover=%+v)", bgPx, hoverPx)
	}
	// Clicking directly on the leading icon inside the Effect layer must trigger OnLink.
	tt.ClickAt(iconWindowX+4, iconWindowY)
	tt.Frame()
	if clicked != 1 {
		t.Fatalf("clicking leading icon inside Effect layer triggered OnLink %d times, want 1", clicked)
	}
}

func TestFileLinkSplitsLineSuffixAndSkipsNestedCodePill(t *testing.T) {
	lineGray := ui.Hex("#9ca3af")
	fileText := ui.Hex("#f3f4f6")
	fileBg := ui.Hex("#ffffff").Alpha(0.05)
	codeBg := ui.Hex("#262626")
	th := Theme{
		FontSize:           14,
		Link:               ui.Hex("#60a5fa"),
		LinkBackground:     ui.Hex("#60a5fa").Alpha(0.12),
		LinkRadius:         6,
		LinkPaddingX:       5,
		LinkPaddingY:       1,
		FileLinkText:       fileText,
		FileLinkLine:       lineGray,
		FileLinkBackground: fileBg,
		Code:               ui.Hex("#e5e5e5"),
		CodeBackground:     codeBg,
		CodeSize:           0.9,
		CodePaddingX:       4,
	}
	src := "在 [`auth.go:31-43`](file:///repo/auth.go#L31-L43) 和 [test_bootstrap.py #L540-567](file:///repo/test_bootstrap.py#L540-L567) 中。"
	doc := parser.Parse(src)
	paraBlock := -1
	for i := 1; i < doc.Block(0).Next; i++ {
		if doc.Block(i).Kind == parser.Paragraph {
			paraBlock = i
			break
		}
	}
	if paraBlock < 0 {
		t.Fatal("paragraph block not found")
	}
	var p para
	sb := spanBuilder{
		d:     doc,
		th:    &th,
		block: paraBlock,
		linkIcon: func(dest string, size float32) (InlineObject, bool) {
			return InlineObject{Width: size + 4, Height: size * 0.85, Depth: size * 0.15}, true
		},
	}
	sb.build(&p, spanStyle{})

	var foundAuthBase, foundAuthLine, foundPyBase, foundPyLine bool
	for _, pc := range p.pieces {
		if !pc.filePill {
			continue
		}
		for _, sp := range pc.spans {
			if sp.Background == codeBg {
				t.Fatalf("file link span %+v must not carry nested CodeBackground", sp)
			}
			switch sp.Text {
			case "auth.go":
				foundAuthBase = true
				if sp.Weight != 500 || sp.Color != (ui.Color{}) {
					t.Fatalf("auth.go span = %+v, want weight 500 inheriting file text ink", sp)
				}
			case ":31-43":
				foundAuthLine = true
				if sp.Color != lineGray || sp.Weight != 400 {
					t.Fatalf(":31-43 span = %+v, want muted line color %+v", sp, lineGray)
				}
			case "test_bootstrap.py":
				foundPyBase = true
			case " #L540-567":
				foundPyLine = true
				if sp.Color != lineGray || sp.Weight != 400 {
					t.Fatalf(" #L540-567 span = %+v, want muted line color %+v", sp, lineGray)
				}
			}
		}
	}
	if !foundAuthBase || !foundAuthLine || !foundPyBase || !foundPyLine {
		t.Fatalf("missing expected split file spans: authBase=%v authLine=%v pyBase=%v pyLine=%v", foundAuthBase, foundAuthLine, foundPyBase, foundPyLine)
	}
}

func TestLinkInteractiveFalseAndSuppressDefaultTooltip(t *testing.T) {
	clicked := 0
	drew := false
	o := &Options{
		Theme: &Theme{
			FontSize:            14,
			Link:                ui.Hex("#60a5fa"),
			LinkHover:           ui.Hex("#bfdbfe"),
			LinkBackground:      ui.Hex("#60a5fa").Alpha(0.12),
			LinkHoverBackground: ui.Hex("#60a5fa").Alpha(0.24),
			LinkRadius:          6,
			LinkPaddingX:        5,
			LinkPaddingY:        1,
			LinkMarginX:         4,
		},
		LinkIcon: func(dest string, size float32) (InlineObject, bool) {
			return InlineObject{
				Width:  size + 4,
				Height: size * 0.85,
				Depth:  size * 0.15,
				Draw: func(_ *ui.Painter, _ ui.Rect) {
					drew = true
				},
			}, true
		},
		LinkInteractive: func(dest string) bool {
			return !strings.HasPrefix(dest, "sailry-bot://")
		},
		LinkSuppressDefaultTooltip: func(dest string) bool {
			return strings.HasPrefix(dest, "sailry-task://")
		},
		OnLink: func(string) { clicked++ },
	}
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, "协调 [后端工程师](sailry-bot://role/abc-123) 与 [#T-9](sailry-task://9)", o)
	}, 600, 120)
	tt.Frame()
	tt.Frame()

	if !drew {
		t.Fatal("expected leading LinkIcon Draw to run")
	}
	if _, ok := tt.AccessByRole(ui.RoleLink, "后端工程师"); ok {
		t.Fatal("non-interactive sailry-bot link must not expose RoleLink")
	}
	taskLink, ok := tt.AccessByRole(ui.RoleLink, "#T-9")
	if !ok {
		t.Fatal("interactive sailry-task link not found")
	}
	if taskLink.Description == "sailry-task://9" {
		t.Fatalf("suppressed default tooltip leaked raw URI: %q", taskLink.Description)
	}
	tt.Click("#T-9")
	tt.Frame()
	if clicked != 1 {
		t.Fatalf("clicking interactive link triggered OnLink %d times, want 1", clicked)
	}
	tt.Click("后端工程师")
	tt.Frame()
	if clicked != 1 {
		t.Fatalf("clicking non-interactive link triggered OnLink (%d), want 1", clicked)
	}
}

func TestLinkPillsSurviveParagraphExit(t *testing.T) {
	shown := true
	o := &Options{
		Theme: &Theme{FontSize: 14, LinkBackground: ui.Hex("#3355cc"), LinkPaddingX: 4},
		LinkIcon: func(_ string, size float32) (InlineObject, bool) {
			return InlineObject{Width: size, Height: size}, true
		},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			if shown {
				ui.Column(c.Key("reply")).FillWidth().Transition(ui.ElementTransition{
					Duration: 200 * time.Millisecond, Exit: &ui.Motion{Opacity: 0.5},
				}).Children(func() {
					View(c, "See [one](https://example.com/1) and [two](https://example.com/2)", o)
				})
			}
		})
	}, 420, 120)
	tt.Frame()
	tt.Frame()
	link, ok := tt.AccessByRole(ui.RoleLink, "two")
	if !ok {
		t.Fatal("missing second link")
	}
	x, y := int(link.Bounds.X+2), int(link.Bounds.Y+link.Bounds.H/2)
	check := func() {
		t.Helper()
		if px := tt.Image().RGBAAt(x, y); px.B <= px.R {
			t.Fatalf("missing link background at %d,%d: %v", x, y, px)
		}
	}
	check()
	shown = false
	tt.Frame()
	tt.Advance(50 * time.Millisecond)
	check()
	tt.Advance(250 * time.Millisecond)
	if px := tt.Image().RGBAAt(x, y); px.B > px.R {
		t.Fatalf("link background survived removal: %v", px)
	}
}
