//go:build mygo1

package mathview

import (
	"container/list"
	"context"
	"sync"

	"github.com/caelyreth/untie"
)

type formula struct {
	source string
	mode   untie.Mode
	size   float32
}

// Untie's own cache stores expressions, not layouts. Keep the finished boxes
// immutable so repeated paints and theme changes need no new layout.
type Renderer struct {
	engine *untie.Renderer
	limit  int
	mu     sync.Mutex
	recent list.List
	boxes  map[formula]*list.Element
}

type entry struct {
	key formula
	box *untie.Box
}

func New(fonts *untie.FontSet, entries int) (*Renderer, error) {
	engine, err := untie.NewRenderer(fonts, untie.RendererOptions{})
	if err != nil {
		return nil, err
	}
	return &Renderer{engine: engine, limit: entries, boxes: make(map[formula]*list.Element)}, nil
}

func (r *Renderer) layout(key formula) (*untie.Box, error) {
	r.mu.Lock()
	if hit := r.boxes[key]; hit != nil {
		r.recent.MoveToFront(hit)
		r.mu.Unlock()
		return hit.Value.(entry).box, nil
	}
	r.mu.Unlock()

	result, err := r.engine.Render(context.Background(), key.source, untie.RenderRequest{
		Mode:  key.mode,
		Style: untie.Style{Size: key.size, GenerateAlt: key.mode == untie.Display},
	})
	if err != nil {
		return nil, err
	}
	if r.limit > 0 {
		r.mu.Lock()
		if r.boxes[key] == nil {
			r.boxes[key] = r.recent.PushFront(entry{key, result.Box})
			if r.recent.Len() > r.limit {
				old := r.recent.Remove(r.recent.Back()).(entry)
				delete(r.boxes, old.key)
			}
		}
		r.mu.Unlock()
	}
	return result.Box, nil
}
