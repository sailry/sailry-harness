package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/style"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// avatarTint is how strongly a face's body color fills its tile: enough to
// tell the tile from the page, light enough for the face to stand out.
func avatarTint(c *ui.Context) float32 {
	if theme.Of(c).Dark {
		return 0.18
	}
	return 0.14
}

// Avatar draws a stored Bot portrait, the portrait a legacy seeded face
// maps to, or a named picture.
func Avatar(c *ui.Context, avatar string, size float32) (ui.Element, bool) {
	if protocol.ValidBotAvatar(avatar) {
		return BotAvatar(c, avatar, size), true
	}
	if seed, ok := protocol.RoleAvatarSeed(avatar); ok {
		// Seeded faces predate the OneWorks portraits; every Bot now shows one.
		return BotAvatar(c, BotAvatarFor(seed), size), true
	}
	picture := icons.Avatar(avatar)
	if picture == nil {
		return ui.Element{}, false
	}
	return face(c, func() *ui.SVG { return picture.Face }, func() style.Color { return picture.Body.Alpha(avatarTint(c)) }, size), true
}

// DefaultAvatar draws the stable Bot portrait for an identity.
func DefaultAvatar(c *ui.Context, id string, size float32) ui.Element {
	return BotAvatar(c, BotAvatarFor(id), size)
}

// LeadAvatar is a team's lead: its own face on the primary color.
func LeadAvatar(c *ui.Context, size float32) ui.Element {
	return face(c, func() *ui.SVG { return icons.LeadFaceWithColor(theme.Of(c).Primary) }, func() style.Color { return theme.Of(c).Primary.Alpha(avatarTint(c)) }, size)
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

// ChildAvatar is how a subagent shows everywhere: its Bot's portrait, or,
// for one that runs as the turn's own model, the mark its ID generates.
func ChildAvatar(c *ui.Context, id, avatar string, size float32) ui.Element {
	if avatar == "" {
		return BauhausAvatar(c, "child:"+id, size)
	}
	return RoleAvatar(c, id, avatar, size)
}

// SquadAvatar is how a squad shows everywhere: its members' animated Runeglow
// Flat avatars arranged in a compact cluster inside one square of size (the
// first three of them), or the mark its ID generates while it has no members.
func SquadAvatar(c *ui.Context, id string, members []string, size float32) ui.Element {
	return SquadAvatarMoving(c, id, members, size, BotMotionOf(c))
}

// MemberAvatar is the BotAvatar value of a role with a saved avatar, or the
// portrait its ID seeds without one.
func MemberAvatar(id, avatar string) string {
	if avatar == "" {
		return BotAvatarFor(id)
	}
	return avatar
}
