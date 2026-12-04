package view

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
)

// Visibility gates Services.Next change observation for a native workspace page
// so hidden pages hold no live Node subscriptions while preserving their
// window-scoped state across page switches. Reentering bumps the entry
// generation and requests a fresh snapshot even when the Node revision has not
// changed.
type Visibility struct {
	mu      sync.Mutex
	changed chan struct{}
	ctx     context.Context
	cancel  context.CancelFunc
	entry   uint64
}

// ChangeEvent is one visibility-gated observation from Services.Next. Entry
// increments on each hidden-to-visible transition; Cursor encodes both Entry
// and the underlying Node cursor for passing back as seen on the next call.
type ChangeEvent struct {
	Cursor    string
	Entry     string
	Connected bool
}

// NewVisibility creates a visibility gate initially in the hidden state.
func NewVisibility() *Visibility {
	return &Visibility{changed: make(chan struct{})}
}

// Set updates whether the page is currently visible. Transitioning to hidden
// cancels any in-flight Services.Next read; transitioning to visible wakes
// waiting NextChange calls with a new entry generation.
func (v *Visibility) Set(parent context.Context, shown bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if shown == (v.ctx != nil) {
		return
	}
	if shown {
		v.ctx, v.cancel = context.WithCancel(parent)
		v.entry++
	} else {
		v.cancel()
		v.ctx, v.cancel = nil, nil
	}
	close(v.changed)
	v.changed = make(chan struct{})
}

func (v *Visibility) current() (context.Context, string, <-chan struct{}) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.ctx, strconv.FormatUint(v.entry, 10), v.changed
}

// NextChange waits until the page is visible and returns the next Node change.
// While hidden, it blocks without holding a Services.Next subscription.
func (v *Visibility) NextChange(ctx context.Context, services Services, seen string) (ChangeEvent, error) {
	if services.Next == nil {
		return ChangeEvent{}, errors.New("change observation is unavailable")
	}
	priorEntry, cursor, _ := strings.Cut(seen, "/")
	for ctx.Err() == nil {
		active, entry, changed := v.current()
		if active == nil {
			select {
			case <-ctx.Done():
			case <-changed:
			}
			continue
		}
		if entry != priorEntry {
			cursor = ""
		}
		read, cancel := context.WithCancel(ctx)
		stop := context.AfterFunc(active, cancel)
		value, err := services.Next(read, cursor)
		stop()
		cancel()
		if active.Err() != nil {
			continue
		}
		if err != nil {
			return ChangeEvent{}, err
		}
		return ChangeEvent{
			Cursor:    entry + "/" + value.Cursor,
			Entry:     entry,
			Connected: value.Connected,
		}, nil
	}
	return ChangeEvent{}, ctx.Err()
}
