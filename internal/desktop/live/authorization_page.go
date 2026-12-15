package live

import (
	"crypto/rand"
	_ "embed"
	"html"
	"strings"

	"github.com/sailry/sailry-harness/internal/desktop/i18n"
)

//go:embed authorization_callback.html
var authorizationHTML string

// Only the desktop knows the outcome of the token exchange. Never include
// provider-supplied callback fields in the page or promise a successful login.
func authorizationPage(locale string, catalog *i18n.Catalog, denied bool) (string, string) {
	heading, description := "authorization_callback_received", "authorization_callback_return"
	state, glyph := "received", "M4 16l8.5 8.5L28 8"
	if denied {
		heading, description = "authorization_callback_cancelled", "authorization_callback_retry"
		state, glyph = "cancel", "M8 8l16 16M24 8L8 24"
	}
	nonce := rand.Text()
	policy := "default-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'; style-src 'nonce-" + nonce + "'; script-src 'nonce-" + nonce + "'"
	text := func(key string) string { return html.EscapeString(catalog.In(locale, key)) }
	page := strings.NewReplacer(
		"{{lang}}", html.EscapeString(i18n.Match(locale)),
		"{{app}}", text("app"),
		"{{heading}}", text(heading),
		"{{description}}", text(description),
		"{{close}}", text("authorization_callback_close"),
		"{{state}}", state, "{{glyph}}", glyph, "{{nonce}}", nonce,
	).Replace(authorizationHTML)
	return page, policy
}
