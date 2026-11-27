package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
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

// Avatar draws the picture of a role avatar's identifier. It reports
// false, and draws nothing, for an identifier without a picture: the
// caller draws the role's default then.
func Avatar(c *ui.Context, avatar string, size float32) (ui.Element, bool) {
	picture := icons.Avatar(avatar)
	if picture == nil {
		return ui.Element{}, false
	}
	return face(c, picture.Face, picture.Body.Alpha(avatarTint(c)), size), true
}

// DefaultAvatar is a role without an avatar: the default face on the
// color its ID picks.
func DefaultAvatar(c *ui.Context, id string, size float32) ui.Element {
	ink := AgentColor(c, id)
	return face(c, icons.DefaultFaceWithColor(ink), ink.Alpha(avatarTint(c)), size)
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

// TeamAvatar is how a team shows: its avatar's Shape Grid, or the one its
// ID picks for a team without one.
func TeamAvatar(c *ui.Context, id, avatar string, size float32) ui.Element {
	picture := icons.TeamAvatar(avatar)
	if picture == nil {
		picture = icons.DefaultTeamAvatar(id)
	}
	return face(c, picture.Face, picture.Body.Alpha(avatarTint(c)), size)
}

// RoleIdenticon is a subagent's mark: its role's avatar when the role has
// one, else its Identicon.
func RoleIdenticon(c *ui.Context, id, avatar string, running bool, size float32) ui.Element {
	if picture, ok := Avatar(c, avatar, size); ok {
		return picture
	}
	return Identicon(c, id, running, size)
}
