package conversation

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type replyEmbeds uint8

const (
	noEmbeds replyEmbeds = iota
	imageEmbeds
	allEmbeds
)

// replyMarkdownStream mounts a single view. Only the parser's changing blocks
// update while the reply grows; actions keep the mounted turn and slot.
func (s *State) replyMarkdownStream(c *ui.Context, row ui.Element, turn string, text func() string, streaming func() bool, policy func() replyEmbeds, preview ...*streamPreview) ui.Element {
	binding := &replyMarkup{}
	binding.open = binding.openLink
	listKey := s.renderSlot
	if listKey == "" {
		listKey = s.renderSession
	}
	binding.list, binding.turn = s.lists[listKey], turn
	if s.cache != nil {
		binding.published = s.cache.published
		binding.embedVersion = s.cache.embedVersion
	}
	bindReplyOptions(&binding.options, &s.md)
	if binding.list != nil {
		binding.options.BeforeAppend = binding.list.holdSelection
	}
	if len(preview) != 0 && preview[0] != nil {
		binding.options.RevealedPrefix = &preview[0].revealed
	}
	binding.options.OnLink = binding.open
	// Bind custom code renderers once, including a fence that starts after mount.
	binding.bindCodeBlocks(s)
	scope := s.contentScope()
	embeds := ui.NewMemo(policy)
	binding.options.DefaultLists = true // Embeds replace paragraphs only.
	binding.options.Block = func(c *ui.Context, d *parser.Document, i int) bool {
		if d.Block(i).Kind != parser.Paragraph || binding.list == nil {
			return false
		}
		mode := embeds.Get()
		f := &binding.list.frame
		if mode == noEmbeds || f.state == nil {
			return false
		}
		if f.state.Embed == nil && (f.session == nil || f.session.Embed == nil) {
			if binding.published != nil {
				for _, in := range d.Inlines(i) {
					if in.Kind == parser.Image || in.Kind == parser.Link {
						binding.published.Get()
						break
					}
				}
			}
			return false
		}
		rendered := false
		scope(func() { rendered = f.state.embed(c, d, i, f.actions, binding, mode == allEmbeds) })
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
	// A plugin may replace a renderer without changing the language or
	// the text of the fence. Rebind only that renderer. A closure can own
	// different actions despite having the same function entry point.
	type renderer = func(*ui.Context, string, string) bool
	bind := func(lang string, render renderer) {
		if lang == "" || lang == "mermaid" || lang == "card" || render == nil {
			return
		}
		code[lang] = func(c *ui.Context, b *markdown.CodeBlockView) {
			if m.list == nil || m.list.mount == nil {
				if !render(c, sessionID, b.Code()) {
					fallback(c, b)
				}
				return
			}
			mount := m.list.mount
			current := ui.NewMemoFunc(func() renderer {
				mount.revision.Get()
				if mount.id != sessionID || m.list.mount != mount {
					return nil
				}
				if session := mount.session; session != nil && !session.ReadOnly {
					if local := session.MarkdownBlocks[lang]; local != nil {
						return local
					}
				}
				return s.MarkdownBlocks[lang]
			}, func(a, b renderer) bool { return reflect.ValueOf(a) == reflect.ValueOf(b) })
			ui.Dynamic(func() {
				if draw := current.Get(); draw == nil || !draw(c, sessionID, b.Code()) {
					fallback(c, b)
				}
			})
		}
	}
	for lang, render := range s.MarkdownBlocks {
		bind(lang, render)
	}
	if m.list != nil && m.list.frame.session != nil && !m.list.frame.session.ReadOnly {
		for lang, render := range m.list.frame.session.MarkdownBlocks {
			bind(lang, render)
		}
	}
	m.options.Code = code
}

// embed builds paragraph i of d as its cards and reports whether it did.
func (s *State) embed(c *ui.Context, d *parser.Document, i int, actions Actions, m *replyMarkup, deliverLinks bool) bool {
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
			} else if deliverLinks && parentKind == parser.Root {
				// Only a completed answer delivers standalone links as cards.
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
