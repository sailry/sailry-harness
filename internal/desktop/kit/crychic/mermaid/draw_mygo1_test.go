//go:build mygo1

package mermaid

import (
	"image/color"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestNativeSVG(t *testing.T) {
	for _, source := range []string{
		"flowchart LR\n subgraph Group\n A --> B\n end\n click A \"https://example.org/\"",
		"flowchart LR\n A@{ img: \"https://example.org/logo.png\", label: \"Logo\", w: 60, h: 60 } --> B",
		"sequenceDiagram\n Alice->>Bob: hello\n Bob-->>Alice: hi",
		"pie\n \"x\": 2\n \"y\": 1",
		"classDiagram\n Animal <|-- Duck",
		"stateDiagram-v2\n [*] --> Ready",
	} {
		p := picture(layoutKey{source: source, size: 14})
		if p == nil || strings.Contains(p.svg, "https://example.org/") {
			t.Fatalf("invalid or interactive diagram: %q", source)
		}
		for _, theme := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
			img := p.vector(theme)
			if img == nil || len(img.Unsupported()) != 0 || img != p.vector(theme) {
				t.Fatalf("missing, unsupported or uncached vector for %q", source)
			}
			if w, h := img.Size(); w != p.Width || h != p.Height {
				t.Fatalf("%q: vector %vx%v, metadata %+v", source, w, h, p.Picture)
			}
			pixels := img.Image(200, 120, color.Black)
			painted := false
			for i := 3; i < len(pixels.Pix); i += 4 {
				if pixels.Pix[i] > 0 {
					painted = true
					break
				}
			}
			if !painted {
				t.Fatalf("empty diagram: %q", source)
			}
		}
	}
}
