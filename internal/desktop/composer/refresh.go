package composer

import "github.com/egoist/mygo/ui"

// Part identifies a projection of a mounted composer, not a window or page.
type Part uint8

const (
	DraftPart Part = iota
	AttachmentsPart
	ToolbarPart
	LocationPart
	QueuePart
	NoticePart
	ActivityPart
	ReferencesPart
	InteractionPart
	RunPart
	AttachmentProgressPart
	VoiceLevelsPart
	VoiceCaptionPart
	PickerCatalogPart // Only open model and reference pickers observe feed catalog updates.
	stopPart
	partCount
)

// Refresh publishes edits made by a host to State or its mounted Context on
// the UI thread. Pass the parts changed together; omitting parts synchronizes
// all projections. The draft's native editor is never replaced by a refresh.
func (s *State) Refresh(parts ...Part) {
	if len(parts) == 0 {
		for _, v := range s.parts {
			if v != nil {
				v.Set(v.Peek() + 1)
			}
		}
		return
	}
	for _, part := range parts {
		if v := s.parts[part]; v != nil {
			v.Set(v.Peek() + 1)
		}
	}
}

func (s *State) observe(part Part) uint64 {
	if s.parts[part] == nil {
		s.parts[part] = ui.NewSignal(uint64(0))
	}
	return s.parts[part].Get()
}
