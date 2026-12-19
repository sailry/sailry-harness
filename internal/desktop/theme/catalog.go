package theme

import (
	_ "embed"
	"github.com/egoist/mygo/ui"
	"strings"
)

//go:embed coast.svg
var coast string

// Coast keeps the gradients, distant ridges and foreground of a scene together.
type Coast struct {
	Base, Zenith, Sky, Sunset, Glint, Far, Ridge, Hill, Depth, Fore string
}

func (a Coast) Artwork() *ui.SVG {
	colors := strings.NewReplacer("var(--zenith)", a.Zenith, "var(--sky)", a.Sky, "var(--sunset)", a.Sunset,
		"var(--glint)", a.Glint, "var(--far)", a.Far, "var(--ridge)", a.Ridge, "var(--hill)", a.Hill, "var(--depth)", a.Depth, "var(--fore)", a.Fore)
	return ui.MustParseSVG([]byte(colors.Replace(coast)))
}

func (p *Palette) CatalogCoast(scene string) Coast {
	switch scene {
	case "teams", "plugins":
		if p.Dark {
			return Coast{"#252239", "#201c3c", "#655396", "#ffad99", "#bd96ce", "#956797", "#6b5389", "#403468", "#241f41", "#16162f"}
		}
		return Coast{"#eee9fe", "#b0aeef", "#ffd6d3", "#fff3dd", "#ecd2e4", "#9f9aca", "#807ab6", "#645d95", "#4d4778", "#363462"}
	case "market", "connectors", "skills":
		if p.Dark {
			return Coast{"#102931", "#0a1d33", "#24636b", "#ffd996", "#83c8b7", "#498e89", "#326765", "#174752", "#0b303c", "#071b2e"}
		}
		return Coast{"#def4ef", "#82ccd5", "#afe7df", "#ffefc9", "#c2f5e8", "#7cbab5", "#579799", "#346c77", "#204858", "#15324a"}
	case "memory":
		if p.Dark {
			return Coast{"#30212e", "#372137", "#a7586e", "#ffd191", "#ee9a8a", "#ad6068", "#87495f", "#5e3653", "#34273f", "#211931"}
		}
		return Coast{"#fff0e6", "#eda693", "#ffd3b1", "#ffefd2", "#ffe4c5", "#c49194", "#b07179", "#884f65", "#653f56", "#42283f"}
	default:
		if p.Dark {
			return Coast{"#192537", "#0d203e", "#245293", "#7ec6ed", "#4987be", "#487eaf", "#305f94", "#1d4072", "#102444", "#0e1b33"}
		}
		return Coast{"#e4effb", "#83b9e4", "#cceafa", "#fff2d1", "#a7ddf5", "#89b8d2", "#6394bd", "#406d96", "#285179", "#223e61"}
	}
}
