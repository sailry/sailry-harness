//go:build mygo1

// Package style exposes MyGo's native color types while desktop packages
// move to the style package one at a time. No conversion or copying is needed.
package style

import s "github.com/egoist/mygo/style"

type Color = s.Color

var Transparent = s.Transparent

func RGB(r, g, b uint8) Color             { return s.RGB(r, g, b) }
func RGBA(r, g, b uint8, a float32) Color { return s.RGBA(r, g, b, a) }
func Hex(value string) Color              { return s.Hex(value) }
