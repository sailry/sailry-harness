//go:build mygo1

package conversation

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
)

func (s *State) renderMarkdownCard(
	c *ui.Context,
	b *markdown.CodeBlockView,
	fallback func(*ui.Context, *markdown.CodeBlockView),
	session string,
	openLink func(string),
	resolveEmbed func(dest, label string, image bool) (Embed, bool),
) {
	wrap := ui.Column().Key("markdown-card-wrap").Style(style.Width(style.Fill))
	spec, ok := decodeMarkdownCard(b.Code())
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
	wrap.Children(func() {
		imgURL := safeCardURL(spec.Image)
		if imgURL == "" || resolveEmbed == nil {
			card.Render(c)
			return
		}
		resolve, scope := s.resolveImage, s.contentScope()
		visibleImage(wrap, func() ui.ImageSource {
			embed, ok := resolveEmbed(imgURL, spec.ImageAlt, true)
			if !ok || embed.Image == nil {
				return nil
			}
			img := *embed.Image
			if resolve != nil {
				scope(func() { img = resolve(session, img) })
			}
			return img.Source
		}, func(source ui.ImageSource) {
			current := card
			if source != nil {
				current.Image = source
				current.ImageAlt = spec.ImageAlt
				current.ImageOpen = openURL(imgURL)
			}
			current.Render(c)
		})
	})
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
	session := s.renderSession
	opts.Code["card"] = func(c *ui.Context, b *markdown.CodeBlockView) {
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
			if !r(c, session, b.Code()) {
				fallback(c, b)
			}
		}
	}
}
