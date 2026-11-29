package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// face clips the artwork and its lightly tinted background to the same circle.
func face(c *ui.Context, picture *ui.SVG, fill ui.Color, size float32) ui.Element {
	return ui.Box(c).Size(size, size).Shrink(0).Radius(size / 2).Clip().Background(fill).Children(func() {
		ui.Image(c, picture).Fill().Fit(ui.Contain)
	})
}

// avatarTint is how strongly a face's body color fills its tile: enough to
// tell the tile from the page, light enough for the face to stand out.
func avatarTint(c *ui.Context) float32 {
	if theme.Of(c).Dark {
		return 0.18
	}
	return 0.14
}

// Avatar draws a stored Bot portrait, a legacy seeded face, or a named picture.
func Avatar(c *ui.Context, avatar string, size float32) (ui.Element, bool) {
	if protocol.ValidBotAvatar(avatar) {
		return BotAvatar(c, avatar, size), true
	}
	if seed, ok := protocol.RoleAvatarSeed(avatar); ok {
		return BeamAvatar(c, seed, size), true
	}
	picture := icons.Avatar(avatar)
	if picture == nil {
		return ui.Element{}, false
	}
	return face(c, picture.Face, picture.Body.Alpha(avatarTint(c)), size), true
}

// DefaultAvatar draws the stable Bot portrait for an identity.
func DefaultAvatar(c *ui.Context, id string, size float32) ui.Element {
	return BotAvatar(c, BotAvatarFor(id), size)
}

// LeadAvatar is a team's lead: its own face on the primary color.
func LeadAvatar(c *ui.Context, size float32) ui.Element {
	ink := theme.Of(c).Primary
	return face(c, icons.LeadFaceWithColor(ink), ink.Alpha(avatarTint(c)), size)
}

// RoleAvatar is how a role shows: its avatar's picture, or the default
// face on its color for a role without an avatar or with one this build
// has no picture of.
func RoleAvatar(c *ui.Context, id, avatar string, size float32) ui.Element {
	if picture, ok := Avatar(c, avatar, size); ok {
		return picture
	}
	return DefaultAvatar(c, id, size)
}

// TeamAvatar is how a team shows: the mark its avatar's seed generates
// (BauhausAvatar), or the one its ID generates for a team without one.
func TeamAvatar(c *ui.Context, id, avatar string, size float32) ui.Element {
	if seed, ok := protocol.RoleAvatarSeed(avatar); ok {
		return BauhausAvatar(c, seed, size)
	}
	return BauhausAvatar(c, id, size)
}

// RoleIdenticon draws the delegated Bot using the same portrait as its settings.
func RoleIdenticon(c *ui.Context, id, avatar string, running bool, size float32) ui.Element {
	return RoleAvatar(c, id, avatar, size)
}
