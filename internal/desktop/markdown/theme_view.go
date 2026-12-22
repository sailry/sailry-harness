package markdown

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	upmd "github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/syntax"
)

type Color = style.Color
type codeColors = upmd.CodeColors
type tokenizer = syntax.Tokenizer
type token = syntax.Token

func languageTokenizer(lang string) tokenizer {
	if lang != "" {
		if l := syntax.LanguageNamed(lang); l != nil {
			return l.Tokenizer
		}
	}
	return nil
}

func tokenColor(ct *codeColors, t token) Color {
	if c := ct.Tokens[t.Kind].Color; c.IsSet() {
		return c
	}
	return ct.Text
}

func hex(s string) Color { return style.Hex(s) }

// DefaultTheme uses MyGo's adaptive colors, including its syntax palette.
func DefaultTheme(t *ui.Theme) *Theme {
	d := upmd.DefaultTheme(t)
	th := &Theme{
		FontSize:            d.FontSize,
		Font:                d.Font,
		CodeFont:            d.CodeFont,
		LineHeight:          d.LineHeight,
		CodeLineHeight:      d.CodeLineHeight,
		Text:                d.Text,
		Muted:               d.Muted,
		Link:                d.Link,
		Strong:              d.Strong,
		StrongWeight:        int(d.StrongWeight),
		LinkWeight:          int(d.LinkWeight),
		Code:                d.Code,
		CodeBackground:      d.CodeBackground,
		CodeSize:            d.CodeSize,
		BlockSpacing:        d.BlockSpacing,
		ItemSpacing:         d.ItemSpacing,
		ListIndent:          d.ListIndent,
		QuoteBar:            d.QuoteBar,
		QuoteBarWidth:       d.QuoteBarWidth,
		QuoteText:           d.QuoteText,
		Alerts:              d.Alerts,
		Rule:                d.Rule,
		CodeBlockBackground: d.CodeBlockBackground,
		CodeBlockBorder:     d.CodeBlockBorder,
		CodeBlockRadius:     d.CodeBlockRadius,
		CodeBlockPadding:    d.CodeBlockPadding,
		CodeColors:          d.CodeColors,
		TableBorder:         d.TableBorder,
		TableHeader:         d.TableHeader,
		TableStripe:         d.TableStripe,
		TableCellPadding:    d.TableCellPadding,
		TableMaxColumn:      d.TableMaxColumn,
		TableRadius:         t.Radius + 2,
		Mark:                d.Mark,
		Checkbox:            d.Checkbox,
	}

	for i, h := range d.Headings {
		th.Headings[i] = HeadingStyle{Size: h.Size, Weight: int(h.Weight), Color: h.Color, Top: h.Top, Bottom: h.Bottom, Rule: h.Rule}
	}
	return th
}

// span is the resolved content of one run. Translate it at the UI boundary,
// not while parsing or measuring copies and inline objects.
type span struct {
	opacity                                  *ui.Signal[float32]
	Text, Font                               string
	Size                                     float32
	Weight                                   int
	Italic, Strikethrough, Underline         bool
	Color, Background                        Color
	PaddingX, PaddingY, PaddingStart, Radius float32
	ObjectWidth, ObjectHeight, ObjectDescent float32
}

func (s span) native() ui.Span {
	if s.opacity != nil {
		if alpha := max(s.opacity.Get(), 0.02); alpha < 1 {
			s.Color = s.Color.Alpha(alpha)
			s.Background = s.Background.Alpha(alpha)
		}
	}
	var a style.Attr
	if s.Font != "" {
		a = style.Font(s.Font)
	}
	if s.Size > 0 {
		a = style.Of(a, style.FontSize(s.Size))
	}
	if s.Weight > 0 {
		a = style.Of(a, style.FontWeight(style.Weight(s.Weight)))
	}
	if s.Italic {
		a = style.Of(a, style.Italic(true))
	}
	if s.Strikethrough {
		a = style.Of(a, style.Strikethrough(true))
	}
	if s.Underline {
		a = style.Of(a, style.Underline(true))
	}
	if s.Color.IsSet() {
		a = style.Of(a, style.TextColor(s.Color))
	}
	if s.PaddingStart > 0 {
		a = style.Of(a, style.PaddingStart(s.PaddingStart))
	}
	if s.Background.IsSet() {
		a = style.Of(a, style.Background(s.Background), style.Radius(s.Radius), style.Padding(s.PaddingY, s.PaddingX))
	}
	return ui.Span{Text: s.Text, Style: a, ObjectWidth: s.ObjectWidth, ObjectHeight: s.ObjectHeight, ObjectDescent: s.ObjectDescent}
}

func nativeSpans(spans []span) []ui.Span {
	out := make([]ui.Span, len(spans))
	for i, s := range spans {
		out[i] = s.native()
	}
	return out
}

func measureSpans(c *ui.Context, spans []span) float32 {
	return c.ShapeRichText(nativeSpans(spans), style.Attr{}, 0).Width
}
