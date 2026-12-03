package conversation

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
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

const (
	maxMarkdownCardBytes   = 64 * 1024
	maxMarkdownCardRows    = 20
	maxMarkdownCardButtons = 6
	maxMarkdownCardMeta    = 12
	maxMarkdownCardChips   = 12
)

func safeCardURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 {
		return ""
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return ""
		}
	}
	// Reject raw absolute OS paths (Unix /path or Windows C:\path).
	if strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "\\") ||
		(len(raw) >= 3 && ((raw[0] >= 'A' && raw[0] <= 'Z') || (raw[0] >= 'a' && raw[0] <= 'z')) && raw[1] == ':' && (raw[2] == '\\' || raw[2] == '/')) {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil {
		return ""
	}
	switch strings.ToLower(parsed.Scheme) {
	case "javascript", "vbscript", "data", "blob", "filesystem", "about", "file":
		return ""
	}
	return raw
}

func decodeMarkdownCard(raw string) (markdownCardSpec, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxMarkdownCardBytes || raw[0] != '{' {
		return markdownCardSpec{}, false
	}
	var spec markdownCardSpec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		return markdownCardSpec{}, false
	}
	if len(spec.Rows) > maxMarkdownCardRows {
		spec.Rows = spec.Rows[:maxMarkdownCardRows]
	}
	if len(spec.Buttons) > maxMarkdownCardButtons {
		spec.Buttons = spec.Buttons[:maxMarkdownCardButtons]
	}
	if len(spec.Meta) > maxMarkdownCardMeta {
		spec.Meta = spec.Meta[:maxMarkdownCardMeta]
	}
	if len(spec.Chips) > maxMarkdownCardChips {
		spec.Chips = spec.Chips[:maxMarkdownCardChips]
	}
	if strings.TrimSpace(spec.Title) == "" && len(spec.Rows) == 0 && strings.TrimSpace(spec.Description) == "" && strings.TrimSpace(spec.Detail) == "" {
		return markdownCardSpec{}, false
	}
	return spec, true
}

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
