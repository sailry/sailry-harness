package conversation

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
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
	turn           string
	options, mixed markdown.Options
	open           func(string)
	block          func(*ui.Context, *parser.Document, int) bool
}

func (s *State) replyMarkdown(c *ui.Context, row ui.Element, turn, text string, streaming, allowEmbeds bool) ui.Element {
	binding := *ui.Local(row, "reply-markup", func() *replyMarkup {
		m := &replyMarkup{}
		m.open, m.block = m.openLink, m.embedBlock
		return m
	})
	listKey := s.renderSlot
	if listKey == "" {
		listKey = s.renderSession
	}
	binding.list, binding.turn = s.lists[listKey], turn
	bindReplyOptions(&binding.options, &s.md)
	// Custom renderers require an info string on a fenced block. Plain
	// replies and inline code keep the base options, even when a previous
	// frame had a fence. Recheck as the streaming text grows.
	if strings.Contains(text, "```") || strings.Contains(text, "~~~") {
		binding.bindCodeBlocks(s)
	}
	binding.options.OnLink = binding.open
	binding.options.Block = nil
	binding.options.ImagePlaceholder = nil
	if streaming {
		binding.options.ImagePlaceholder = pendingReplyImage
	}
	// Only the finished answer upgrades markdown references to large cards.
	// Work, partial replies and diagnostic text retain ordinary links.
	if allowEmbeds && binding.list != nil && (s.Embed != nil || binding.list.frame.session != nil && binding.list.frame.session.Embed != nil) {
		binding.options.Block = binding.block
	}
	return kit.Markdown(c, text, kit.MarkdownProps{Variant: kit.Chat, Animated: streaming, Options: &binding.options})
}

func (m *replyMarkup) bindCodeBlocks(s *State) {
	code := make(map[string]func(*ui.Context, *markdown.CodeBlockView), len(s.md.Code)+len(s.MarkdownBlocks)+1)
	for lang, fn := range s.md.Code {
		code[lang] = fn
	}
	fallback := s.md.CodeBlock
	if fallback == nil {
		fallback = kit.CodeBlock
	}
	code["card"] = func(c *ui.Context, b *markdown.CodeBlockView) {
		session := s.renderSession
		var resolve func(dest, label string, image bool) (Embed, bool)
		if m.list != nil && (s.Embed != nil || (m.list.frame.session != nil && m.list.frame.session.Embed != nil)) {
			session = m.list.frame.id
			resolve = m.resolve
		}
		s.renderMarkdownCard(c, b, fallback, session, m.open, resolve)
	}
	for lang, render := range s.MarkdownBlocks {
		if lang == "" || lang == "mermaid" || lang == "card" || render == nil {
			continue
		}
		r := render
		code[lang] = func(c *ui.Context, b *markdown.CodeBlockView) {
			session := s.renderSession
			if m.list != nil && m.list.frame.id != "" {
				session = m.list.frame.id
			}
			if !r(c, session, b.Code()) {
				fallback(c, b)
			}
		}
	}
	m.options.Code = code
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

func (m *replyMarkup) embedBlock(c *ui.Context, d *parser.Document, i int) bool {
	f := &m.list.frame
	return f.state != nil && f.state.embed(c, d, i, f.actions, m)
}

func (m *replyMarkup) resolve(dest, label string, image bool) (Embed, bool) {
	f := &m.list.frame
	if f.session != nil && f.session.Embed != nil {
		return f.session.Embed(f.id, m.turn, dest, label, image)
	}
	return f.state.Embed(f.id, dest, label, image)
}

// wrappedImage reports a link whose content is a single complete image.
func wrappedImage(inlines []parser.Inline) (dest, label string, ok bool) {
	found := false
	for at := 0; at < len(inlines); {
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

// embed builds paragraph i of d as its cards and reports whether it did.
func (s *State) embed(c *ui.Context, d *parser.Document, i int, actions Actions, m *replyMarkup) bool {
	if d.Block(i).Kind != parser.Paragraph {
		return false
	}
	inlines := d.Inlines(i)
	parentKind := d.Block(d.Block(i).Parent).Kind
	var entries []embedEntry
	links := 0
	standalone := true
	for at := 0; at < len(inlines); {
		in := inlines[at]
		switch {
		case in.Kind == parser.Image && !in.Pending:
			entries = append(entries, embedEntry{
				dest:         in.Dest,
				fallbackDest: in.Dest,
				label:        strings.TrimSpace(parser.PlainText(inlines[at+1 : in.Next])),
			})
		case in.Kind == parser.Link && !in.Pending && !in.Auto:
			if imgDest, imgLabel, ok := wrappedImage(inlines[at+1 : in.Next]); ok {
				entries = append(entries, embedEntry{
					dest:         imgDest,
					fallbackDest: in.Dest,
					label:        imgLabel,
				})
			} else if parentKind == parser.Root {
				// Only a top-level paragraph delivers; a list or quote refers.
				links++
				entries = append(entries, embedEntry{
					dest:         in.Dest,
					fallbackDest: in.Dest,
					label:        strings.TrimSpace(parser.PlainText(inlines[at+1 : in.Next])),
					link:         true,
				})
			} else {
				standalone = false
			}
		case in.Kind == parser.SoftBreak, in.Kind == parser.LineBreak, in.Kind == parser.Text && strings.TrimSpace(in.Text) == "":
		default:
			standalone = false
		}
		if !standalone {
			break
		}
		at = max(in.Next, at+1)
	}
	if standalone && len(entries) > 0 && (links == 0 || len(entries) == 1) {
		embeds := make([]Embed, len(entries))
		for n, entry := range entries {
			e, ok := m.resolve(entry.dest, entry.label, !entry.link)
			if links > 0 && !ok || !ok && webLink(entry.dest) {
				return false
			}
			embeds[n] = e
		}
		ui.Column(c.Key("embed")).FillWidth().Gap(12).Children(func() {
			s.renderEmbedEntries(c, m, 0, entries, embeds, actions)
		})
		return true
	}
	return s.embedMixed(c, m, d, inlines, parentKind == parser.Root, actions)
}

// embedMixed splits a paragraph containing both text and complete image markup
// into Markdown text runs and embedded image cards.
func (s *State) embedMixed(c *ui.Context, m *replyMarkup, d *parser.Document, inlines []parser.Inline, topLevel bool, actions Actions) bool {
	src := d.Source()
	hasImage := false
	for at := 0; at < len(inlines); at++ {
		in := inlines[at]
		switch in.Kind {
		case parser.FootnoteRef:
			return false
		case parser.Image:
			if !in.Pending {
				hasImage = true
			}
		case parser.Link:
			if !in.Auto && in.Start >= 0 && in.End <= len(src) && in.Start < in.End && !strings.Contains(src[in.Start:in.End], "](") {
				// Preserve reference-style links inside the complete document view.
				return false
			}
		}
	}
	if !hasImage {
		return false
	}
	var runs []embedRun
	textStart, textEnd := -1, -1
	flushText := func() bool {
		if textStart < 0 || textEnd <= textStart || textEnd > len(src) {
			textStart, textEnd = -1, -1
			return true
		}
		text := strings.TrimSpace(src[textStart:textEnd])
		textStart, textEnd = -1, -1
		if text == "" {
			return true
		}
		if !topLevel && strings.Contains(text, "\n") {
			// Multiline slices inside blockquotes or lists can carry container prefixes.
			return false
		}
		text, ok := inlineRun(text, d.Extensions())
		if !ok {
			return false
		}
		runs = append(runs, embedRun{text: text})
		return true
	}
	resolved := 0
	for at := 0; at < len(inlines); {
		in := inlines[at]
		var entry *embedEntry
		switch {
		case in.Kind == parser.Image && !in.Pending:
			entry = &embedEntry{
				dest:         in.Dest,
				fallbackDest: in.Dest,
				label:        strings.TrimSpace(parser.PlainText(inlines[at+1 : in.Next])),
			}
		case in.Kind == parser.Link && !in.Pending && !in.Auto:
			if imgDest, imgLabel, ok := wrappedImage(inlines[at+1 : in.Next]); ok {
				entry = &embedEntry{
					dest:         imgDest,
					fallbackDest: in.Dest,
					label:        imgLabel,
				}
			}
		}
		if entry != nil {
			e, ok := m.resolve(entry.dest, entry.label, true)
			if !ok {
				return false
			}
			if !flushText() {
				return false
			}
			resolved++
			runs = append(runs, embedRun{entry: entry, embed: e})
			at = max(in.Next, at+1)
			continue
		}
		if in.Kind == parser.SoftBreak || in.Kind == parser.LineBreak || in.Kind == parser.Text && strings.TrimSpace(in.Text) == "" {
			at = max(in.Next, at+1)
			continue
		}
		if in.Start < 0 || in.End < in.Start || in.End > len(src) {
			return false
		}
		if textStart < 0 {
			textStart = in.Start
		}
		if in.End > textEnd {
			textEnd = in.End
		}
		at = max(in.Next, at+1)
	}
	if resolved == 0 || !flushText() {
		return false
	}
	bindReplyOptions(&m.mixed, &m.options)
	m.mixed.OnLink = m.open
	ui.Column(c.Key("embed")).FillWidth().Gap(8).Children(func() {
		var entries []embedEntry
		var embeds []Embed
		group := 0
		flushEmbeds := func() {
			if len(entries) > 0 {
				s.renderEmbedEntries(c, m, group, entries, embeds, actions)
				entries = nil
				embeds = nil
				group++
			}
		}
		for idx, run := range runs {
			if run.entry != nil {
				entries = append(entries, *run.entry)
				embeds = append(embeds, run.embed)
				continue
			}
			flushEmbeds()
			kit.Markdown(c.Key(fmt.Sprintf("embed-text-%d", idx)), run.text, kit.MarkdownProps{Variant: kit.Chat, Options: &m.mixed})
		}
		flushEmbeds()
	})
	return true
}

func (s *State) renderEmbedEntries(c *ui.Context, m *replyMarkup, group int, entries []embedEntry, embeds []Embed, actions Actions) {
	p := theme.Of(c)
	var pictures []Image
	flush := func(n int) {
		if len(pictures) > 0 {
			// The place too: a paragraph may embed a target twice.
			s.thumbnails(c, fmt.Sprintf("embed-images-%d-%d-%s", group, n, pictures[0].ID), pictures, false)
			pictures = nil
		}
	}
	for n, e := range embeds {
		if e.Image != nil {
			pictures = append(pictures, *e.Image)
			if detail := entries[n].fallbackDest; detail != "" && detail != entries[n].dest {
				// A linked picture shows itself and keeps the page it links to.
				flush(n + 1)
				s.embedLink(c, m, fmt.Sprintf("embed-detail-%d-%d", group, n), detail)
			}
			continue
		}
		flush(n)
		dest := entries[n].fallbackDest
		if dest == "" {
			dest = entries[n].dest
		}
		switch {
		case e.Missing:
			ui.Text(c.Key(fmt.Sprintf("embed-missing-%d-%d", group, n)), i18n.T(c, "chat_image_missing")).FontSize(textSize(c)).TextColor(p.MutedForeground)
		case e.File != nil:
			s.fileCard(c, fmt.Sprintf("embed-file-%d-%d-%s", group, n, e.File.ID), *e.File, actions)
		default:
			s.embedLink(c, m, fmt.Sprintf("embed-link-%d-%d", group, n), dest)
		}
	}
	flush(len(embeds))
}

func (s *State) embedLink(c *ui.Context, m *replyMarkup, key, dest string) {
	p := theme.Of(c)
	ui.ButtonBase(c.Key(key)).AlignSelf(ui.Start).MaxWidthPercent(100).Cursor(ui.CursorPointer).Children(func() {
		ui.Text(c, dest).FontSize(textSize(c)).SingleLine().TextColor(p.Primary)
	}).OnClick(func() { m.open(dest) })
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
func sessionIcon(c *ui.Context, session func(string) bool) func(string, float32) (markdown.InlineObject, bool) {
	color := theme.Of(c).Primary
	return func(dest string, size float32) (markdown.InlineObject, bool) {
		if !session(dest) {
			return markdown.InlineObject{}, false
		}
		return markdown.InlineObject{Width: size + 4, Height: size * 0.85, Depth: size * 0.15, Draw: func(p *ui.Painter, r ui.Rect) {
			p.Icon(icons.Bot, ui.Rect{X: r.X, Y: r.Y, W: size, H: size}, color)
		}}, true
	}
}
