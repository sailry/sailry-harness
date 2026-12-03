package icons

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

// sailryLogo is the application icon's ribbon (assets/branding/sailry-windows.svg).
//
//go:embed sailry-logo.svg
var sailryLogo []byte

// Logo is a product's logo in its own colors for ui.Image: source parsed as
// SVG, or Sailry's ribbon when source is empty or not an SVG.
func Logo(source []byte) *ui.SVG {
	if len(source) > 0 {
		if logo, err := ui.ParseSVG(source); err == nil {
			return logo
		}
	}
	logo, err := ui.ParseSVG(sailryLogo)
	if err != nil {
		panic(err)
	}
	return logo
}
