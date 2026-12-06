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

// botAvatarMuted draws a static neutral-gray Runeglow Flat bot avatar, keeping
// the bot's shape recognizable while indicating the subagent is not running.
func botAvatarMuted(c *ui.Context, avatar string, size float32) ui.Element {
	shape, _, seed := resolveBotAvatarSpec(avatar)
	gray := svgHex(grayscaleColor(Opaque(theme.Of(c).MutedForeground)))
	return BotAvatarCustom(c, BotAvatarOptions{
		Shape:  shape,
		Color:  gray,
		Size:   size,
		State:  BotStateDefault,
		Paused: true,
		Seed:   seed,
	})
}

// ChildAvatar is how a subagent shows everywhere: its Bot's portrait, or,
// for one that runs as the turn's own model, the mark its ID generates.
func ChildAvatar(c *ui.Context, id, avatar string, size float32) ui.Element {
	if avatar == "" {
		return BauhausAvatar(c, "child:"+id, size)
	}
	return RoleAvatar(c, id, avatar, size)
}

// ChildAvatarState renders a subagent avatar in full color while running and in
// neutral gray when not running.
func ChildAvatarState(c *ui.Context, id, avatar string, size float32, running bool) ui.Element {
	if running {
		return ChildAvatar(c, id, avatar, size)
	}
	if avatar == "" {
		return BauhausAvatarMuted(c, "child:"+id, size)
	}
	if protocol.ValidBotAvatar(avatar) {
		return botAvatarMuted(c, avatar, size)
	}
	if seed, ok := protocol.RoleAvatarSeed(avatar); ok {
		return botAvatarMuted(c, BotAvatarFor(seed), size)
	}
	if picture := icons.Avatar(avatar); picture != nil {
		return face(c, picture.Face, grayscaleColor(theme.Of(c).MutedForeground).Alpha(avatarTint(c)), size).Opacity(0.55)
	}
	return botAvatarMuted(c, BotAvatarFor(id), size)
}

// SquadAvatar is how a squad shows everywhere: its members' animated Runeglow
// Flat avatars arranged in a compact cluster inside one square of size (the
// first three of them), or the mark its ID generates while it has no members.
func SquadAvatar(c *ui.Context, id string, members []string, size float32) ui.Element {
	return SquadAvatarMoving(c, id, members, size, BotMotionOf(c))
}

// SquadAvatarMoving is SquadAvatar with explicit motion for every member avatar.
func SquadAvatarMoving(c *ui.Context, id string, members []string, size float32, motion BotMotion) ui.Element {
	switch len(members) {
	case 0:
		return TeamAvatar(c, id, "", size)
	case 1:
		return BotAvatarMoving(c, members[0], size, motion)
	}
	member := size * 0.56
	offset := size - member
	at := [3]ui.Point{{X: 0, Y: 0}, {X: offset, Y: offset}}
	if len(members) > 2 {
		// Triangle cluster: top-left, top-right, bottom-center.
		at = [3]ui.Point{{X: 0, Y: 0}, {X: offset, Y: 0}, {X: offset / 2, Y: offset}}
	}
	return ui.Box(c).Size(size, size).Shrink(0).Children(func() {
		for i, a := range members[:min(len(members), 3)] {
			ui.Box(c.Key(i)).Absolute().Left(at[i].X).Top(at[i].Y).Size(member, member).Children(func() {
				BotAvatarMoving(c, a, member, motion)
			})
		}
	})
}

// MemberAvatar is the BotAvatar value of a role with a saved avatar, or the
// portrait its ID seeds without one.
func MemberAvatar(id, avatar string) string {
	if avatar == "" {
		return BotAvatarFor(id)
	}
	return avatar
}
