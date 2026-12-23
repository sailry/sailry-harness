// Adapted from Runeglow bot-avatars (https://runeglow.dev/bot-avatars#flat,
// https://github.com/hackerrahul/runeglow), Copyright (c) Rahul Gangotri, MIT License.

package kit

import (
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// BotAvatarCustom renders a customizable Runeglow Flat animated bot avatar.
func BotAvatarCustom(c *ui.Context, opts BotAvatarOptions) ui.Element {
	return botAvatarCustom(c, opts, false)
}

func botAvatarCustom(c *ui.Context, opts BotAvatarOptions, animateOnHover bool) ui.Element {
	shape := opts.Shape
	preset, ok := runeglowPresets[shape]
	if !ok {
		shape = "clover"
		preset = runeglowPresets[shape]
	}
	size := opts.Size
	if size <= 0 {
		size = 32
	}
	depth := float64(opts.Depth)
	if depth <= 0 {
		depth = 0.65
	}
	shadow := float64(opts.Shadow)
	if shadow <= 0 {
		shadow = 0.35
	}
	speed := float64(opts.Speed)
	if speed <= 0 {
		speed = 1.0
	}
	face := opts.Face
	if face == BotFaceDefault {
		face = preset.Face
	}
	state := opts.State
	if state == "" {
		state = BotStateDefault
	}
	bodyColor := resolveRuneglowColor(shape, opts.Color)
	ink := runeglowAutoInk(bodyColor)
	if strings.HasPrefix(strings.TrimSpace(opts.Ink), "#") {
		ink = style.Hex(strings.TrimSpace(opts.Ink))
	}
	seed := opts.Seed
	if seed == 0 {
		seed = hashAvatarSeed(shape + "|" + opts.Color)
	}

	box := ui.Box().Style(style.Size(size), style.Shrink(0))
	sim := newBotSim(seed, state)
	turnK := float64(opts.Turn)
	if turnK <= 0 {
		turnK = 1.0
		if size <= 24 {
			turnK = 0.45
		}
	}
	sim.setTurn(turnK)
	sim.setJumpEvery(float64(opts.JumpEvery))
	sim.setState(state, false)

	if opts.Interactive {
		box.Style(style.Cursor(style.CursorPointer)).OnClick(func() {
			sim.poke()
		})
	}

	var fps float32
	if !opts.Paused {
		ui.Watch(func() float32 {
			if state == BotStateDefault && !c.WindowActive().Get() {
				return 0
			}
			return ActivityFrameRate(c)
		}, func(rate, _ float32) {
			fps = rate
			box.Repaint()
		})
	}
	box.Draw(func(pt *ui.Painter, r ui.Rect) {
		var pose botPose
		if fps == 0 || animateOnHover && !pt.Hovered() {
			sim.lastNow = time.Time{}
			pose = restBotPose(state)
			// Scrolling past an avatar once should not allocate cached paths.
			if state == BotStateDefault && sim.rest == nil {
				if sim.lastRest == r {
					sim.rest = &botRestPaths{}
				}
				sim.lastRest = r
			}
		} else if visible := visibleMotionRect(pt, r); visible.W <= 0 || visible.H <= 0 {
			// A hop or antenna can still cross the clip edge. Paint the last
			// pose without keeping the entire window ticking offscreen.
			sim.lastNow = time.Time{}
			pose = sim.pose
		} else {
			now := pt.Now()
			if !sim.lastNow.IsZero() {
				dt := now.Sub(sim.lastNow).Seconds() * speed
				if dt > 0 {
					sim.update(dt)
				}
			}
			sim.lastNow = now
			pose = sim.pose
			activityWake(pt, fps, 0)
		}
		drawRuneglowFlat(pt, r, sim, pose, shape, bodyColor, ink, face, depth, shadow)
	})
	return box
}
