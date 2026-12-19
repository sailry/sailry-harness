//go:build !mygo1

package theme

import "github.com/egoist/mygo/ui"

func applyLook(c *ui.Context, m Mode, light, dark look) {
	selected := light
	if IsDark(c, m) {
		selected = dark
	}
	c.SetTheme(selected.widget)
	localPictures(c.Root()).bind(selected.palette.Variant, nil)
}

func bindPreview(tile ui.Element, preview *diskBitmap) {
	localPictures(tile).bind(nil, preview)
}

type pictureScopeKey struct{}

func localPictures(el ui.Element) *pictureScope {
	return ui.Local(el, pictureScopeKey{}, func() pictureScope { return pictureScope{} })
}
