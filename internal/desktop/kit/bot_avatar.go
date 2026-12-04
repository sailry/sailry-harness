package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// BotAvatarPrefix identifies a stored Runeglow bot avatar ("bot-<shape>-<color>").
const BotAvatarPrefix = protocol.BotAvatarPrefix

func BotAvatarShapes() []string              { return protocol.BotAvatarShapes() }
func BotAvatarColors() []string              { return protocol.BotAvatarColors() }
func BotAvatarID(shape, color string) string { return BotAvatarPrefix + shape + "-" + color }
func ParseBotAvatar(avatar string) (shape, color string, ok bool) {
	return protocol.ParseBotAvatar(avatar)
}
func BotAvatarFor(seed string) string { return protocol.BotAvatarFor(seed) }

// BotMotion selects how a Runeglow Flat bot avatar animates.
type BotMotion uint8

const (
	BotStill BotMotion = iota
	BotIdle
	BotUnread
	BotWorking
	BotSleeping
)

func resolveBotAvatarSpec(avatar string) (shape, color string, seed uint32) {
	if s, c, ok := protocol.ParseBotAvatar(avatar); ok {
		if c == protocol.BotAvatarDefaultColor {
			c = ""
		}
		return s, c, hashAvatarSeed(avatar)
	}
	// Legacy portrait IDs or arbitrary seeds map deterministically to a Runeglow Flat avatar.
	fallback := protocol.BotAvatarFor(avatar)
	s, c, _ := protocol.ParseBotAvatar(fallback)
	if c == protocol.BotAvatarDefaultColor {
		c = ""
	}
	return s, c, hashAvatarSeed(avatar)
}

type botMotionKey struct{}

// WithBotMotion overrides the default BotMotion used by BotAvatar and
// SquadAvatar while fn runs (for example BotWorking on an active reply avatar).
func WithBotMotion(c *ui.Context, motion BotMotion, fn func()) {
	if c == nil {
		fn()
		return
	}
	slot := ui.Local(c.Root(), botMotionKey{}, func() BotMotion { return BotIdle })
	prev := *slot
	*slot = motion
	defer func() { *slot = prev }()
	fn()
}

// BotMotionOf returns the active default BotMotion for c (BotIdle by default).
func BotMotionOf(c *ui.Context) BotMotion {
	if c == nil {
		return BotIdle
	}
	if slot := ui.Local(c.Root(), botMotionKey{}, func() BotMotion { return BotIdle }); slot != nil {
		return *slot
	}
	return BotIdle
}

// BotAvatar draws a dynamic Runeglow Flat bot avatar using the active default motion.
func BotAvatar(c *ui.Context, avatar string, size float32) ui.Element {
	return BotAvatarMoving(c, avatar, size, BotMotionOf(c))
}

// BotAvatarMoving draws a Runeglow Flat bot avatar with the requested motion state.
func BotAvatarMoving(c *ui.Context, avatar string, size float32, motion BotMotion) ui.Element {
	if !protocol.ValidBotAvatar(avatar) {
		if old, ok := Avatar(c, avatar, size); ok {
			return old
		}
	}
	shape, color, seed := resolveBotAvatarSpec(avatar)
	opts := BotAvatarOptions{
		Shape: shape,
		Color: color,
		Size:  size,
		Seed:  seed,
	}
	switch motion {
	case BotStill:
		opts.State = BotStateDefault
		opts.Paused = true
	case BotUnread:
		opts.State = BotStateUnread
	case BotWorking:
		opts.State = BotStateWorking
	case BotSleeping:
		opts.State = BotStateSleeping
	default:
		opts.State = BotStateDefault
	}
	return BotAvatarCustom(c, opts)
}

// BotAvatarRadius is the corner radius of an avatar frame drawn at size.
func BotAvatarRadius(size float32) float32 { return size / 2 }
