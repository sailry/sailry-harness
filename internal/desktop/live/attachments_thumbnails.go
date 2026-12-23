package live

import (
	"context"
	"image"
	"math"
	"sync"

	"github.com/egoist/mygo/ui"
)

const (
	attachmentThumbnailEdge   = 480 // The largest chat tile is 240 DIPs.
	documentThumbnailEdge     = 768
	attachmentThumbnailBudget = 8 << 20 // Pixels across the window's bindings.
)

// The strip and transcript share decoders and a pixel ceiling across Nodes.
// Leave room for eight full chat posters even on a tall, dense gallery.
type thumbnailWindow struct {
	galleryPixels int
	available     *ui.Signal[struct{}]
}

func (w *thumbnailWindow) released() {
	if w != nil {
		w.available.Notify()
	}
}

type attachmentThumbnail struct {
	gallery          bool
	bitmap           *ui.Bitmap
	player           *ui.VideoPlayer
	releaseGIF       func()
	gifPosterOnly    bool
	svg              *ui.SVG
	originalRevision string
	digest           string // remote pictures: BLAKE3 of the fetched bytes
	pixels           int
}

func (t *attachmentThumbnail) source() ui.ImageSource {
	if t == nil {
		return nil
	}
	if t.bitmap != nil {
		return t.bitmap
	}
	if t.svg != nil {
		return t.svg
	}
	return nil
}

func (t *attachmentThumbnail) size() (int, int) {
	if t == nil {
		return 0, 0
	}
	if t.bitmap != nil {
		return t.bitmap.Size()
	}
	if t.svg != nil {
		w, h := t.svg.Size()
		return max(1, int(math.Ceil(float64(w)))), max(1, int(math.Ceil(float64(h))))
	}
	return 0, 0
}

func (t *attachmentThumbnail) budgetPixels() int {
	if t == nil {
		return 0
	}
	if t.bitmap != nil {
		return thumbnailPixels(t.bitmap.Size())
	}
	if t.svg != nil {
		w, h := t.size()
		return thumbnailPixels(min(w, attachmentThumbnailEdge), min(h, attachmentThumbnailEdge))
	}
	return 0
}

// MyGo can retain the base bitmap and successive half-size levels together.
func thumbnailPixels(w, h int) int {
	pixels := w * h
	for w > 1 || h > 1 {
		w, h = (w+1)/2, (h+1)/2
		pixels += w * h
	}
	return pixels
}

func (r *Runtime) retainedThumbnailPixels() int {
	total := r.attachments.thumbnailPixels
	root := r.localRuntime()
	if root != r && root.attachments != nil {
		total += root.attachments.thumbnailPixels
	}
	for _, bound := range root.bindings {
		if bound != r && bound.attachments != nil {
			total += bound.attachments.thumbnailPixels
		}
	}
	return total
}

type attachmentThumbnailResult func(*attachmentThumbnail, error)

func (r *Runtime) loadAttachmentThumbnail(ctx context.Context, edge int, load func(attachmentThumbnailResult), accept func(*attachmentThumbnail, error) bool) bool {
	state := r.attachments
	reserved := thumbnailPixels(edge, edge)
	if ctx.Err() != nil {
		return false
	}
	window := state.thumbnails
	gallery := edge == galleryThumbnailEdge
	if gallery && window.galleryPixels+reserved > attachmentThumbnailBudget-8*thumbnailPixels(attachmentThumbnailEdge, attachmentThumbnailEdge) {
		return false
	}
	if !r.reserveVisibleThumbnailSpace(reserved) {
		return false
	}
	select {
	case state.imageSlots <- struct{}{}:
	default:
		return false
	}
	account := func(delta int) {
		state.thumbnailPixels += delta
		if gallery {
			window.galleryPixels += delta
		}
	}
	account(reserved)
	release := state.finishImageSlotOnClose()
	finish := func(thumbnail *attachmentThumbnail, err error) {
		r.enqueue(func(*ui.Context) {
			defer window.released()
			defer release()
			account(-reserved)
			if !accept(thumbnail, err) {
				state.releaseThumbnail(thumbnail)
				return
			}
			if thumbnail != nil {
				thumbnail.pixels = thumbnail.budgetPixels()
				thumbnail.gallery = gallery
				account(thumbnail.pixels)
			}
		})
	}
	if r.async(func() {
		if err := ctx.Err(); err != nil {
			finish(nil, err)
			return
		}
		load(finish)
	}) {
		return true
	}
	account(-reserved)
	release()
	return false
}

func (state *attachmentState) finishImageSlotOnClose() func() {
	// Until the frame consumes its result this slot limits the completion
	// queue as well as the decoder. Shutdown may discard the callback.
	release := sync.OnceFunc(func() { <-state.imageSlots })
	stop := context.AfterFunc(state.ctx, release)
	return func() {
		stop()
		release()
	}
}

func (state *attachmentState) releaseThumbnail(thumbnail *attachmentThumbnail) {
	if thumbnail == nil {
		return
	}
	if thumbnail.pixels > 0 {
		state.thumbnailPixels -= thumbnail.pixels
		if thumbnail.gallery {
			state.thumbnails.galleryPixels -= thumbnail.pixels
		}
		thumbnail.pixels = 0
		state.thumbnails.released()
	}
	if thumbnail.releaseGIF != nil {
		thumbnail.releaseGIF()
		thumbnail.player, thumbnail.releaseGIF = nil, nil
	}
	releaseAttachmentBitmap(thumbnail.bitmap)
	thumbnail.bitmap = nil
	thumbnail.svg = nil
}

func releaseAttachmentBitmap(bitmap *ui.Bitmap) {
	if bitmap != nil {
		// The previous frame and an open gallery can still reference the
		// bitmap. Drop its base and mip pixels there as well as in the cache.
		bitmap.Update(image.NewRGBA(image.Rectangle{}))
	}
}
