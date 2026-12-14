package botdesktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// One slot per sorted contact. The catalog drops these on a node switch.
// Rows handed to the shell are immutable; an open menu can still own them.
type sidebarRowCache []sidebarContactRow

type sidebarContactRow struct {
	input    sidebarContactInput
	sessions []sidebarSessionInput
	row      shell.SidebarSectionRow
}

type sidebarContactInput struct {
	node                                           protocol.NodeID
	key, id, kind, name, locale                    string
	selected, pinned, builtin, connected, editable bool
	active                                         protocol.SessionID
	order                                          int
	dialog                                         *channelDialogState
}

// Compare the values actually read by rendering, sorting and actions. Live
// activity and asynchronously supplied previews can change without a new
// session revision. Never keep a snapshot or a run pointer in a menu.
type sidebarSessionInput struct {
	id                         protocol.SessionID
	revision, created          uint64
	title, preview             string
	attention                  protocol.ActivityAttention
	updated                    int64
	archived, running, waiting bool
}

func (p *controller) sidebarSession(s *viewapi.Session) sidebarSessionInput {
	in := sidebarSessionInput{
		id: s.ID, revision: s.Revision, created: s.CreationOrder, archived: s.Archived,
		title: s.Activity.Title, preview: p.sessionPreviews[s.ID].text,
		attention: s.Activity.Attention, waiting: s.Activity.Waiting != nil,
		updated: sessionLastActivity(*s),
	}
	if run := s.Activity.Run; run != nil {
		switch run.Status {
		case protocol.ConversationStatusRunning, protocol.ConversationStatusStopping, protocol.ConversationStatusQueued:
			in.running = true
		}
	}
	return in
}

func (p *controller) sidebarRowChanged(cache *sidebarContactRow, in sidebarContactInput, sessions []viewapi.Session) bool {
	changed := cache.input != in || len(cache.sessions) != len(sessions)
	if len(cache.sessions) != len(sessions) {
		cache.sessions = make([]sidebarSessionInput, len(sessions))
	}
	for i := range sessions {
		next := p.sidebarSession(&sessions[i])
		if cache.sessions[i] != next {
			cache.sessions[i] = next
			changed = true
		}
	}
	cache.input = in
	return changed
}
