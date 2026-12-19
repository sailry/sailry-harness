package conversation

import (
	"encoding/json"
	"net/url"
	"strings"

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
