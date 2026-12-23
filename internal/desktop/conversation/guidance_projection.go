package conversation

import (
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/sailry/sailry-harness/internal/protocol"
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
	extras       []inputExtras
}

func (p *guidanceSnapshot) capture(m *sessionMount, t *Turn) bool {
	if len(t.Segments) > maxProjectedItems {
		return false
	}
	p.captureSegments(m, t)
	return true
}

// Published rows can retain all segments after their other dependencies
// have been captured. Provisional inputs use the bounded path above.
func (p *guidanceSnapshot) captureSegments(m *sessionMount, t *Turn) {
	if len(t.Segments) == 0 {
		return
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
			part.extras = append(part.extras, m.inputExtras(in.ID, in.ExternalSender, in.Origin, nil))
			in.ExternalSender, in.Origin = nil, nil
			in.Images, in.Files = slices.Clone(in.Images), slices.Clone(in.Files)
			part.expanded = append(part.expanded, m.state.opened("user-more-"+in.ID))
		}
	}
}

func (p guidanceSnapshot) matches(m *sessionMount, t *Turn) bool {
	return p.matchesInputs(m, t, true)
}

// Bound replies observe each segment's work disclosure independently.
func (p guidanceSnapshot) matchesInputs(m *sessionMount, t *Turn, includeWork bool) bool {
	if len(p) != len(t.Segments) {
		return false
	}
	for i, part := range p {
		seg := t.Segments[i]
		open, chosen := m.state.work[part.workKey]
		if part.from != seg.From || len(part.inputs) != len(seg.Inputs) || includeWork && (open != part.open || chosen != part.chosen) {
			return false
		}
		for j, in := range seg.Inputs {
			old := part.inputs[j]
			if in.ID != old.ID || in.User != old.User || in.Sent != old.Sent || !part.extras[j].matches(m, in.ID, in.ExternalSender, in.Origin, nil) || !slices.Equal(in.Images, old.Images) || !slices.Equal(in.Files, old.Files) || m.state.opened("user-more-"+in.ID) != part.expanded[j] {
				return false
			}
		}
	}
	return true
}

// Retain display metadata, never a command closure from an earlier page.
type referenceDisplay struct {
	id, label, kind string
	clickable       bool
}

func referenceAppearance(ref Reference) referenceDisplay {
	return referenceDisplay{ref.ID, ref.Label, ref.TypeKey, ref.Open != nil}
}

type inputExtras struct {
	sender         *protocol.ConversationExternalSender
	origin, marker *Marker
	refs           []referenceDisplay
}

func snapshotMarker(marker *Marker) *Marker {
	if marker == nil {
		return nil
	}
	cp := *marker
	cp.Locales = maps.Clone(marker.Locales)
	return &cp
}

func (m *sessionMount) inputExtras(id string, sender *protocol.ConversationExternalSender, origin, marker *Marker) inputExtras {
	p := inputExtras{origin: snapshotMarker(origin), marker: snapshotMarker(marker)}
	if sender != nil {
		cp := *sender
		p.sender = &cp
	}
	for _, ref := range m.state.turnReferences(m.id, m.session, id) {
		p.refs = append(p.refs, referenceAppearance(ref))
	}
	return p
}

func (p inputExtras) matches(m *sessionMount, id string, sender *protocol.ConversationExternalSender, origin, marker *Marker) bool {
	if !reflect.DeepEqual(p.sender, sender) || !reflect.DeepEqual(p.origin, origin) || !reflect.DeepEqual(p.marker, marker) {
		return false
	}
	refs := m.state.turnReferences(m.id, m.session, id)
	if len(refs) != len(p.refs) {
		return false
	}
	for i, ref := range refs {
		if p.refs[i] != referenceAppearance(ref) {
			return false
		}
	}
	return true
}

// Resolve the action at click time. The index distinguishes repeated labels
// and IDs, and the display check rejects a press on a now-retired link.
func (s *State) inputReferences(session string, sess *Session, turn string) []Reference {
	refs := s.turnReferences(session, sess, turn)
	if len(refs) == 0 || s.cache == nil || s.cache.mount == nil {
		return refs
	}
	m := s.cache.mount
	out := slices.Clone(refs)
	for i, ref := range refs {
		if ref.Open == nil {
			continue
		}
		key := referenceAppearance(ref)
		out[i].Open = func() {
			if m.id != session {
				return
			}
			current := s.turnReferences(session, m.session, turn)
			if i < len(current) && referenceAppearance(current[i]) == key {
				current[i].Open()
			}
		}
	}
	return out
}
