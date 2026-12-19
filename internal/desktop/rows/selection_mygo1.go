//go:build mygo1

package rows

import (
	"iter"
	"maps"
)

// Selection holds chosen row keys. Its zero value is empty; callers supply
// the display order and decide when to discard keys that are no longer shown.
type Selection[K comparable] struct {
	keys map[K]struct{}
}

func (s *Selection[K]) Has(key K) bool {
	_, ok := s.keys[key]
	return ok
}

func (s *Selection[K]) Len() int { return len(s.keys) }

func (s *Selection[K]) Add(key K) {
	if s.keys == nil {
		s.keys = make(map[K]struct{})
	}
	s.keys[key] = struct{}{}
}

func (s *Selection[K]) Remove(key K) { delete(s.keys, key) }
func (s *Selection[K]) Clear()       { clear(s.keys) }

// All yields keys in no particular order. Removing the current key is safe.
func (s *Selection[K]) All() iter.Seq[K] { return maps.Keys(s.keys) }
