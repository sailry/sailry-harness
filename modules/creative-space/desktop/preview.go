package desktop

import (
	"context"
	"path"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/view"
)

const (
	previewEntries = 48
	previewSide    = 256 // At most 12 MiB of base RGBA thumbnails per window.
	previewTimeout = 15 * time.Second
)

// previewCache belongs to the window UI thread. There is no backlog: each
// completion redraws the editor, which asks for the next still-visible path.
// Keep the worker slot across scope changes so even rapid switching can't
// overlap decodes (which aren't interruptible).
type previewCache struct {
	parent   context.Context
	ctx      context.Context
	cancel   context.CancelFunc
	services view.Services
	key      scope
	canvas   string
	repaint  func()
	busy     bool
	frame    uint64
	wake     *time.Timer
	listing  previewListing
	entries  map[string]previewEntry
	visible  map[string]bool // First distinct paths admitted this frame.
}

type previewEntry struct {
	frame uint64
	src   ui.ImageSource
	stamp previewStamp
	retry time.Time // Next metadata check (or retry for a negative entry).
}

func (p *previewCache) close() {
	if p.wake != nil {
		p.wake.Stop()
	}
	if p.cancel != nil {
		p.cancel()
	}
	*p = previewCache{busy: p.busy}
}

// refresh invalidates even same-path replacements and negative entries. The
// next frame repopulates only visible cards. Old UI posts cannot restore them.
func (p *previewCache) refresh() {
	if p.parent != nil {
		repaint := p.repaint
		p.cancel()
		p.begin(p.parent, p.services, p.key, p.canvas)
		if repaint != nil {
			repaint()
		}
	}
}

func (p *previewCache) begin(ctx context.Context, s view.Services, key scope, canvas string) {
	if p.key != key || p.canvas != canvas || p.ctx == nil || p.ctx.Err() != nil {
		p.close()
		if ctx == nil || ctx.Err() != nil || key.project == "" || canvas == "" ||
			s.Snapshot == nil || s.PrepareOn == nil || s.ExecuteOn == nil || s.Async == nil || s.Post == nil {
			return
		}
		p.parent = ctx
		p.ctx, p.cancel = context.WithCancel(ctx)
		p.key, p.canvas, p.services = key, canvas, s
		p.entries = make(map[string]previewEntry)
		p.visible = make(map[string]bool)
	}
	clear(p.visible)
	p.frame++
}

// Only arm a one-shot redraw while painting a visible card. The timer never
// reads window state or issues a request; only the next frame can do that.
func (p *previewCache) schedule() {
	if p.wake != nil {
		return
	}
	owner, post := p.ctx, p.services.Post
	p.wake = time.AfterFunc(previewInterval, func() {
		post(func(c *ui.Context) {
			if p.ctx == owner && owner.Err() == nil {
				p.wake = nil
				if c != nil || p.repaint != nil {
					p.previewReady(c)
				}
			}
		})
	})
}

func (l previewListing) unchanged(name string, stamp previewStamp, now time.Time) bool {
	return now.Before(l.until) && path.Dir(name) == l.dir && l.stamp(name) == stamp
}

// image is called only for visible image cards, during frame construction.
func (p *previewCache) image(path string) ui.ImageSource {
	if p.ctx == nil || p.ctx.Err() != nil || !model.ValidPath(path) {
		return nil
	}
	// Admit at most a cacheful in paint order. Even while a worker is busy,
	// protect those slots from later cards; never promote an overflow hit.
	if !p.visible[path] && len(p.visible) == previewEntries {
		return nil
	}
	p.visible[path] = true
	old, hit := p.entries[path]
	if hit {
		p.schedule()
		old.frame = p.frame
		p.entries[path] = old
		now := time.Now()
		if now.Before(old.retry) {
			return old.src
		}
		// One revalidation can cover many sibling cards without scheduling
		// a worker and an extra redraw for each unchanged path.
		if old.src != nil && p.listing.unchanged(path, old.stamp, now) {
			old.retry = p.listing.until
			p.entries[path] = old
			return old.src
		}
	}
	if p.busy {
		return old.src
	}
	if !hit && len(p.entries) == previewEntries {
		// Never evict this frame's cards to load more of the same frame.
		oldest, victim := p.frame, ""
		for name, entry := range p.entries {
			if entry.frame < oldest {
				oldest, victim = entry.frame, name
			}
		}
		if victim == "" {
			return nil
		}
		delete(p.entries, victim)
	}
	owner, services, key, listing := p.ctx, p.services, p.key, p.listing
	p.busy = true
	if !services.Async(func() {
		ctx, cancel := context.WithTimeout(owner, previewTimeout)
		e, page := readPreview(ctx, services, key, path, old, listing)
		cancel()
		services.Post(func(c *ui.Context) {
			p.busy = false
			if p.ctx == owner && owner.Err() == nil {
				p.listing = page
				e.frame = p.frame
				if e.src == nil {
					e.retry = time.Now().Add(time.Minute)
				}
				p.entries[path] = e
			}
			if p.ctx != nil && (c != nil || p.repaint != nil) {
				p.previewReady(c)
			}
		})
	}) {
		p.busy = false
	}
	return old.src
}
