//go:build ignore

// Run from the repository root after exporting the OneWorks portraits.
package main

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

func main() {
	const dir = "tools/avatars/comparison"
	svg, err := os.ReadFile(filepath.Join(dir, "fox.svg"))
	must(err)
	vector, err := ui.ParseSVG(svg)
	must(err)
	raster, err := os.ReadFile("internal/desktop/kit/avatars/ow-fox-orange.png")
	must(err)
	bitmap, err := ui.DecodeBitmap(raster)
	must(err)
	for name, source := range map[string]ui.ImageSource{"mygo-svg.png": vector, "mygo-png.png": bitmap} {
		t := ui.NewTesterWith(func(c *ui.Context) {
			ui.Box(c).Size(256, 256).Background(ui.Hex("#f4f3f0")).Children(func() {
				ui.Image(c, source).Fill().Fit(ui.Contain)
			})
		}, 256, 256, ui.TesterOptions{})
		t.Frame()
		f, err := os.Create(filepath.Join(dir, name))
		must(err)
		err = png.Encode(f, t.Image())
		must(f.Close())
		must(err)
	}
	fmt.Printf("SVG features left out by MyGo: %v\n", vector.Unsupported())
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
