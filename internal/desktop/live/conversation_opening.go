package live

import (
	"context"
	"time"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func openingPending(state client.ConversationState) bool {
	return state.Loading && !state.Connected && !state.Removed && state.Err == nil
}

// An opening read may race the real snapshot. Never queue it on the transcript
// lane: a stalled transport must not delay the live publication or other tabs.
func (r *Runtime) readOpeningPreview(ctx context.Context, id protocol.SessionID) <-chan protocol.ConversationPage {
	result := make(chan protocol.ConversationPage, 1)
	r.observe(func() {
		read, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		page, err := r.controller.ReadOpeningPreview(read, id)
		if err == nil && read.Err() == nil {
			result <- page
		}
	})
	return result
}

func openingPresentation(id protocol.SessionID, state client.ConversationState, page protocol.ConversationPage, language string) *preparedConversation {
	// Only the rows are provisional. Keep the underlying controller and action
	// state empty and unsynchronized until the real snapshot is delivered.
	p := &preparedConversation{state: state, language: language, preview: true, view: viewmodel.Conversation{ID: id.String()}}
	state.Snapshot.Page = page
	state.Loading = false
	p.view.Turns, p.view.Session, _, _, _ = projectTranscript(state, language)
	return p
}
