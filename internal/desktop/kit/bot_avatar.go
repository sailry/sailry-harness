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

type BotMotion uint8

const (
	BotStill BotMotion = iota
	BotIdle
)

const botAvatarMoves = 32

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

var stillPictures = sync.Map{} // At most one immutable 256×256 bitmap per shipped portrait.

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

type spritePicture struct {
	id    string
	image *ui.Bitmap
}

func BotAvatar(c *ui.Context, avatar string, size float32) ui.Element {
	return BotAvatarMoving(c, avatar, size, BotStill)
}

func BotAvatarMoving(c *ui.Context, avatar string, size float32, motion BotMotion) ui.Element {
	if !protocol.ValidBotAvatar(avatar) {
		if old, ok := Avatar(c, avatar, size); ok {
			return old
		}
	}
	preset := resolvePortrait(avatar)
	tile := ui.Box(c).Size(size, size).Shrink(0).Radius(size / 2).Clip().Background(ui.Hex(preset.Color).Alpha(avatarTint(c)))
	if size < botAvatarMoves || motion != BotIdle || c.Preferences().ReduceMotion {
		return tile.Children(func() { ui.Image(c, stillPortrait(preset.ID)).Fill().Fit(ui.Contain) })
	}

	// The sprite is retained by this visible widget and released on replacement
	// or unmount. Other surfaces and all static gallery cells only need the still.
	sprite := ui.Local(tile, "idle-sprite", func() spritePicture { return spritePicture{} })
	if sprite.id != preset.ID {
		*sprite = spritePicture{preset.ID, readPortrait(preset.ID + "-idle")}
	}
	frames, edge, duration := portraits.Animation()
	return tile.Children(func() {
		ui.Box(c.Key("frame")).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			ms := p.Now().UnixMilli() % duration
			if ms < 0 {
				ms += duration
			}
			frame := int(ms * int64(frames) / duration)
			src := ui.Rect{X: float32(frame % 4 * edge), Y: float32(frame / 4 * edge), W: float32(edge), H: float32(edge)}
			p.ImageRegion(sprite.image, src, r, ui.ImageOptions{})
			p.AnimationFrameRate(float32(frames) * 1000 / float32(duration))
		})
	})
}
