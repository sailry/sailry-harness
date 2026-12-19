//go:build !mygo1

package kit

import (
	"context"
	"slices"

	"github.com/egoist/mygo/ui"
)

// ModelSelectionRequest describes an open picker. Anchor is a snapshot of the
// current trigger's position. No frame-local element is retained.
type ModelSelectionRequest struct {
	Context                         context.Context
	Owner, Placement, Model, Effort string
	Kinds                           []ModelKind
	Anchor                          ui.Rect
	Hooks                           *ModelPickerHooks
}

// ModelSelectionResult reports a committed model or an error (including
// context.Canceled on dismissal). Recipients remain a separate selection.
type ModelSelectionResult struct {
	Model, Effort string
	Err           error
}

// ModelSelection is a UI-thread ticket for a single picker. Background work
// can observe Context and must dispatch any completion to the same window.
type ModelSelection struct {
	request    ModelSelectionRequest
	open       *bool
	ctx        context.Context
	cancel     context.CancelFunc
	epoch      func() uint64
	generation uint64
	revision   uint64
	rendered   bool
	result     ModelSelectionResult
	done       bool
}

// Request returns the starting values and last observed anchor position.
func (s *ModelSelection) Request() ModelSelectionRequest {
	r := s.request
	r.Kinds = slices.Clone(r.Kinds)
	return r
}

func (s *ModelSelection) Context() context.Context             { return s.ctx }
func (s *ModelSelection) Result() (ModelSelectionResult, bool) { return s.result, s.done }
func (s *ModelSelection) Active() bool {
	return !s.done && *s.open && s.ctx.Err() == nil && (s.epoch == nil || s.epoch() == s.generation)
}

// Complete closes the picker exactly once. Late replies cannot change an
// owner which has since been replaced, hidden or signed out.
func (s *ModelSelection) Complete(result ModelSelectionResult) bool {
	if !s.Active() {
		return false
	}
	s.finish(result)
	return true
}

func (s *ModelSelection) finish(result ModelSelectionResult) {
	if s.done {
		return
	}
	s.done = true
	s.result = result
	*s.open = false
	s.cancel()
}

// ModelSelectionWindow owns at most one active model picker across the
// window's overlays, dialogs and composers.
type ModelSelectionWindow struct {
	Renderer    ModelPickerRenderer
	current     *ModelSelection
	seen        bool
	page, draft string
	hooks       *ModelPickerHooks
}

type modelSelectionKey struct{}

func selectionWindow(c *ui.Context) **ModelSelectionWindow {
	return ui.Local(c.Root(), modelSelectionKey{}, func() *ModelSelectionWindow { return nil })
}

func (w *ModelSelectionWindow) BeginFrame(c *ui.Context, page, draft string, hooks *ModelPickerHooks) {
	if w.current != nil && (w.page != page || w.draft != draft || !w.current.Active()) {
		w.Cancel()
	}
	w.page, w.draft, w.hooks, w.seen = page, draft, hooks, false
	if w.current != nil {
		w.current.rendered = false
	}
	*selectionWindow(c) = w
}

func (w *ModelSelectionWindow) FinishFrame() {
	if w.current != nil && !w.current.rendered {
		w.current.revision++
	}
	if w.current != nil && (!w.seen || !w.current.Active()) {
		w.Cancel()
	}
}

func (w *ModelSelectionWindow) Cancel() {
	if s := w.current; s != nil {
		err := s.ctx.Err()
		if err == nil {
			err = context.Canceled
		}
		s.finish(ModelSelectionResult{Err: err})
		w.current = nil
	}
}

// TrackModelSelection is called on every pass while an overlay is open.
// The window and the open flag identify its owner. Owner further distinguishes
// drafts that reuse the same control. Nil means no open window-owned picker.
func TrackModelSelection(c *ui.Context, open *bool, r ModelSelectionRequest) *ModelSelection {
	if c == nil || open == nil || !*open {
		return nil
	}
	w := *selectionWindow(c)
	if w == nil {
		return nil
	}
	if s := w.current; s != nil {
		if s.open == open {
			if s.request.Owner != r.Owner || !s.Active() {
				w.Cancel()
				return nil
			}
			w.seen = true
			if r.Anchor != (ui.Rect{}) {
				s.request.Anchor = r.Anchor
			}
			return s
		}
		w.Cancel()
	}
	if r.Context == nil {
		r.Context = context.Background()
	}
	if r.Context.Err() != nil {
		*open = false
		return nil
	}
	if r.Hooks == nil {
		r.Hooks = w.hooks
	}
	r.Kinds = slices.Clone(r.Kinds)
	ctx, cancel := context.WithCancel(r.Context)
	s := &ModelSelection{request: r, open: open, ctx: ctx, cancel: cancel}
	if r.Hooks != nil && r.Hooks.selectionEpoch != nil {
		s.epoch = r.Hooks.selectionEpoch
		s.generation = s.epoch()
	}
	w.current, w.seen = s, true
	return s
}

// SetSelectionEpoch invalidates open selections on an account transition.
// The callback should only read local state.
func (h *ModelPickerHooks) SetSelectionEpoch(epoch func() uint64) { h.selectionEpoch = epoch }
