// BeamAvatar and BauhausAvatar port the beam and bauhaus variants of Boring
// Avatars (github.com/boringdesigners/boring-avatars src/lib/utilities.ts,
// src/lib/components/avatar-beam.tsx and avatar-bauhaus.tsx):
//
// MIT License
//
// Copyright (c) 2021 boringdesigners
//
// Permission is hereby granted, free of charge, to any person obtaining a
// copy of this software and associated documentation files (the
// "Software"), to deal in the Software without restriction, including
// without limitation the rights to use, copy, modify, merge, publish,
// distribute, sublicense, and/or sell copies of the Software, and to
// permit persons to whom the Software is furnished to do so, subject to
// the following conditions:
//
// The above copyright notice and this permission notice shall be included
// in all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS
// OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF
// MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT.
// IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY
// CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT,
// TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE
// SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.
//
// Changes: the shapes, numbers and hash are the source's; the colors are
// the theme's identicon palette for the mode instead of a caller's list,
// the face ink is the palette's foreground or background by the source's
// YIQ contrast rule instead of black or white, and the round mask is the
// element's clip instead of an SVG mask.

package kit

import (
	"container/list"
	"fmt"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/memory"
)

// boringHash is the source's hashCode: a 32-bit string hash of the name's
// UTF-16 code units, made positive.
func boringHash(name string) int64 {
	var h int32
	for _, unit := range utf16.Encode([]rune(name)) {
		h = (h << 5) - h + int32(unit)
	}
	n := int64(h)
	if n < 0 {
		n = -n
	}
	return n
}

// boringDigit is the source's getDigit: the decimal digit at place ntn.
func boringDigit(n int64, ntn int) int64 {
	for range ntn {
		n /= 10
	}
	return n % 10
}

// boringEven is the source's getBoolean: whether that digit is even.
func boringEven(n int64, ntn int) bool { return boringDigit(n, ntn)%2 == 0 }

// boringUnit is the source's getUnit: n modulo span, negated when index is
// set and the digit at index is even.
func boringUnit(n, span int64, index int) float64 {
	value := float64(n % span)
	if index != 0 && boringEven(n, index) {
		return -value
	}
	return value
}

var (
	boringDarkPalette       [len(theme.Identicon)]string
	boringLightPalette      [len(theme.Identicon)]string
	boringMutedDarkPalette  [len(theme.Identicon)]string
	boringMutedLightPalette [len(theme.Identicon)]string
	boringDarkLightYIQ      [len(theme.Identicon)]bool
	boringLightLightYIQ     [len(theme.Identicon)]bool
)

func grayscaleColor(c ui.Color) ui.Color {
	y := uint8((int(c.R)*299 + int(c.G)*587 + int(c.B)*114) / 1000)
	return ui.Color{R: y, G: y, B: y, A: c.A}
}

func init() {
	for i, pair := range theme.Identicon {
		boringDarkPalette[i] = svgHex(pair[0])
		boringLightPalette[i] = svgHex(pair[1])
		boringMutedDarkPalette[i] = svgHex(grayscaleColor(pair[0]))
		boringMutedLightPalette[i] = svgHex(grayscaleColor(pair[1]))
		boringDarkLightYIQ[i] = yiqLight(pair[0])
		boringLightLightYIQ[i] = yiqLight(pair[1])
	}
	memory.Default().Register("desktop/boring-avatars", trimBoringCache)
}

func yiqLight(c ui.Color) bool {
	return (int(c.R)*299+int(c.G)*587+int(c.B)*114)/1000 >= 128
}

// boringColors returns the theme's precomputed identicon hex palette for dark/light mode.
func boringColors(dark bool) []string {
	if dark {
		return boringDarkPalette[:]
	}
	return boringLightPalette[:]
}

func boringMutedColors(dark bool) []string {
	if dark {
		return boringMutedDarkPalette[:]
	}
	return boringMutedLightPalette[:]
}

func svgHex(c ui.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

func svgRGBHex(c [3]uint8) string { return fmt.Sprintf("#%02x%02x%02x", c[0], c[1], c[2]) }

func svgNum(v float64) string { return fmt.Sprintf("%g", v) }

// beamSVG is the source's beam avatar: a face on a tilted body over a
// background, all picked by the name's hash.
func beamSVG(name string, colors []string, ink func(string) string) string {
	const size = 36
	n := boringHash(name)
	pick := func(i int64) string { return colors[i%int64(len(colors))] }
	shift := func(v float64) float64 {
		if v < 5 {
			return v + size/9.0
		}
		return v
	}
	wrapper := pick(n)
	tx, ty := shift(boringUnit(n, 10, 1)), shift(boringUnit(n, 10, 2))
	faceX, faceY := boringUnit(n, 8, 1), boringUnit(n, 7, 2)
	if tx > size/6.0 {
		faceX = tx / 2
	}
	if ty > size/6.0 {
		faceY = ty / 2
	}
	rx := float64(size) / 6
	if boringEven(n, 1) {
		rx = size
	}
	face, eye, mouth := ink(wrapper), boringUnit(n, 5, 0), boringUnit(n, 3, 0)
	var s strings.Builder
	fmt.Fprintf(&s, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" fill="none">`, size, size)
	fmt.Fprintf(&s, `<rect width="%d" height="%d" fill="%s"/>`, size, size, pick(n+13))
	fmt.Fprintf(&s, `<rect width="%d" height="%d" rx="%s" fill="%s" transform="translate(%s %s) rotate(%s %d %d) scale(%s)"/>`,
		size, size, svgNum(rx), wrapper, svgNum(tx), svgNum(ty), svgNum(boringUnit(n, 360, 0)), size/2, size/2, svgNum(1+boringUnit(n, size/12, 0)/10))
	fmt.Fprintf(&s, `<g transform="translate(%s %s) rotate(%s %d %d)">`, svgNum(faceX), svgNum(faceY), svgNum(boringUnit(n, 10, 3)), size/2, size/2)
	if boringEven(n, 2) {
		fmt.Fprintf(&s, `<path d="M15 %sc2 1 4 1 6 0" stroke="%s" fill="none" stroke-linecap="round"/>`, svgNum(19+mouth), face)
	} else {
		fmt.Fprintf(&s, `<path d="M13,%s a1,0.75 0 0,0 10,0" fill="%s"/>`, svgNum(19+mouth), face)
	}
	fmt.Fprintf(&s, `<rect x="%s" y="14" width="1.5" height="2" rx="1" fill="%s"/>`, svgNum(14-eye), face)
	fmt.Fprintf(&s, `<rect x="%s" y="14" width="1.5" height="2" rx="1" fill="%s"/>`, svgNum(20+eye), face)
	s.WriteString(`</g></svg>`)
	return s.String()
}

// bauhausSVG is the source's bauhaus avatar: a bar, a disc and a line over
// a field, each placed and turned by the name's hash.
func bauhausSVG(name string, colors []string) string {
	const size = 80
	n := boringHash(name)
	type element struct {
		color          string
		tx, ty, rotate float64
	}
	var el [4]element
	for i := range el {
		m := n * int64(i+1)
		span := int64(size/2 - (i + 17))
		el[i] = element{colors[(n+int64(i))%int64(len(colors))], boringUnit(m, span, 1), boringUnit(m, span, 2), boringUnit(m, 360, 0)}
	}
	height := size / 8
	if boringEven(n, 2) {
		height = size
	}
	var s strings.Builder
	fmt.Fprintf(&s, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" fill="none">`, size, size)
	fmt.Fprintf(&s, `<rect width="%d" height="%d" fill="%s"/>`, size, size, el[0].color)
	fmt.Fprintf(&s, `<rect x="%d" y="%d" width="%d" height="%d" fill="%s" transform="translate(%s %s) rotate(%s %d %d)"/>`,
		(size-60)/2, (size-20)/2, size, height, el[1].color, svgNum(el[1].tx), svgNum(el[1].ty), svgNum(el[1].rotate), size/2, size/2)
	fmt.Fprintf(&s, `<circle cx="%d" cy="%d" r="%d" fill="%s" transform="translate(%s %s)"/>`,
		size/2, size/2, size/5, el[2].color, svgNum(el[2].tx), svgNum(el[2].ty))
	fmt.Fprintf(&s, `<line x1="0" y1="%d" x2="%d" y2="%d" stroke-width="2" stroke="%s" transform="translate(%s %s) rotate(%s %d %d)"/>`,
		size/2, size, size/2, el[3].color, svgNum(el[3].tx), svgNum(el[3].ty), svgNum(el[3].rotate), size/2, size/2)
	s.WriteString(`</svg>`)
	return s.String()
}

const (
	boringKindBeam uint8 = iota
	boringKindBauhaus
	boringKindBauhausMuted
	boringCacheLimit = 256
)

type boringCacheKey struct {
	kind uint8
	seed string
	dark bool
	fg   [3]uint8
	bg   [3]uint8
}

type boringCacheEntry struct {
	key     boringCacheKey
	picture *ui.SVG
}

var boringCache = struct {
	mu    sync.Mutex
	order *list.List
	items map[boringCacheKey]*list.Element
}{
	order: list.New(),
	items: make(map[boringCacheKey]*list.Element),
}

func trimBoringCache(level memory.Level) {
	boringCache.mu.Lock()
	defer boringCache.mu.Unlock()
	if level == memory.Pressure {
		boringCache.order.Init()
		clear(boringCache.items)
		return
	}
	target := boringCacheLimit / 2
	for boringCache.order.Len() > target {
		oldest := boringCache.order.Back()
		if oldest == nil {
			break
		}
		entry := boringCache.order.Remove(oldest).(boringCacheEntry)
		delete(boringCache.items, entry.key)
	}
}

func cachedBoringPicture(key boringCacheKey, build func() string) *ui.SVG {
	boringCache.mu.Lock()
	if elem, ok := boringCache.items[key]; ok {
		boringCache.order.MoveToFront(elem)
		pic := elem.Value.(boringCacheEntry).picture
		boringCache.mu.Unlock()
		return pic
	}
	boringCache.mu.Unlock()

	pic := ui.MustParseSVG([]byte(build()))

	boringCache.mu.Lock()
	defer boringCache.mu.Unlock()
	if elem, ok := boringCache.items[key]; ok {
		boringCache.order.MoveToFront(elem)
		return elem.Value.(boringCacheEntry).picture
	}
	for boringCache.order.Len() >= boringCacheLimit {
		oldest := boringCache.order.Back()
		if oldest == nil {
			break
		}
		entry := boringCache.order.Remove(oldest).(boringCacheEntry)
		delete(boringCache.items, entry.key)
	}
	elem := boringCache.order.PushFront(boringCacheEntry{key: key, picture: pic})
	boringCache.items[key] = elem
	return pic
}

func paletteInkRGB(c ui.Color) [3]uint8 {
	o := Opaque(c)
	return [3]uint8{o.R, o.G, o.B}
}

// boringTile clips a full-bleed avatar picture to a circle of size.
func boringTile(c *ui.Context, key boringCacheKey, build func() string, size float32) ui.Element {
	return ui.Box(c).Size(size, size).Shrink(0).Radius(size / 2).Clip().Children(func() {
		ui.Image(c, cachedBoringPicture(key, build)).Fill().Fit(ui.Contain)
	})
}

// BeamAvatar is a role's generated face (Boring Avatars' beam) for its ID,
// in the theme's identicon colors.
func BeamAvatar(c *ui.Context, id string, size float32) ui.Element {
	p := theme.Of(c)
	key := boringCacheKey{kind: boringKindBeam, seed: id, dark: p.Dark, fg: paletteInkRGB(p.Foreground), bg: paletteInkRGB(p.Background)}
	return boringTile(c, key, func() string {
		yiq := &boringLightLightYIQ
		if p.Dark {
			yiq = &boringDarkLightYIQ
		}
		darkHex, lightHex := svgRGBHex(key.bg), svgRGBHex(key.fg)
		if !p.Dark {
			darkHex, lightHex = lightHex, darkHex
		}
		colors := boringColors(p.Dark)
		n := boringHash(id)
		wrapperSlot := int(n % int64(len(colors)))
		faceHex := lightHex
		if yiq[wrapperSlot] {
			faceHex = darkHex
		}
		return beamSVG(id, colors, func(string) string { return faceHex })
	}, size)
}

// BauhausAvatar is a team's generated mark (Boring Avatars' bauhaus) for
// its ID, in the theme's identicon colors.
func BauhausAvatar(c *ui.Context, id string, size float32) ui.Element {
	dark := theme.Of(c).Dark
	key := boringCacheKey{kind: boringKindBauhaus, seed: id, dark: dark}
	return boringTile(c, key, func() string {
		return bauhausSVG(id, boringColors(dark))
	}, size)
}

// BauhausAvatarMuted renders BauhausAvatar in neutral grayscale for inactive
// subagents.
func BauhausAvatarMuted(c *ui.Context, id string, size float32) ui.Element {
	dark := theme.Of(c).Dark
	key := boringCacheKey{kind: boringKindBauhausMuted, seed: id, dark: dark}
	return boringTile(c, key, func() string {
		return bauhausSVG(id, boringMutedColors(dark))
	}, size)
}
