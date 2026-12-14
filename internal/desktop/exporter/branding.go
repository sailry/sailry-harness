package exporter

import (
	"encoding/base64"
	"html"
	"net/url"
	"strings"

	"github.com/sailry/sailry-harness/internal/identity"
)

// A custom product may have a name without a website. Only the official
// website has a matching built-in QR code.
func exportFooter(product identity.Desktop, format Format) string {
	name := strings.Join(strings.Fields(product.Name), " ")
	if product.HideBranding || name == "" {
		return ""
	}
	website, label := "", ""
	if u, err := url.Parse(strings.TrimSpace(product.Website)); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil {
		website = u.String()
		label = strings.TrimPrefix(website, u.Scheme+"://")
	}
	if format == Markdown {
		text := strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`, "*", `\*`, "_", `\_`, "<", "&lt;", ">", "&gt;", "`", "\\`").Replace(name)
		if website != "" {
			text = "[" + text + "](" + strings.NewReplacer("(", "%28", ")", "%29").Replace(website) + ")"
		}
		return "\n---\n\n" + text + "\n"
	}
	var mark, link, code string
	logo := product.WelcomeLogo
	if website == identity.OfficialWebsite {
		if len(logo) == 0 {
			logo, _ = resources.ReadFile("assets/sailry-mark.svg")
		}
		qr, _ := resources.ReadFile("assets/sailry-site-qr.svg")
		code = `<img alt="` + html.EscapeString(website) + `" width="112" height="112" style="background:#fff" src="data:image/svg+xml;base64,` + base64.StdEncoding.EncodeToString(qr) + `">`
	}
	if len(logo) != 0 {
		mark = `<img alt="` + html.EscapeString(name) + `" width="60" height="60" src="data:image/svg+xml;base64,` + base64.StdEncoding.EncodeToString(logo) + `">`
	}
	if website != "" {
		link = `<br><a href="` + html.EscapeString(website) + `" style="color:#596273;text-decoration:none">` + html.EscapeString(label) + `</a>`
	}
	return `<footer style="margin-top:40px;padding:28px;background:#f3f4f6;display:flex;align-items:center;gap:18px">` + mark + `<div style="flex:1"><strong style="font-size:24px">` + html.EscapeString(name) + `</strong>` + link + `</div>` + code + `</footer>`
}
