package live

import (
	"context"
	"encoding/binary"
	"io"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// MyGo decodes all indexed frames up front. Budget them separately from
// posters so a large animation cannot starve the other visible thumbnails.
const gifWindowBudget = 160 << 20

// gifLayout walks block lengths without decompressing pixels. The decoder
// owns the canvas and disposal backup, and the player buffers RGBA frames.
func gifLayout(data []byte) (cost int64, repeats int) {
	if len(data) < 13 || (string(data[:6]) != "GIF89a" && string(data[:6]) != "GIF87a") {
		return 0, 0
	}
	word := func(i int) int64 { return int64(binary.LittleEndian.Uint16(data[i:])) }
	table := func(flags byte) int {
		if flags&0x80 == 0 {
			return 0
		}
		return 6 << (flags & 7)
	}
	cost = word(6) * word(8) * 40
	if cost == 0 {
		return 0, 0
	}
	frames := 0
	for i := 13 + table(data[10]); i < len(data) && cost <= gifWindowBudget/2; {
		switch data[i] {
		case 0x3b:
			if frames > 1 {
				return cost, repeats
			}
			return 0, 0
		case 0x21:
			if len(data)-i >= 19 && data[i+1] == 0xff && data[i+2] == 11 &&
				(string(data[i+3:i+14]) == "NETSCAPE2.0" || string(data[i+3:i+14]) == "ANIMEXTS1.0") &&
				data[i+14] == 3 && data[i+15] == 1 {
				repeats = int(word(i + 16))
				if repeats == 0 {
					repeats = -1
				}
			}
			i += 2
		case 0x2c:
			if len(data)-i < 10 || frames >= 1024 {
				return 0, 0
			}
			frames++
			cost += word(i+5)*word(i+7) + 8192
			i += 11 + table(data[i+9]) // descriptor, optional palette and LZW code size
		default:
			return 0, 0
		}
		for i < len(data) {
			n := int(data[i])
			i += 1 + n
			if n == 0 {
				break
			}
		}
	}
	return 0, 0
}

// MyGo's loop switch is infinite. Replay finite GIFs only as often as specified.
type chatGIFDecoder struct {
	ui.VideoDecoder
	repeats, remaining int
	duration           time.Duration
}

// MyGo calls Close after the decode worker stops. Drop the indexed frames
// here, before the player's runtime cleanup is collected on a later GC cycle.
func (g *chatGIFDecoder) Close() error {
	g.VideoDecoder = nil
	return nil
}

func (g *chatGIFDecoder) Duration() time.Duration { return g.duration }

func (g *chatGIFDecoder) Rewind() error {
	g.remaining = g.repeats
	return g.VideoDecoder.Rewind()
}

func (g *chatGIFDecoder) Next() (ui.VideoFrame, error) {
	frame, err := g.VideoDecoder.Next()
	if err != io.EOF || g.remaining <= 0 {
		return frame, err
	}
	g.remaining--
	if err = g.VideoDecoder.Rewind(); err != nil {
		return ui.VideoFrame{}, err
	}
	return g.VideoDecoder.Next()
}

func (state *attachmentState) animateGIF(ctx context.Context, thumb *attachmentThumbnail, data []byte) {
	cost, repeats := gifLayout(data)
	if cost == 0 || ctx.Err() != nil || !state.gifBudget.TryAcquire(cost) {
		return
	}
	release := sync.OnceFunc(func() { state.gifBudget.Release(cost) })
	decoder, err := ui.NewGIFDecoder(data)
	if err != nil || ctx.Err() != nil {
		release()
		return
	}
	animation := &chatGIFDecoder{VideoDecoder: decoder, repeats: repeats, remaining: repeats}
	if source, ok := decoder.(interface{ Duration() time.Duration }); ok {
		animation.duration = source.Duration() * time.Duration(1+max(0, repeats))
	}
	player, err := ui.NewVideoPlayer(animation)
	if err != nil {
		release()
		return
	}
	// Track the player even before the UI accepts the queued thumbnail.
	// A closing window can discard that callback, including its cleanup.
	player.SetLoop(repeats < 0)
	if stop := state.trackPlayer(ctx, player, release); stop != nil {
		thumb.player = player
		thumb.releaseGIF = stop
	}
}

func (state *attachmentState) trackPlayer(ctx context.Context, player *ui.VideoPlayer, release func()) func() {
	stop := sync.OnceFunc(func() {
		player.Close()
		release()
	})
	state.mu.Lock()
	if state.closed || ctx.Err() != nil {
		state.mu.Unlock()
		stop()
		return nil
	}
	if state.players == nil {
		state.players = make(map[*ui.VideoPlayer]func())
	}
	state.players[player] = stop
	state.mu.Unlock()
	return func() {
		state.mu.Lock()
		delete(state.players, player)
		state.mu.Unlock()
		stop()
	}
}
