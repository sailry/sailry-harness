package live

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
)

type inlineVideo struct {
	cancel context.CancelFunc
	stop   func()
	player *ui.VideoPlayer
	failed bool
}

func (v *inlineVideo) close() {
	if v.cancel != nil {
		v.cancel()
	}
	if v.stop != nil {
		v.stop()
	}
	*v = inlineVideo{}
}

// Each visible placement owns a paused native player. A virtualized row can
// disappear or be reused while its revision-checked transfer is in flight.
func (r *Runtime) resolveConversationVideo(stage ui.Element, session string, file conversation.File) (*ui.VideoPlayer, bool) {
	v := ui.Local(stage, "video", func() inlineVideo { return inlineVideo{} })
	stage.OnUnmount(v.close)
	if !stage.InView() {
		v.close()
		return nil, false
	}
	if v.cancel != nil {
		return v.player, v.failed
	}
	d, ok := r.attachmentDescriptor(session, file.ID)
	if !ok || d.artifact != nil || d.remoteURL != "" || d.path == "" && d.attachment == nil {
		return nil, true
	}
	ctx, cancel := context.WithCancel(r.attachments.ctx)
	v.cancel = cancel
	if !r.async(func() {
		path, release, err := r.stageVideo(ctx, d)
		r.enqueue(func(*ui.Context) {
			if ctx.Err() != nil {
				if release != nil {
					release()
				}
				return
			}
			if err != nil {
				v.failed = true
				return
			}
			player, err := video.Open(path)
			if err != nil {
				release()
				v.failed = true
				return
			}
			player.Pause()
			if stop := r.attachments.trackPlayer(ctx, player, release); stop != nil {
				v.player = player
				v.stop = stop
			}
		})
	}) {
		v.failed = true
	}
	return nil, v.failed
}

// Use a bounded private file instead of retaining the encoded movie in memory.
// Only open recognized movie containers, never playlists or arbitrary URLs.
func (r *Runtime) stageVideo(ctx context.Context, d attachmentDescriptor) (string, func(), error) {
	select {
	case r.attachments.slots <- struct{}{}:
		defer func() { <-r.attachments.slots }()
	case <-ctx.Done():
		return "", nil, ctx.Err()
	}
	dir, release, err := r.ownedDownloadDirectory()
	if err != nil {
		return "", nil, err
	}
	keep := false
	defer func() {
		if !keep {
			release()
		}
	}()
	path := filepath.Join(dir, "preview")
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return "", nil, err
	}
	defer out.Close()
	stream, size, digest, err := r.prepareAttachmentDownload(ctx, d)
	if err != nil {
		return "", nil, err
	}
	if size > 512<<20 {
		r.cancelAttachmentStream(stream)
		return "", nil, errors.New("movie exceeds preview limit")
	}
	if err = r.controller.Download(ctx, stream, size, digest, out, nil); err != nil {
		return "", nil, err
	}
	var header [12]byte
	if _, err = out.ReadAt(header[:], 0); err != nil {
		return "", nil, err
	}
	ext := ".mp4"
	switch {
	case string(header[:4]) == "\x1a\x45\xdf\xa3":
		ext = ".webm"
	case string(header[4:8]) == "ftyp":
		if string(header[8:]) == "qt  " {
			ext = ".mov"
		}
	default:
		return "", nil, errors.New("unsupported movie container")
	}
	if err = out.Close(); err != nil {
		return "", nil, err
	}
	if err = os.Rename(path, path+ext); err != nil {
		return "", nil, err
	}
	keep = true
	return path + ext, release, nil
}
