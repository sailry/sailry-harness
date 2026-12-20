package conversation

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func (s *State) replyMarkdown(c *ui.Context, row ui.Element, turn, text string, streaming, allowEmbeds bool) ui.Element {
	return s.replyMarkdownStream(c, row, turn, func() string { return text }, func() bool { return streaming }, func() bool { return allowEmbeds })
}

// replyMarkdownStream mounts a single view. Only the parser's changing blocks
// update while the reply grows; actions keep the mounted turn and slot.
func (s *State) replyMarkdownStream(c *ui.Context, row ui.Element, turn string, text func() string, streaming, allowEmbeds func() bool) ui.Element {
	binding := &replyMarkup{}
	binding.open, binding.block = binding.openLink, binding.embedBlock
	listKey := s.renderSlot
	if listKey == "" {
		listKey = s.renderSession
	}
	binding.list, binding.turn = s.lists[listKey], turn
	bindReplyOptions(&binding.options, &s.md)
	binding.options.OnLink = binding.open
	// Bind custom code renderers once, including a fence that starts after mount.
	binding.bindCodeBlocks(s)
	scope := s.contentScope()
	embeds := ui.NewMemo(allowEmbeds)
	binding.options.DefaultLists = true // Embeds replace paragraphs only.
	binding.options.Block = func(c *ui.Context, d *parser.Document, i int) bool {
		if d.Block(i).Kind != parser.Paragraph || !embeds.Get() || binding.list == nil {
			return false
		}
		if session := binding.list.frame.session; s.Embed == nil && (session == nil || session.Embed == nil) {
			return false
		}
		rendered := false
		scope(func() { rendered = binding.block(c, d, i) })
		return rendered
	}
	source := func() string {
		binding.options.ImagePlaceholder = nil
		if streaming() {
			binding.options.ImagePlaceholder = pendingReplyImage
		}
		return text()
	}
	return kit.Markdown(c, source, kit.MarkdownProps{Variant: kit.Chat, Done: func() bool { return !streaming() }, Options: &binding.options}).Element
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
	sessionID := s.renderSession
	code["card"] = func(c *ui.Context, b *markdown.CodeBlockView) {
		session := sessionID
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
			session := sessionID
			if m.list != nil && m.list.frame.id != "" {
				session = m.list.frame.id
			}
			if !r(c, session, b.Code()) {
				fallback(c, b)
			}
		}
	}
	// Bind mount-specific actions only on the reply's private options. A
	// retained fence (including one completed later) belongs to this original
	// session, never another transcript using the window's Markdown state.
	if m.list != nil && m.list.frame.session != nil && !m.list.frame.session.ReadOnly {
		id := m.list.frame.id
		for lang, render := range m.list.frame.session.MarkdownBlocks {
			if lang == "" || lang == "mermaid" || lang == "card" || render == nil {
				continue
			}
			code[lang] = func(c *ui.Context, b *markdown.CodeBlockView) {
				if id == "" || m.list.frame.id != id || !render(c, id, b.Code()) {
					fallback(c, b)
				}
			}
		}
	}
	m.options.Code = code
}

func (m *replyMarkup) embedBlock(c *ui.Context, d *parser.Document, i int) bool {
	f := &m.list.frame
	return f.state != nil && f.state.embed(c, d, i, f.actions, m)
}

// embed builds paragraph i of d as its cards and reports whether it did.
func (s *State) embed(c *ui.Context, d *parser.Document, i int, actions Actions, m *replyMarkup) bool {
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
			if imgDest, imgLabel, ok := wrappedImage(inlines[:in.Next], at+1); ok {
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
		ui.Column().Key("embed").Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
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
			if imgDest, imgLabel, ok := wrappedImage(inlines[:in.Next], at+1); ok {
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
	ui.Column().Key("embed").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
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
		for _, run := range runs {
			if run.entry != nil {
				entries = append(entries, *run.entry)
				embeds = append(embeds, run.embed)
				continue
			}
			flushEmbeds()
			kit.Markdown(c, run.text, kit.MarkdownProps{Variant: kit.Chat, Options: &m.mixed})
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
			ui.Text(i18n.T(c, "chat_image_missing")).Key(fmt.Sprintf("embed-missing-%d-%d", group, n)).Style(style.FontSize(textSize(c)), style.TextColor(p.MutedForeground))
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
	ui.ButtonBase().Key(key).Style(style.AlignSelf(style.Start), style.MaxWidth(style.Fill), style.Cursor(style.CursorPointer)).Children(func() {
		ui.Text(dest).Style(style.FontSize(textSize(c)), style.SingleLine(true), style.TextColor(p.Primary))
	}).OnClick(func() { m.open(dest) })
}
