//go:build mygo1

package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// face clips the artwork and its lightly tinted background to the same circle.
func face(c *ui.Context, picture func() *ui.SVG, fill func() s.Color, size float32) ui.Element {
	return ui.Box().Style(s.Size(size), s.Shrink(0), s.Radius(size/2), s.Overflow(s.Clip), s.Background(fill)).Children(func() {
		ui.Image(func() ui.ImageSource { return picture() }).Fit(ui.Contain).Style(s.Size(s.Fill))
	})
}

// botAvatarMuted draws a static neutral-gray Runeglow Flat bot avatar, keeping
// the bot's shape recognizable while indicating the subagent is not running.
func botAvatarMuted(c *ui.Context, avatar string, size float32) ui.Element {
	shape, _, seed := resolveBotAvatarSpec(avatar)
	return ui.Box().Style(s.Size(size), s.Shrink(0)).Children(func() {
		ui.Dynamic(func() {
			gray := svgHex(grayscaleColor(Opaque(theme.Of(c).MutedForeground)))
			BotAvatarCustom(c, BotAvatarOptions{
				Shape:  shape,
				Color:  gray,
				Size:   size,
				State:  BotStateDefault,
				Paused: true,
				Seed:   seed,
			})
		})
	})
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
		return face(c, func() *ui.SVG { return picture.Face }, func() s.Color { return grayscaleColor(theme.Of(c).MutedForeground).Alpha(avatarTint(c)) }, size).Style(s.Opacity(0.55))
	}
	return botAvatarMuted(c, BotAvatarFor(id), size)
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
	return ui.Box().Style(s.Size(size), s.Shrink(0)).Children(func() {
		for i, a := range members[:min(len(members), 3)] {
			ui.Box().Key(i).Style(s.Position(s.Absolute), s.Left(at[i].X), s.Top(at[i].Y), s.Size(member)).Children(func() {
				BotAvatarMoving(c, a, member, motion)
			})
		}
	})
}
