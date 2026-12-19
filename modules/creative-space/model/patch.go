package model

import (
	"errors"
	"slices"
)

// CanvasPatch edits a known revision. Each ordered collection can have at most
// one contiguous splice, so there are no overlapping edits or ordering rules.
type CanvasPatch struct {
	Name  *string       `json:"name,omitempty"`
	Nodes *Splice[Node] `json:"nodes,omitempty"`
	Edges *Splice[Edge] `json:"edges,omitempty"`
}

type Splice[T comparable] struct {
	At     int `json:"at"`
	Remove int `json:"remove"`
	Insert []T `json:"insert,omitempty"`
}

// PatchRequest converts a full desktop save against its unmodified, confirmed
// base. Other requests (including creates) retain their original semantics.
func PatchRequest(req Request, base Canvas) Request {
	if req.Action != "save" || req.Canvas == nil || req.Patch != nil || req.Expected == 0 || req.Expected != base.Revision || req.Canvas.ID != base.ID || (req.CanvasID != "" && req.CanvasID != base.ID) {
		return req
	}
	next := req.Canvas
	patch := &CanvasPatch{Nodes: diff(base.Nodes, next.Nodes), Edges: diff(base.Edges, next.Edges)}
	if base.Name != next.Name {
		name := next.Name
		patch.Name = &name
	}
	if patch.Name == nil && patch.Nodes == nil && patch.Edges == nil {
		return req
	}
	req.CanvasID, req.Canvas, req.Patch = base.ID, nil, patch
	return req
}

func diff[T comparable](before, after []T) *Splice[T] {
	start := 0
	for start < len(before) && start < len(after) && before[start] == after[start] {
		start++
	}
	left, right := len(before), len(after)
	if start == left && start == right {
		return nil
	}
	for left > start && right > start && before[left-1] == after[right-1] {
		left--
		right--
	}
	return &Splice[T]{At: start, Remove: left - start, Insert: slices.Clone(after[start:right])}
}

func (s *Splice[T]) apply(base []T) ([]T, error) {
	if s == nil {
		return base, nil
	}
	if s.At < 0 || s.At > len(base) || s.Remove < 0 || s.Remove > len(base)-s.At || (s.Remove == 0 && len(s.Insert) == 0) {
		return nil, errors.New("invalid canvas splice")
	}
	return slices.Replace(base, s.At, s.At+s.Remove, s.Insert...), nil
}

// Apply returns a detached candidate. The writer must check the base revision
// first and validate the final document, including its new revision, as usual.
func (p CanvasPatch) Apply(base Canvas) (Canvas, error) {
	if p.Name == nil && p.Nodes == nil && p.Edges == nil {
		return Canvas{}, errors.New("empty canvas patch")
	}
	c := base.Clone()
	if p.Name != nil {
		c.Name = *p.Name
	}
	var err error
	if c.Nodes, err = p.Nodes.apply(c.Nodes); err != nil {
		return Canvas{}, err
	}
	if c.Edges, err = p.Edges.apply(c.Edges); err != nil {
		return Canvas{}, err
	}
	return c, nil
}
