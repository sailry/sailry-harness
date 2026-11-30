package conversation

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
)

type markdownCardSpec struct {
	Title       string                `json:"title"`
	Code        string                `json:"code"`
	Badge       string                `json:"badge"`
	Status      string                `json:"status"`
	Tone        string                `json:"tone"`
	Description string                `json:"description"`
	Detail      string                `json:"detail"`
	Image       string                `json:"image"`
	ImageAlt    string                `json:"image_alt"`
	URL         string                `json:"url"`
	Meta        []string              `json:"meta"`
	Chips       []string              `json:"chips"`
	Rows        []markdownCardRowSpec `json:"rows"`
	Buttons     []markdownCardBtnSpec `json:"buttons"`
}

type markdownCardRowSpec struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Title  string `json:"title"`
	Badge  string `json:"badge"`
	Status string `json:"status"`
	Tone   string `json:"tone"`
	URL    string `json:"url"`
}

type markdownCardBtnSpec struct {
	Label   string `json:"label"`
	URL     string `json:"url"`
	Primary bool   `json:"primary"`
}

func parseCardTone(raw string) view.CardTone {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "info", "primary":
		return view.CardToneInfo
	case "success", "done", "ok":
		return view.CardToneSuccess
	case "warning", "warn", "pending":
		return view.CardToneWarning
	case "danger", "error", "failed":
		return view.CardToneDanger
	default:
		return view.CardToneNeutral
	}
}

func safeCardURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	switch strings.ToLower(parsed.Scheme) {
	case "javascript", "vbscript", "data", "blob", "filesystem", "about":
		return ""
	}
	return raw
}

func decodeMarkdownCard(raw string) (markdownCardSpec, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw[0] != '{' {
		return markdownCardSpec{}, false
	}
	var spec markdownCardSpec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		return markdownCardSpec{}, false
	}
	if strings.TrimSpace(spec.Title) == "" && len(spec.Rows) == 0 && strings.TrimSpace(spec.Description) == "" && strings.TrimSpace(spec.Detail) == "" {
		return markdownCardSpec{}, false
	}
	return spec, true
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
		spec, ok := decodeMarkdownCard(b.Code())
		if !ok {
			fallback(c, b)
			return
		}
		detail := strings.TrimSpace(spec.Description)
		if detail == "" {
			detail = strings.TrimSpace(spec.Detail)
		}
		session := s.renderSession
		openURL := func(raw string) func() {
			target := safeCardURL(raw)
			if target == "" {
				return nil
			}
			return func() { s.follow(c, session, target) }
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
		if imgURL := safeCardURL(spec.Image); imgURL != "" && s.Embed != nil {
			if embed, ok := s.Embed(session, imgURL, spec.ImageAlt, true); ok && embed.Image != nil {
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
		card.Render(c.Key("markdown-card"))
	}
	for lang, render := range s.MarkdownBlocks {
		if lang == "" || lang == "mermaid" || lang == "card" || render == nil {
			continue
		}
		r := render
		opts.Code[lang] = func(c *ui.Context, b *markdown.CodeBlockView) {
			if !r(c, b.Code()) {
				fallback(c, b)
			}
		}
	}
}
