package conversation

import (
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
		"rows": [{"code": "#T-2", "title": "Focus audit", "url": "sailry-task://2"}],
		"buttons": [{"label": "Open", "url": "sailry-task://5", "primary": true}]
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
	if safeCardURL("sailry-task://5") != "sailry-task://5" {
		t.Fatal("custom sailry-task scheme should be allowed")
	}
}
