//go:build mygo1

package kit

import "github.com/egoist/mygo/ui"

// An override belongs only to this window's synchronous view construction.
var botMotions = make(map[*ui.Context]BotMotion)

// WithBotMotion overrides the default used by BotAvatar and SquadAvatar while fn runs.
func WithBotMotion(c *ui.Context, motion BotMotion, fn func()) {
	if c == nil {
		fn()
		return
	}
	prev, nested := botMotions[c]
	botMotions[c] = motion
	defer func() {
		if nested {
			botMotions[c] = prev
		} else {
			delete(botMotions, c)
		}
	}()
	fn()
}

// BotMotionOf returns the active default BotMotion for c (BotIdle by default).
func BotMotionOf(c *ui.Context) BotMotion {
	if motion, ok := botMotions[c]; ok {
		return motion
	}
	return BotIdle
}
