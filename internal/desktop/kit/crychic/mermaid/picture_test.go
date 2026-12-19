package mermaid

import (
	"strings"
	"testing"
)

const checkout = "flowchart LR\n  accTitle: Cart & checkout\n  Cart --> Pay"

func TestPicture(t *testing.T) {
	if labelWidth("Cart", "", 14, 0) <= 0 {
		t.Fatal("missing label width")
	}
	for _, text := range []string{
		"flowchart LR\n  Cart -->", "no such diagram",
		"flowchart LR\n  A --> B\n  style A fill:var(--pele-bg)",
		"flowchart LR\n  A --> B\n  style A fill:VAR( --_secret)",
		"flowchart LR\n  A --> B\n  %% " + strings.Repeat("x", 50001),
	} {
		if picture(layoutKey{source: text, size: 14}) != nil {
			t.Errorf("accepted invalid or reserved diagram: %.80q", text)
		}
	}
	for _, tc := range []struct {
		source, title string
		titled        bool
	}{
		{checkout, "Cart & checkout", false},
		{"---\ntitle: Visible heading\n---\nflowchart LR\n  Cart --> Pay", "", true},
		{"sequenceDiagram\n  Alice->>Bob: hello", "", false},
		{"pie\n  \"x\": 2\n  \"y\": 1", "", false},
	} {
		p := picture(layoutKey{source: tc.source, size: 14})
		if p == nil || p.Width <= 0 || p.Height <= 0 || p.Title != tc.title || p.Titled != tc.titled || p.Kind == "" {
			t.Errorf("metadata for %q: %+v", tc.source, p)
		}
	}
}
