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
	request     ModelSelectionRequest
	open        *bool
	ctx         context.Context
	cancel      context.CancelFunc
	epoch       func() uint64
	generation  uint64
	revision    uint64
	mounts      int
	result      ModelSelectionResult
	done        bool
	window      *ModelSelectionWindow
	onFinish    func()
	stopContext func() bool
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
	if s.stopContext != nil {
		s.stopContext()
	}
	s.cancel()
	if s.window.current == s {
		s.window.current = nil
	}
	if s.onFinish != nil {
		s.onFinish()
		s.onFinish = nil
	}
}

// ModelSelectionWindow owns at most one active model picker across the
// window's overlays, dialogs and composers.
type ModelSelectionWindow struct {
	Renderer    ModelPickerRenderer
	current     *ModelSelection
	page, draft string
	hooks       *ModelPickerHooks
}

// Bound by the window root, not by individual popovers. Retained pickers
// register once on mount and retire when their branch is disposed.
var modelWindows = make(map[*ui.Context]*ModelSelectionWindow)

func currentModelWindow(c *ui.Context) *ModelSelectionWindow { return modelWindows[c] }

func (w *ModelSelectionWindow) BeginFrame(c *ui.Context, page, draft string, hooks *ModelPickerHooks) {
	if previous := modelWindows[c]; previous != w {
		if previous != nil {
			previous.Cancel()
		}
		modelWindows[c] = w
		ui.OnCleanup(func() {
			if modelWindows[c] == w {
				delete(modelWindows, c)
				w.Cancel()
			}
		})
	}
	if w.current != nil && (w.page != page || w.draft != draft || !w.current.Active()) {
		w.Cancel()
	}
	w.page, w.draft, w.hooks = page, draft, hooks
}

func (w *ModelSelectionWindow) FinishFrame() {
	if w.current != nil && !w.current.Active() {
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
	}
}

// TrackModelSelection registers a mounted overlay with its window. A nested
// picker may reuse the original open flag without acquiring another ticket.
func TrackModelSelection(c *ui.Context, open *bool, r ModelSelectionRequest) *ModelSelection {
	if c == nil || open == nil || !*open {
		return nil
	}
	w := currentModelWindow(c)
	if w == nil {
		return nil
	}
	if s := w.current; s != nil {
		if s.open == open {
			if s.request.Owner != r.Owner || !s.Active() {
				w.Cancel()
				return nil
			}
			if r.Anchor != (ui.Rect{}) {
				s.request.Anchor = r.Anchor
			}
			return s.retain()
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
	s.window, w.current = w, s
	if r.Context.Done() != nil {
		s.stopContext = context.AfterFunc(r.Context, func() {
			c.Post(func() {
				if w.current == s {
					w.Cancel()
				}
			})
		})
	}
	return s.retain()
}

// MyGo mounts a replacement branch before releasing the old one. A toolbar
// refresh can therefore transfer a live ticket to a new anchor. Only disposal
// of its last binding dismisses the picker; explicit cancellation is immediate.
func (s *ModelSelection) retain() *ModelSelection {
	s.mounts++
	ui.OnCleanup(func() {
		s.mounts--
		if s.mounts == 0 && s.window.current == s {
			s.window.Cancel()
		}
	})
	return s
}

// SetSelectionEpoch invalidates open selections on an account transition.
// The callback should only read local state.
func (h *ModelPickerHooks) SetSelectionEpoch(epoch func() uint64) { h.selectionEpoch = epoch }
