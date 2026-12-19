//go:build !mygo1

// Package style keeps native colors usable by packages that still consume
// MyGo's pre-1.0 UI. Remove this file when the last such consumer migrates.
package style

import "github.com/egoist/mygo/ui"

type Color = ui.Color

var Transparent = ui.Transparent

func RGB(r, g, b uint8) Color             { return ui.RGB(r, g, b) }
func RGBA(r, g, b uint8, a float32) Color { return ui.RGBA(r, g, b, a) }
func Hex(value string) Color              { return ui.Hex(value) }
