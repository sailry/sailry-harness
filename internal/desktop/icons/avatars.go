package icons

import (
	_ "embed"
	"fmt"
	"math/rand/v2"
	"sort"
	"sync"

	dicebear "github.com/dicebear/dicebear-go/v10"
	dicecolor "github.com/dicebear/dicebear-go/v10/color"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/style"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Role avatars use DiceBear's Gaze; team avatars use its Shape Grid. The
// seed still selects the original variants and hue. See avatars/SOURCE.md.

//go:embed avatars/gaze.json
var gazeDefinition []byte

//go:embed avatars/shape-grid.json
var shapeGridDefinition []byte

// parse reads a style definition once, on its first picture.
func parse(name string, definition []byte) func() *dicebear.Style {
	return sync.OnceValue(func() *dicebear.Style {
		style, err := dicebear.NewStyle(definition)
		if err != nil {
			panic("icons: " + name + ": " + err.Error())
		}
		return style
	})
}

var (
	gaze      = parse("gaze.json", gazeDefinition)
	shapeGrid = parse("shape-grid.json", shapeGridDefinition)
)

// faceScale leaves the body room inside its tile, which Kit fills.
const faceScale = 0.82

// Picture has a transparent background. Body is its opaque foreground color,
// which Kit can use to tint the tile behind it.
type Picture struct {
	Face *ui.SVG
	Body style.Color
}

func team(seed string) *Picture {
	style := shapeGrid()
	pastel := seededColor(style, seed, "backgroundColor")
	if pastel == "" {
		return nil
	}
	body := foregroundColor(pastel)
	return drawAvatar(style, map[string]any{
		"seed": seed, "backgroundColor": []string{}, "shapeColor": body,
	}, body)
}

func role(seed string) *Picture {
	style := gaze()
	pastel := seededColor(style, seed, "bodyColor")
	if pastel == "" {
		return nil
	}
	body := foregroundColor(pastel)
	return drawAvatar(style, map[string]any{
		"seed": seed, "scale": faceScale, "bodyColor": body, "inkColor": "#ffffff",
	}, body)
}

// Resolve the original color before overriding it: changing the sorted
// palette could change which hue a seed picks.
func seededColor(style *dicebear.Style, seed, option string) string {
	avatar, err := dicebear.NewAvatar(style, map[string]any{"seed": seed})
	if err != nil {
		return ""
	}
	if colors, ok := avatar.ResolvedOptions()[option].([]string); ok && len(colors) > 0 {
		return colors[0]
	}
	return ""
}

// Shade the pastel without changing its hue. The luminance cap keeps the
// shape distinct from a light tint at small sizes and from white eyes.
func foregroundColor(pastel string) string {
	r, g, b := dicecolor.ParseHex(pastel)
	// Remove some of the pastel's neutral component before shading. Simply
	// darkening a pastel makes small glyphs look gray on both themes.
	peak := int(max(r, g, b))
	neutral := int(min(r, g, b)) * 2 / 3
	channel := func(v uint8) int { return (int(v) - neutral) * peak / max(1, peak-neutral) }
	red, green, blue := channel(r), channel(g), channel(b)
	shade := func(scale int) string {
		return fmt.Sprintf("#%02x%02x%02x", red*scale/255, green*scale/255, blue*scale/255)
	}
	return shade(sort.Search(256, func(scale int) bool {
		return dicecolor.Luminance(shade(scale)) > 0.20
	}) - 1)
}

func drawAvatar(definition *dicebear.Style, options map[string]any, body string) *Picture {
	avatar, err := dicebear.NewAvatar(definition, options)
	if err != nil {
		return nil
	}
	svg, err := ui.ParseSVG([]byte(avatar.SVG()))
	if err != nil {
		return nil
	}
	return &Picture{Face: svg, Body: style.Hex(body)}
}

// DefaultFace is the original white default role face.
var DefaultFace = sync.OnceValue(func() *ui.SVG {
	return DefaultFaceWithColor(style.RGB(255, 255, 255))
})

// LeadFace is the original white lead face.
var LeadFace = sync.OnceValue(func() *ui.SVG {
	return LeadFaceWithColor(style.RGB(255, 255, 255))
})

// DefaultFaceWithColor draws the round role face with an opaque body in color
// and contrasting eyes. The supplied alpha is ignored.
func DefaultFaceWithColor(color style.Color) *ui.SVG {
	return presetFace("sailry", "circle", "dots", color)
}

// LeadFaceWithColor draws the smiling pentagon with an opaque body in color
// and contrasting eyes. The supplied alpha is ignored.
func LeadFaceWithColor(color style.Color) *ui.SVG {
	return presetFace("lead", "pentagon", "happy", color)
}

func presetFace(seed, shape, eyes string, color style.Color) *ui.SVG {
	key := avatarKey{kind: "preset", id: seed, rgb: [3]uint8{color.R, color.G, color.B}}
	picture := cached(key, func() *Picture {
		body := fmt.Sprintf("#%02x%02x%02x", color.R, color.G, color.B)
		return drawAvatar(gaze(), map[string]any{
			"seed": seed, "scale": faceScale, "bodyColor": body,
			"shapeVariant": shape, "eyesVariant": eyes, "spacingVariant": "normal",
		}, body)
	})
	if picture == nil {
		return nil
	}
	return picture.Face
}

// AvatarPrefix starts the identifier of a role avatar (protocol.RoleAvatarSeed).
const AvatarPrefix = protocol.RoleAvatarPrefix

// avatarCacheLimit bounds the pictures kept: the role lists' and a few
// picker pages', so shuffling does not grow it without end.
const avatarCacheLimit = 256

type avatarKey struct {
	kind, id string
	rgb      [3]uint8 // set only for preset faces
}

// avatars holds the pictures drawn so far, nil for a key that names none.
var avatars struct {
	sync.Mutex
	pictures map[avatarKey]*Picture
}

// Avatar is the picture of a role avatar's identifier, nil for any other
// icon.
func Avatar(id string) *Picture {
	return cached(avatarKey{kind: "role", id: id}, func() *Picture {
		if seed, ok := protocol.RoleAvatarSeed(id); ok {
			return role(seed)
		}
		return nil
	})
}

// TeamAvatar is the picture of a team avatar's identifier, which names a
// seed as a role's does, nil for any other icon.
func TeamAvatar(id string) *Picture {
	return cached(avatarKey{kind: "team", id: id}, func() *Picture {
		if seed, ok := protocol.RoleAvatarSeed(id); ok {
			return team(seed)
		}
		return nil
	})
}

// DefaultTeamAvatar is the picture of a team without an avatar: the Shape
// Grid its ID seeds, so each team has its own from the start.
func DefaultTeamAvatar(id string) *Picture {
	return cached(avatarKey{kind: "default-team", id: id}, func() *Picture { return team(id) })
}

// cached is the picture drawn under key, drawing it the first time.
func cached(key avatarKey, draw func() *Picture) *Picture {
	avatars.Lock()
	picture, ok := avatars.pictures[key]
	avatars.Unlock()
	if ok {
		return picture
	}
	picture = draw()
	avatars.Lock()
	if len(avatars.pictures) >= avatarCacheLimit || avatars.pictures == nil {
		avatars.pictures = make(map[avatarKey]*Picture, avatarCacheLimit)
	}
	avatars.pictures[key] = picture
	avatars.Unlock()
	return picture
}

// RandomAvatar is the identifier of a new random avatar: AvatarPrefix and
// a seed of 8 letters and digits.
func RandomAvatar() string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	seed := make([]byte, 8)
	for i := range seed {
		seed[i] = alphabet[rand.IntN(len(alphabet))]
	}
	return AvatarPrefix + string(seed)
}
