//go:build !mygo1

package kit

import (
	"github.com/egoist/mygo/ui"
)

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
