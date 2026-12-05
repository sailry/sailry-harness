package botnode

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var (
	imInternalLinkRe = regexp.MustCompile(`\[([^\]]+)\]\((sailry(?:-[a-z0-9]+)?:[^)\s]+)\)`)
	imHTTPLinkRe     = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)\s]+)\)`)
	imBoldRe         = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	imHeadingRe      = regexp.MustCompile(`(?m)^#{1,6}\s+`)
	imMultiBlankRe   = regexp.MustCompile(`\n{3,}`)
)

// FormatIMPlainText converts Desktop-oriented Markdown replies (internal
// sailry*:// links, HTTP links, headings, bold, and ```card JSON blocks) into
// clean plain text suitable for external IM channels.
func FormatIMPlainText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	text = replaceIMFencedBlocks(text)
	text = imInternalLinkRe.ReplaceAllString(text, "$1")
	text = imHTTPLinkRe.ReplaceAllStringFunc(text, func(match string) string {
		parts := imHTTPLinkRe.FindStringSubmatch(match)
		if len(parts) != 3 {
			return match
		}
		label := strings.TrimSpace(parts[1])
		href := strings.TrimSpace(parts[2])
		if label == "" || label == href {
			return href
		}
		return label + " (" + href + ")"
	})
	text = imBoldRe.ReplaceAllString(text, "$1")
	text = imHeadingRe.ReplaceAllString(text, "")
	text = imMultiBlankRe.ReplaceAllString(text, "\n\n")
	return strings.TrimSpace(text)
}

func replaceIMFencedBlocks(text string) string {
	lines := strings.Split(text, "\n")
	var out []string
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(trimmed, "```") {
			out = append(out, lines[i])
			continue
		}
		lang := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(trimmed, "```")))
		end := -1
		for j := i + 1; j < len(lines); j++ {
			if strings.HasPrefix(strings.TrimSpace(lines[j]), "```") {
				end = j
				break
			}
		}
		if end < 0 {
			out = append(out, lines[i])
			continue
		}
		body := strings.Join(lines[i+1:end], "\n")
		switch lang {
		case "card":
			if rendered := renderIMCardBlock(body); rendered != "" {
				out = append(out, rendered)
			}
		case "sailry-ask", "sailry-task-ask":
			if rendered := renderIMAskBlock(body); rendered != "" {
				out = append(out, rendered)
			}
		default:
			out = append(out, lines[i:end+1]...)
		}
		i = end
	}
	return strings.Join(out, "\n")
}

func renderIMCardBlock(raw string) string {
	var card struct {
		Title   string `json:"title"`
		Summary string `json:"summary"`
		Detail  string `json:"detail"`
		Rows    []struct {
			Code   string `json:"code"`
			Title  string `json:"title"`
			Status string `json:"status"`
		} `json:"rows"`
		Items []struct {
			Title  string `json:"title"`
			Status string `json:"status"`
		} `json:"items"`
	}
	if json.Unmarshal([]byte(raw), &card) != nil {
		return strings.TrimSpace(raw)
	}
	var lines []string
	if title := strings.TrimSpace(card.Title); title != "" {
		lines = append(lines, title)
	}
	if summary := strings.TrimSpace(card.Summary); summary != "" {
		lines = append(lines, summary)
	} else if detail := strings.TrimSpace(card.Detail); detail != "" {
		lines = append(lines, detail)
	}
	for _, r := range card.Rows {
		parts := []string{}
		if c := strings.TrimSpace(r.Code); c != "" {
			parts = append(parts, c)
		}
		if st := strings.TrimSpace(r.Status); st != "" {
			parts = append(parts, "["+st+"]")
		}
		if t := strings.TrimSpace(r.Title); t != "" {
			parts = append(parts, t)
		}
		if len(parts) > 0 {
			lines = append(lines, "• "+strings.Join(parts, " "))
		}
	}
	for _, it := range card.Items {
		parts := []string{}
		if st := strings.TrimSpace(it.Status); st != "" {
			parts = append(parts, "["+st+"]")
		}
		if t := strings.TrimSpace(it.Title); t != "" {
			parts = append(parts, t)
		}
		if len(parts) > 0 {
			lines = append(lines, "• "+strings.Join(parts, " "))
		}
	}
	return strings.Join(lines, "\n")
}

func renderIMAskBlock(raw string) string {
	var ask struct {
		Question string   `json:"question"`
		Options  []string `json:"options"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(raw)), &ask) != nil {
		return strings.TrimSpace(raw)
	}
	var lines []string
	if q := strings.TrimSpace(ask.Question); q != "" {
		lines = append(lines, q)
	}
	n := 0
	for _, opt := range ask.Options {
		if clean := strings.TrimSpace(opt); clean != "" {
			n++
			lines = append(lines, fmt.Sprintf("%d. %s", n, clean))
		}
	}
	return strings.Join(lines, "\n")
}
