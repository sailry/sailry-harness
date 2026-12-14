package exporter

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/identity"
)

func TestProductExportBranding(t *testing.T) {
	official := identity.DefaultDesktop()
	if md := exportFooter(official, Markdown); md != "\n---\n\n[Sailry](https://sailry.dev)\n" {
		t.Fatal(md)
	}
	official.Name = "Example Desktop"
	if s := exportFooter(official, PNG); strings.Count(s, "data:image/svg+xml;base64,") != 2 || !strings.Contains(s, "Example Desktop") || !strings.Contains(s, "https://sailry.dev") {
		t.Fatal("official site lost its QR code, mark or product name")
	}
	custom := identity.Desktop{Name: "A <B> & [C]", Website: "https://example.org/a(b)?x=1&y=2", WelcomeLogo: []byte("<svg/>")}
	html := exportFooter(custom, HTML)
	if !strings.Contains(html, "A &lt;B&gt; &amp; [C]") || !strings.Contains(html, "?x=1&amp;y=2") || !strings.Contains(html, base64.StdEncoding.EncodeToString(custom.WelcomeLogo)) || strings.Count(html, "data:image/svg+xml;base64,") != 1 || strings.Contains(html, "sailry.dev") {
		t.Fatal(html)
	}
	if md := exportFooter(custom, Markdown); !strings.Contains(md, `[A &lt;B&gt; & \[C\]](https://example.org/a%28b%29?x=1&y=2)`) {
		t.Fatal(md)
	}
	custom.Website = "javascript:alert(1)"
	if html := exportFooter(custom, HTML); strings.Contains(html, "href=") {
		t.Fatal(html)
	}
	custom.HideBranding = true
	for _, format := range []Format{Markdown, HTML, PNG} {
		if s := exportFooter(custom, format); s != "" {
			t.Fatal(s)
		}
	}
}
