package kit

import (
	"encoding/json"
	"strings"
)

func stripInlineMarkdown(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	atLineStart := true
	for i := 0; i < len(s); {
		if atLineStart {
			j := i
			for j < len(s) && s[j] == '#' {
				j++
			}
			if j > i && j < len(s) && s[j] == ' ' {
				i = j + 1
				atLineStart = false
				continue
			}
			atLineStart = false
		}
		if s[i] == '\n' {
			b.WriteByte(' ')
			i++
			atLineStart = true
			continue
		}
		// Copy inline code spans verbatim without stripping * or _ inside them.
		if s[i] == '`' {
			if end := strings.IndexByte(s[i+1:], '`'); end >= 0 {
				b.WriteString(s[i+1 : i+1+end])
				i = i + 1 + end + 1
				continue
			}
			i++
			continue
		}
		// Markdown link or image: [label](url) / ![alt](url) with balanced brackets/parens.
		linkStart := i
		if s[i] == '!' && i+1 < len(s) && s[i+1] == '[' {
			linkStart = i + 1
		}
		if s[linkStart] == '[' {
			depth := 0
			closeBracket := -1
			for k := linkStart; k < len(s) && s[k] != '\n'; k++ {
				if s[k] == '[' {
					depth++
				} else if s[k] == ']' {
					depth--
					if depth == 0 {
						closeBracket = k
						break
					}
				}
			}
			if closeBracket > linkStart && closeBracket+1 < len(s) && s[closeBracket+1] == '(' {
				pDepth := 0
				closeParen := -1
				for k := closeBracket + 1; k < len(s) && s[k] != '\n'; k++ {
					if s[k] == '(' {
						pDepth++
					} else if s[k] == ')' {
						pDepth--
						if pDepth == 0 {
							closeParen = k
							break
						}
					}
				}
				if closeParen > closeBracket+1 {
					b.WriteString(stripInlineMarkdown(s[linkStart+1 : closeBracket]))
					i = closeParen + 1
					continue
				}
			}
		}
		if (s[i] == '*' || s[i] == '~') && i+1 < len(s) && s[i+1] == s[i] {
			i += 2
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func extractAskBlockPreview(raw string) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var out []string
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "```") {
			lang := strings.ToLower(strings.TrimSpace(strings.TrimLeft(trimmed, "`")))
			if lang == "sailry-ask" || lang == "sailry-task-ask" {
				end := -1
				for j := i + 1; j < len(lines); j++ {
					if strings.HasPrefix(strings.TrimSpace(lines[j]), "```") {
						end = j
						break
					}
				}
				if end > i {
					var ask struct {
						Question string `json:"question"`
					}
					body := strings.TrimSpace(strings.Join(lines[i+1:end], "\n"))
					if json.Unmarshal([]byte(body), &ask) == nil && strings.TrimSpace(ask.Question) != "" {
						out = append(out, strings.TrimSpace(ask.Question))
					}
					i = end
					continue
				}
			}
		}
		out = append(out, lines[i])
	}
	return strings.Join(out, "\n")
}

// ConversationPreview renders ask blocks as questions and collapses inline
// Markdown into a single readable line for the sidebar and history.
func ConversationPreview(raw string) string {
	s := strings.TrimSpace(stripInlineMarkdown(extractAskBlockPreview(raw)))
	if s == "" {
		return ""
	}
	return strings.Join(strings.Fields(s), " ")
}
