//go:build !mygo1

package conversation

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
)

type cachedMarkdownCard struct {
	raw  string
	spec markdownCardSpec
	ok   bool
}

func decodeCachedMarkdownCard(el ui.Element, raw string) (markdownCardSpec, bool) {
	cache := ui.Local(el, "markdown-card-cache", func() cachedMarkdownCard { return cachedMarkdownCard{} })
	if cache.raw != raw {
		cache.raw = raw
		cache.spec, cache.ok = decodeMarkdownCard(raw)
	}
	return cache.spec, cache.ok
}

func (s *State) renderMarkdownCard(
	c *ui.Context,
	b *markdown.CodeBlockView,
	fallback func(*ui.Context, *markdown.CodeBlockView),
	session string,
	openLink func(string),
	resolveEmbed func(dest, label string, image bool) (Embed, bool),
) {
	wrap := ui.Column(c.Key("markdown-card-wrap")).FillWidth()
	spec, ok := decodeCachedMarkdownCard(wrap, b.Code())
	if !ok {
		wrap.Children(func() { fallback(c, b) })
		return
	}
	detail := strings.TrimSpace(spec.Description)
	if detail == "" {
		detail = strings.TrimSpace(spec.Detail)
	}
	openURL := func(raw string) func() {
		target := safeCardURL(raw)
		if target == "" {
			return nil
		}
		return func() { openLink(target) }
	}
	card := view.ActionCard{
		Code:       strings.TrimSpace(spec.Code),
		Badge:      strings.TrimSpace(spec.Badge),
		Status:     strings.TrimSpace(spec.Status),
		StatusTone: parseCardTone(spec.Tone),
		Title:      strings.TrimSpace(spec.Title),
		Detail:     detail,
		Meta:       spec.Meta,
		Chips:      spec.Chips,
		Open:       openURL(spec.URL),
	}
	if imgURL := safeCardURL(spec.Image); imgURL != "" && resolveEmbed != nil {
		if embed, ok := resolveEmbed(imgURL, spec.ImageAlt, true); ok && embed.Image != nil {
			img := *embed.Image
			if s.resolveImage != nil {
				img = s.resolveImage(session, img)
			}
			if img.Source != nil {
				card.Image = img.Source
				card.ImageAlt = spec.ImageAlt
				card.ImageOpen = openURL(imgURL)
			}
		}
	}
	for _, r := range spec.Rows {
		if strings.TrimSpace(r.Title) == "" && strings.TrimSpace(r.Code) == "" {
			continue
		}
		card.Rows = append(card.Rows, view.CardRow{
			ID:         r.ID,
			Code:       strings.TrimSpace(r.Code),
			Title:      strings.TrimSpace(r.Title),
			Badge:      strings.TrimSpace(r.Badge),
			Status:     strings.TrimSpace(r.Status),
			StatusTone: parseCardTone(r.Tone),
			Open:       openURL(r.URL),
		})
	}
	for _, btn := range spec.Buttons {
		label := strings.TrimSpace(btn.Label)
		if label == "" {
			continue
		}
		run := openURL(btn.URL)
		card.Buttons = append(card.Buttons, view.CardButton{
			Label:    label,
			Primary:  btn.Primary,
			Disabled: run == nil,
			Run:      run,
		})
	}
	wrap.Children(func() { card.Render(c.Key("markdown-card")) })
}

func (s *State) bindDataCards(opts *markdown.Options) {
	if opts == nil {
		return
	}
	if opts.Code == nil {
		opts.Code = make(map[string]func(*ui.Context, *markdown.CodeBlockView))
	}
	fallback := opts.CodeBlock
	if fallback == nil {
		fallback = kit.CodeBlock
	}
	opts.Code["card"] = func(c *ui.Context, b *markdown.CodeBlockView) {
		session := s.renderSession
		var resolve func(dest, label string, image bool) (Embed, bool)
		if s.Embed != nil {
			resolve = func(dest, label string, image bool) (Embed, bool) {
				return s.Embed(session, dest, label, image)
			}
		}
		s.renderMarkdownCard(c, b, fallback, session, func(target string) {
			s.follow(c, session, target)
		}, resolve)
	}
	for lang, render := range s.MarkdownBlocks {
		if lang == "" || lang == "mermaid" || lang == "card" || render == nil {
			continue
		}
		r := render
		opts.Code[lang] = func(c *ui.Context, b *markdown.CodeBlockView) {
			if !r(c, s.renderSession, b.Code()) {
				fallback(c, b)
			}
		}
	}
}
