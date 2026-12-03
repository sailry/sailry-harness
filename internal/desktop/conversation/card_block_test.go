package conversation

import (
	"strings"
	"testing"
)

func TestDecodeMarkdownCard(t *testing.T) {
	spec, ok := decodeMarkdownCard(`{
		"title": "Release checklist",
		"code": "#T-5",
		"badge": "Beacon Docs",
		"status": "In review",
		"tone": "info",
		"description": "Signed build ready.",
		"rows": [{"code": "#T-2", "title": "Focus audit", "url": "example-product://2"}],
		"buttons": [{"label": "Open", "url": "example-product://5", "primary": true}]
	}`)
	if !ok {
		t.Fatal("expected valid card spec")
	}
	if spec.Title != "Release checklist" || spec.Code != "#T-5" || len(spec.Rows) != 1 || len(spec.Buttons) != 1 {
		t.Fatalf("unexpected spec: %+v", spec)
	}
	if _, ok := decodeMarkdownCard(`{"title": "incomplete`); ok {
		t.Fatal("malformed/streaming JSON must fall back to code block")
	}
	if _, ok := decodeMarkdownCard(`{}`); ok {
		t.Fatal("empty card object must fall back to code block")
	}
	if safeCardURL("javascript:alert(1)") != "" {
		t.Fatal("javascript URL must be rejected")
	}
	for _, bad := range []string{
		"file:///etc/passwd",
		"/etc/passwd",
		`C:\Windows\System32`,
		"https://user:pass@example.com/secret",
		"https://example.com/\nfoo",
	} {
		if safeCardURL(bad) != "" {
			t.Fatalf("unsafe card URL %q must be rejected", bad)
		}
	}
	if safeCardURL("example-product://5") != "example-product://5" {
		t.Fatal("registered product scheme should be allowed")
	}
	oversized := `{"title":"` + strings.Repeat("a", maxMarkdownCardBytes) + `"}`
	if _, ok := decodeMarkdownCard(oversized); ok {
		t.Fatal("oversized card JSON must be rejected")
	}
}
