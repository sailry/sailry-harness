package live

import (
	"context"

	"github.com/egoist/mygo/ui"
)

// Each visible tile, original or document keeps one reference until the
// resolver's memo is invalidated or the placement is removed. Reconcile after
// layout so a memo reading the same source again never drops its bitmap.
type attachmentVisibility struct {
	readers  int
	retiring bool
	epoch    uint64
	revision *ui.Signal[uint64]
}

func (v *attachmentVisibility) mounted() bool { return v.readers != 0 || v.retiring }
func (v *attachmentVisibility) changed() {
	if v.mounted() {
		v.revision.Set(v.revision.Peek() + 1)
	}
}

func (r *Runtime) observeThumbnailCapacity() {
	if app := r.localRuntime().App; app != nil && app.WindowMounted() && r.attachments.thumbnails != nil {
		r.attachments.thumbnails.available.Get()
	}
}

// Only pending placements need ordinary updates for reconnect or missing sources.
// A completed image instead follows its own signal for the rest of its life.
func (r *Runtime) observePendingAttachment() {
	if app := r.localRuntime().App; app != nil {
		app.Observe()
	}
}

func (r *Runtime) observeAttachmentImage(v *attachmentVisibility) bool {
	app := r.localRuntime().App
	if app == nil || !app.WindowMounted() {
		return false
	}
	if v.revision == nil {
		v.revision = ui.NewSignal(uint64(0))
	}
	v.revision.Get()
	v.readers++
	v.retiring = false
	ui.OnCleanup(func() {
		v.readers--
		if v.readers != 0 {
			return
		}
		// The window can sweep before InView registers the replacement
		// tile. Keep the same bitmap and in-flight read through that frame.
		v.retiring = true
		v.epoch++
		epoch := v.epoch
		app.AfterPresentation(func() {
			if epoch != v.epoch {
				return
			}
			v.retiring = false
			if !v.mounted() {
				app.Notify()
			}
		})
	})
	return true
}

// Keep subscriptions on the session, not on a decoded bitmap. Renewing the
// transfer context on reconnect must not orphan a mounted tile.
type attachmentSession struct {
	context.Context
	tiles map[string]*attachmentVisibility
}

func attachmentSessionContext(parent, previous context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	session := &attachmentSession{Context: ctx}
	if prior, ok := previous.(*attachmentSession); ok {
		session.tiles = prior.tiles
	}
	return session, cancel
}

func (r *Runtime) observeAttachmentTile(cache *attachmentImageState, key string) bool {
	session, ok := cache.ctx.(*attachmentSession)
	if !ok {
		return false
	}
	if session.tiles == nil {
		session.tiles = make(map[string]*attachmentVisibility)
	}
	tile := session.tiles[key]
	if tile == nil {
		tile = &attachmentVisibility{}
		session.tiles[key] = tile
	}
	return r.observeAttachmentImage(tile)
}

// A size change or a missing image can alter layout even without a bitmap
// reader. Subscribe only the placement that resolved this key's metadata.
func (cache *attachmentImageState) observeLayout(key string) {
	if cache.layout == nil {
		cache.layout = make(map[string]*ui.Signal[uint64])
	}
	if cache.layout[key] == nil {
		cache.layout[key] = ui.NewSignal(uint64(0))
	}
	cache.layout[key].Get()
}

// A successful download changes size but not the embed's presentation kind.
func (cache *attachmentImageState) imageUnavailable(key string, remote bool) bool {
	return ui.NewMemo(func() bool {
		cache.observeLayout(key)
		return cache.missing[key] || remote && cache.failed[key]
	}).Get()
}

func (cache *attachmentImageState) layoutChanged(key string) {
	if revision := cache.layout[key]; revision != nil {
		revision.Set(revision.Peek() + 1)
	}
}

func (r *Runtime) attachmentTileChanged(cache *attachmentImageState, key string) {
	if session, ok := cache.ctx.(*attachmentSession); ok {
		if tile := session.tiles[key]; tile != nil {
			tile.changed()
		}
	}
}

func (r *Runtime) pruneAttachmentMounts(cache *attachmentImageState) {
	session, ok := cache.ctx.(*attachmentSession)
	if !ok {
		return
	}
	for key, tile := range session.tiles {
		if !tile.mounted() {
			delete(session.tiles, key)
			continue
		}
		cache.markProjectedTile(key)
	}
}
