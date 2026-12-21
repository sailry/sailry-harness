package theme

import (
	"sync/atomic"
	"weak"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Bundle shares a constant set of attributes across mounts of a control.
// Only the last immutable palette's result is cached. The builder must use
// palette values only, never capture a window or return reactive attributes.
func Bundle(build func(*Palette) style.Attr) func(*ui.Context) style.Attr {
	lookup := PaletteStyle(build)
	return func(c *ui.Context) style.Attr {
		return style.Dynamic(func() style.Attr { return lookup(Of(c)) })
	}
}

// PaletteStyle is the explicit-palette form of Bundle, for static surfaces.
func PaletteStyle(build func(*Palette) style.Attr) func(*Palette) style.Attr {
	type entry struct {
		palette weak.Pointer[Palette]
		attr    style.Attr
	}
	var recent atomic.Pointer[entry]
	return func(p *Palette) style.Attr {
		if x := recent.Load(); x != nil && x.palette.Value() == p {
			return x.attr
		}
		x := &entry{weak.Make(p), build(p)}
		recent.Store(x)
		return x.attr
	}
}
