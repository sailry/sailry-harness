package preferences

import (
	"strings"
	"unicode"
)

// WelcomeCard describes one of the four themed shortcuts. Set exactly one
// action. Navigate names a registered Desktop page or its page#subview.
// Product defaults may use assembly translation keys for copy and prompts.
// User overrides contain literal text.
type WelcomeCard struct {
	Title      string `json:"title"`
	Detail     string `json:"detail,omitempty"`
	FillPrompt string `json:"fill_prompt,omitempty"`
	Navigate   string `json:"navigate,omitempty"`
}

const WelcomeCardCount = 4

func (card WelcomeCard) Valid() bool {
	if strings.TrimSpace(card.Title) == "" || (card.FillPrompt == "") == (card.Navigate == "") {
		return false
	}
	if card.Navigate != "" {
		page, subview, nested := strings.Cut(card.Navigate, "#")
		return page != "" && (!nested || subview != "") && !strings.ContainsAny(subview, "#") &&
			!strings.ContainsFunc(card.Navigate, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
	}
	return strings.TrimSpace(card.FillPrompt) != ""
}
