//go:build !mygo1

package markdown

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// Color is a color of ui.
type Color = ui.Color

type codeColors = editor.Theme
type span = ui.Span
type token = editor.Token
type tokenizer = editor.Tokenizer

func languageTokenizer(lang string) tokenizer {
	if l := editor.LanguageNamed(lang); l != nil && lang != "" {
		return l.Tokenizer
	}
	return nil
}

func tokenColor(ct *codeColors, t token) Color { return ct.TokenColor(t.Kind) }
func hex(s string) Color                       { return ui.Hex(s) }

// DefaultTheme returns the Markdown theme of a window's theme: its font
// and colors, a code span tinted with its text color, code colored as the
// code editor colors it, and the spacing of the chat apps.
func DefaultTheme(t *ui.Theme) *Theme {
	th := &Theme{
		FontSize:            t.FontSize,
		Font:                t.Font,
		CodeFont:            "monospace",
		LineHeight:          1.5,
		CodeLineHeight:      1.4,
		Text:                t.Text,
		Muted:               t.TextMuted,
		Link:                t.Accent,
		Strong:              t.Text,
		StrongWeight:        600,
		Code:                t.Text,
		CodeBackground:      t.Text.Alpha(0.07),
		CodeSize:            0.875,
		BlockSpacing:        0.75,
		ItemSpacing:         0.25,
		ListIndent:          1.6,
		QuoteBar:            t.Border,
		QuoteText:           t.TextMuted,
		QuoteBarWidth:       3,
		Alerts:              alertColors(t.Dark),
		Rule:                t.Border,
		CodeBlockBackground: t.Text.Alpha(0.04),
		CodeBlockBorder:     t.Border,
		CodeBlockRadius:     t.Radius + 2,
		CodeBlockPadding:    0.85,
		CodeColors:          editor.DefaultTheme(t),
		TableRadius:         t.Radius + 2,
		TableBorder:         t.Border,
		TableHeader:         t.Text.Alpha(0.04),
		TableCellPadding:    [2]float32{0.6, 0.4},
		TableMaxColumn:      24,
		Mark:                ui.RGBA(250, 204, 21, 0.35),
		Checkbox:            t.Accent,
	}
	if t.FontSize == 0 {
		th.FontSize = 14
	}
	sizes := [6]float32{1.6, 1.35, 1.15, 1, 0.95, 0.9}
	weights := [6]int{700, 650, 600, 600, 600, 600}
	for i := range th.Headings {
		th.Headings[i] = HeadingStyle{Size: sizes[i], Weight: weights[i], Color: t.Text, Top: 1.4, Bottom: 0.55}
	}
	th.Headings[5].Color = t.TextMuted
	return th
}

// alertColors are GitHub's colors of alerts (Primer's fg.accent, success,
// done, attention and danger), in light or dark.
func alertColors(dark bool) [5]Color {
	if dark {
		return [5]Color{ui.Hex("#4493f8"), ui.Hex("#3fb950"), ui.Hex("#ab7df8"), ui.Hex("#d29922"), ui.Hex("#f85149")}
	}
	return [5]Color{ui.Hex("#0969da"), ui.Hex("#1a7f37"), ui.Hex("#8250df"), ui.Hex("#9a6700"), ui.Hex("#d1242f")}
}
