package audio

import (
	"bytes"
	"context"
	"io"
	"sync"

	output "github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/mp3"
)

// Play streams WAV or MP3 audio through its own player. The decoder inspects
// the bytes so a missing MIME label does not prevent playback. Additional
// decoders registered with MyGo are also available.
func Play(ctx context.Context, mime string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	decoder, _, err := output.NewDecoder(bytes.NewReader(data))
	if err != nil {
		return err
	}
	stream := &decodedClip{Decoder: decoder}
	player := output.NewPlayer(stream)
	defer player.Close()
	ended := make(chan struct{}, 1)
	detach := player.OnEnd(func() {
		select {
		case ended <- struct{}{}:
		default:
		}
	})
	defer detach()
	if err := ctx.Err(); err != nil {
		return err
	}
	player.Play()
	select {
	case <-ctx.Done():
		player.Stop()
		return ctx.Err()
	case <-ended:
		stream.mu.Lock()
		defer stream.mu.Unlock()
		if stream.err != nil {
			return stream.err
		}
		return output.Err()
	}
}

// MyGo signals end of playback on both EOF and decoder failure.
type decodedClip struct {
	output.Decoder
	mu  sync.Mutex
	err error
}

func (d *decodedClip) Read(dst []float32) (int, error) {
	n, err := d.Decoder.Read(dst)
	if err != nil && err != io.EOF {
		d.mu.Lock()
		if d.err == nil {
			d.err = err
		}
		d.mu.Unlock()
	}
	return n, err
}
