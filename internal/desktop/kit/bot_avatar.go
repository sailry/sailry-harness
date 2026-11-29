package kit

import (
	"embed"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/portraits"
	"github.com/sailry/sailry-harness/internal/protocol"
)

//go:embed avatars/*.png
var portraitFiles embed.FS

// These helpers retain the vocabulary of stored Runeglow identifiers.
const BotAvatarPrefix = protocol.BotAvatarPrefix

func BotAvatarShapes() []string              { return protocol.BotAvatarShapes() }
func BotAvatarColors() []string              { return protocol.BotAvatarColors() }
func BotAvatarID(shape, color string) string { return BotAvatarPrefix + shape + "-" + color }
func ParseBotAvatar(avatar string) (shape, color string, ok bool) {
	return protocol.ParseBotAvatar(avatar)
}
func BotAvatarFor(seed string) string { return protocol.BotAvatarFor(seed) }

// BotMotion is kept for callers that ask for a moving avatar. OneWorks'
// gallery cards are still, so every motion draws the same card.
type BotMotion uint8

const (
	BotStill BotMotion = iota
	BotIdle
)

func readPortrait(name string) *ui.Bitmap {
	data, err := portraitFiles.ReadFile("avatars/" + name + ".png")
	if err != nil {
		panic(err)
	}
	bitmap, err := ui.DecodeBitmap(data)
	if err != nil {
		panic(err)
	}
	return bitmap
}

var stillPictures = sync.Map{} // At most one immutable 512×512 bitmap per shipped portrait.

func stillPortrait(id string) *ui.Bitmap {
	if stored, ok := stillPictures.Load(id); ok {
		return stored.(func() *ui.Bitmap)()
	}
	read, _ := stillPictures.LoadOrStore(id, sync.OnceValue(func() *ui.Bitmap { return readPortrait(id) }))
	return read.(func() *ui.Bitmap)()
}

func resolvePortrait(avatar string) portraits.Preset {
	if p, ok := portraits.Lookup(avatar); ok {
		return p
	}
	return portraits.Seeded(avatar)
}

// BotAvatar draws a portrait as OneWorks' gallery shows it: the card's own
// rounded square, background, framing and shadow, with nothing drawn behind.
func BotAvatar(c *ui.Context, avatar string, size float32) ui.Element {
	if !protocol.ValidBotAvatar(avatar) {
		if old, ok := Avatar(c, avatar, size); ok {
			return old
		}
	}
	preset := resolvePortrait(avatar)
	return ui.Box(c).Size(size, size).Shrink(0).Children(func() {
		ui.Image(c, stillPortrait(preset.ID)).Fill().Fit(ui.Contain)
	})
}

// BotAvatarMoving is BotAvatar; portraits do not move.
func BotAvatarMoving(c *ui.Context, avatar string, size float32, _ BotMotion) ui.Element {
	return BotAvatar(c, avatar, size)
}

// BotAvatarRadius is the corner radius of a portrait card drawn at size, for
// a frame or ring that follows its outline (34 of the card's 420 units).
func BotAvatarRadius(size float32) float32 { return size * 34 / 420 }
