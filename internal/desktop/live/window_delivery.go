package live

import "sync"

// windowDelivery folds worker notifications into one outstanding UI turn.
// A general update supersedes feed-only work: the full projection takes all
// feeds. Ordered operations are kept in Runtime.queue, never in this set.
type windowDelivery struct {
	mu      sync.Mutex
	current *windowTarget
	all     bool
	feeds   map[string]struct{}
	pending bool
}

type windowTarget struct {
	post  func(func())
	apply func(map[string]struct{})
}

// bind and unbind run on the UI thread. A late callback from a previous
// mount must not consume the next mount's work, even on the same window.
func (d *windowDelivery) bind(post func(func()), apply func(map[string]struct{})) func() {
	target := &windowTarget{post: post, apply: apply}
	d.mu.Lock()
	d.current, d.pending, d.all, d.feeds = target, false, false, nil
	d.mu.Unlock()
	return func() { d.unbind(target) }
}

func (d *windowDelivery) unbind(target *windowTarget) {
	d.mu.Lock()
	if target == nil || target == d.current {
		d.current, d.pending, d.all, d.feeds = nil, false, false, nil
	}
	d.mu.Unlock()
}

// progress delivers a transient sample to its mounted controls. It cannot
// consume or upgrade a pending session notification.
func (d *windowDelivery) progress(apply func()) bool {
	d.mu.Lock()
	target := d.current
	d.mu.Unlock()
	if target == nil {
		return false
	}
	target.post(func() {
		d.mu.Lock()
		current := d.current == target
		d.mu.Unlock()
		if current {
			apply()
		}
	})
	return true
}

func (d *windowDelivery) request(id string) bool {
	d.mu.Lock()
	target := d.current
	if target == nil {
		d.mu.Unlock()
		return false
	}
	if id == "" {
		d.all, d.feeds = true, nil
	} else if !d.all {
		if d.feeds == nil {
			d.feeds = make(map[string]struct{})
		}
		d.feeds[id] = struct{}{}
	}
	if d.pending {
		d.mu.Unlock()
		return true
	}
	d.pending = true
	d.mu.Unlock()
	target.post(func() {
		d.mu.Lock()
		if d.current != target {
			d.mu.Unlock()
			return
		}
		feeds := d.feeds
		d.pending, d.all, d.feeds = false, false, nil
		d.mu.Unlock()
		target.apply(feeds)
	})
	return true
}
