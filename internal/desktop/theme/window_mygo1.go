//go:build mygo1

package theme

import "github.com/egoist/mygo/ui"

func applyLook(c *ui.Context, m Mode, light, dark look) {
	switch m {
	case Light:
		c.SetTheme(light.widget)
	case Dark:
		c.SetTheme(dark.widget)
	default:
		c.SetThemes(light.widget, dark.widget)
	}
	if light.palette.Variant == nil && dark.palette.Variant == nil {
		return
	}
	// Keep one scope across system appearance changes so pictures shared
	// between the two variants stay loaded until the window goes away.
	var s pictureScope
	ui.OnCleanup(func() { s.Close() })
	ui.Watch(func() *Variant { return Of(c).Variant }, func(v, _ *Variant) {
		s.bind(v, nil)
	})
}

func bindPreview(_ ui.Element, preview *diskBitmap) {
	if preview == nil {
		return
	}
	// The tile's branch or row owns this binding, not the entire window.
	var s pictureScope
	s.bind(nil, preview)
	ui.OnCleanup(func() { s.Close() })
}
