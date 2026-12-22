package conversation

import (
	"fmt"
	"slices"
)

// Consumed guidance is part of the same virtual row as the live answer.
// Snapshot its boundaries and controls, not the host's mutable input arrays.
type guidanceSnapshot []projectedSegment

type projectedSegment struct {
	from         int
	workKey      string
	open, chosen bool
	inputs       []Input
	expanded     []bool
}

func (p *guidanceSnapshot) capture(m *sessionMount, t *Turn) bool {
	if len(t.Segments) == 0 {
		return true
	}
	if len(t.Segments) > maxProjectedItems {
		return false
	}
	*p = make(guidanceSnapshot, len(t.Segments))
	for i, seg := range t.Segments {
		part := &(*p)[i]
		part.from = seg.From
		part.workKey = fmt.Sprintf("work-%s-segment-%d", t.ID, i)
		part.open, part.chosen = m.state.work[part.workKey]
		part.inputs = slices.Clone(seg.Inputs)
		for j := range part.inputs {
			in := &part.inputs[j]
			if in.ExternalSender != nil || in.Origin != nil || len(m.state.turnReferences(m.id, m.session, in.ID)) != 0 {
				return false
			}
			in.Images, in.Files = slices.Clone(in.Images), slices.Clone(in.Files)
			part.expanded = append(part.expanded, m.state.opened("user-more-"+in.ID))
		}
	}
	return true
}

func (p guidanceSnapshot) matches(m *sessionMount, t *Turn) bool {
	if len(p) != len(t.Segments) {
		return false
	}
	for i, part := range p {
		seg := t.Segments[i]
		open, chosen := m.state.work[part.workKey]
		if part.from != seg.From || len(part.inputs) != len(seg.Inputs) || open != part.open || chosen != part.chosen {
			return false
		}
		for j, in := range seg.Inputs {
			old := part.inputs[j]
			if in.ID != old.ID || in.User != old.User || in.Sent != old.Sent || in.ExternalSender != nil || in.Origin != nil || !slices.Equal(in.Images, old.Images) || !slices.Equal(in.Files, old.Files) || len(m.state.turnReferences(m.id, m.session, in.ID)) != 0 || m.state.opened("user-more-"+in.ID) != part.expanded[j] {
				return false
			}
		}
	}
	return true
}
