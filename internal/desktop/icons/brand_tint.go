package icons

import (
	"bytes"
	"regexp"
	"strings"
	"sync"

	"github.com/sailry/sailry-harness/internal/desktop/style"
	ailogo "github.com/yldm-tech/ai-logo/mygo"
)

// paintColor is a fill or gradient stop in six-digit hex, as the
// collection's colored marks write their paint.
var paintColor = regexp.MustCompile(`(?i)(?:fill|stop-color)[=:]\s*"?#([0-9a-f]{6})\b`)

// brandTints are the colors found so far by slug, ok false for a brand the
// collection has no colored mark of, so a miss is read once.
var brandTints sync.Map

type brandTint struct {
	color style.Color
	ok    bool
}

// tintOf is the one color a brand's colored mark is painted in, white and
// black aside, as they outline rather than identify a brand. A mark of
// several colors has none: flattened to one ink it would lose itself.
func tintOf(slug string) (style.Color, bool) {
	if found, cached := brandTints.Load(slug); cached {
		t := found.(brandTint)
		return t.color, t.ok
	}
	var t brandTint
	if raw, err := ailogo.Read(slug, ailogo.Color); err == nil {
		only := ""
		for _, m := range paintColor.FindAllSubmatch(raw, -1) {
			switch hex := string(bytes.ToLower(m[1])); {
			case hex == "ffffff" || hex == "000000" || hex == only:
			case only == "":
				only = hex
			default:
				only = "-"
			}
		}
		// A paint this pattern does not read (a named color, a gradient
		// by reference) may be a second color: such a mark stays as it is.
		if only != "" && only != "-" && !bytes.Contains(raw, []byte("url(#")) {
			t = brandTint{style.Hex("#" + only), true}
		}
	}
	brandTints.Store(slug, t)
	return t.color, t.ok
}

// PluginTint is the tile an "ailogo:<slug>" icon name stands on: the
// brand's color as a gradient, top lighter, and the ink its mono mark takes
// there, white unless the color is too light for it. ok is false for a
// name with a variant, which asks for that mark as it is, and for a brand
// without a colored mark of one color.
func PluginTint(name string) (top, bottom, ink style.Color, ok bool) {
	slug, found := strings.CutPrefix(name, "ailogo:")
	if !found {
		return
	}
	slug = strings.ToLower(slug)
	for _, v := range logoVariants {
		if strings.HasSuffix(slug, v.suffix) && logo(strings.TrimSuffix(slug, v.suffix), v.variant) != nil {
			return
		}
	}
	color, ok := tintOf(slug)
	if !ok {
		return
	}
	ink = style.RGB(255, 255, 255)
	if luminance(color) > 0.6 {
		ink = style.Hex("#1f2328")
	}
	return mix(color, style.RGB(255, 255, 255), 0.16), color, ink, true
}

// luminance is a color's relative luminance, 0 black to 1 white.
func luminance(c style.Color) float64 {
	return (0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)) / 255
}

// mix moves a toward b by t.
func mix(a, b style.Color, t float64) style.Color {
	at := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t + 0.5) }
	return style.RGBA(at(a.R, b.R), at(a.G, b.G), at(a.B, b.B), float32(a.A)/255)
}
