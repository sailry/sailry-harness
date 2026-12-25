package conversation

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// A deliverable shows as what it is: a link standing alone in its paragraph
// to a produced document, page, export or media file is a file card, and to a
// picture its thumbnail. Image markup shows pictures and falls back to a
// file card or clickable link. Source references and links within text remain
// links; the resolver decides which files are deliverables.

type embedEntry struct {
	dest         string
	fallbackDest string
	label        string
	link         bool
}

type embedRun struct {
	text  string
	entry *embedEntry
	embed Embed
}

// Markdown retains its options for link clicks after layout. Bind them to the
// mounted text block, not mutable window-wide state or a transcript row index.
type replyMarkup struct {
	list           *transcriptList
	published      *ui.Memo[bool]
	embedVersion   *ui.Memo[uint64]
	turn           string
	options, mixed markdown.Options
	open           func(string)
}

// A mounted reply owns its Markdown options and their internal synchronized
// image cache. Share the transcript's render settings, never the cache itself.
func bindReplyOptions(dst, src *markdown.Options) {
	dst.Theme, dst.Extensions, dst.ShareSelection = src.Theme, src.Extensions, src.ShareSelection
	dst.Anchor, dst.AnchorVersion = src.Anchor, src.AnchorVersion
	dst.CodeBlock, dst.Code = src.CodeBlock, src.Code
	dst.Math, dst.InlineMath = src.Math, src.InlineMath
	dst.LinkIcon, dst.Preview = src.LinkIcon, src.Preview
	dst.LinkInteractive, dst.LinkSuppressDefaultTooltip = src.LinkInteractive, src.LinkSuppressDefaultTooltip
}

func (m *replyMarkup) openLink(dest string) {
	if m.list != nil && m.list.frame.state != nil {
		f := &m.list.frame
		f.state.followTurn(f.c, m.list.slotKey, f.id, m.turn, dest)
	}
}

func (m *replyMarkup) resolve(dest, label string, image bool) (Embed, bool) {
	// Only the paragraph that attempted a lookup needs the newly
	// registered live sources. Other paragraphs keep their selection.
	if m.published != nil {
		m.published.Get()
	}
	if m.embedVersion != nil {
		m.embedVersion.Get()
	}
	f := &m.list.frame
	if f.session != nil && f.session.Embed != nil {
		return f.session.Embed(f.id, m.turn, dest, label, image)
	}
	return f.state.Embed(f.id, dest, label, image)
}

// wrappedImage reports a link whose content is a single complete image.
// Keep the paragraph prefix: Inline.Next is an absolute index in the
// paragraph, including for the alt text nested inside a linked image.
func wrappedImage(inlines []parser.Inline, at int) (dest, label string, ok bool) {
	found := false
	for at < len(inlines) {
		in := inlines[at]
		switch {
		case in.Kind == parser.Image && !in.Pending:
			if found {
				return "", "", false
			}
			found = true
			dest = in.Dest
			label = strings.TrimSpace(parser.PlainText(inlines[at+1 : in.Next]))
		case in.Kind == parser.SoftBreak, in.Kind == parser.LineBreak, in.Kind == parser.Text && strings.TrimSpace(in.Text) == "":
		default:
			return "", "", false
		}
		at = max(in.Next, at+1)
	}
	return dest, label, found
}

// inlineRun keeps a text run cut from a paragraph one paragraph when it
// renders alone: a line that would start a heading, a thematic break, a list,
// a quote, a fence or HTML has its marker escaped. It reports false when the
// run still cannot stay a paragraph.
func inlineRun(text string, ext parser.Extensions) (string, bool) {
	paragraph := func(src string) bool {
		d := parser.New(ext)
		d.Set(src)
		n, kind := 0, parser.Root
		for child := range d.Children(0) {
			n++
			kind = d.Block(child).Kind
		}
		return n == 1 && kind == parser.Paragraph
	}
	lines := strings.Split(text, "\n")
	for n, line := range lines {
		line = strings.TrimLeft(line, " \t")
		if line != "" && (!paragraph(line) || n > 0 && strings.Trim(line, "= \t") == "") {
			at := 0
			for at < len(line) && line[at] >= '0' && line[at] <= '9' {
				at++
			}
			if at == 0 || at == len(line) || line[at] != '.' && line[at] != ')' {
				at = 0
			}
			if r := line[at]; r > '~' || r < '!' || r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' {
				return "", false
			}
			line = line[:at] + `\` + line[at:]
		}
		lines[n] = line
	}
	text = strings.Join(lines, "\n")
	return text, paragraph(text)
}

// sessionIcon gives a link that opens a session the agent's icon before
// its text, in the link's color.
func sessionIcon(palette *theme.Palette, session func(string) bool) func(string, float32) (markdown.InlineObject, bool) {
	color := palette.Primary
	return func(dest string, size float32) (markdown.InlineObject, bool) {
		if !session(dest) {
			return markdown.InlineObject{}, false
		}
		return markdown.InlineObject{Width: size + 4, Height: size * 0.85, Depth: size * 0.15, Draw: func(p *ui.Painter, r ui.Rect) {
			p.Icon(icons.Bot, ui.Rect{X: r.X, Y: r.Y, W: size, H: size}, color)
		}}, true
	}
}
