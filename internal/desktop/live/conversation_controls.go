package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// projectControls marks what the transcript's message actions can do this
// frame, and the message edited in its bubble. An edit whose turn left the
// history ends.
func (r *Runtime) projectControls(c *ui.Context, cv *viewmodel.Conversation, comp *composer.State) {
	if r.conversationPresentations[cv].preview {
		comp.SyncStopPreview()
		cv.Session.ReadOnly = true
		for i := range cv.Turns {
			cv.Turns[i].Editing = nil
			cv.Turns[i].Controls = conversation.Controls{ReadOnly: true, NoEdit: true, NoFork: true, NoRewind: true, NoWorktree: true, HideWorktree: true, NoExport: true}
		}
		return
	}
	if cv.Running() {
		last := &cv.Turns[len(cv.Turns)-1]
		comp.SyncStopTarget(last.ID, last.Reply.Status == conversation.Stopping)
	} else {
		comp.SyncStopTarget("", false)
	}
	x := &conversationActions{r: r, c: c, cv: cv, comp: comp}
	session, ok := r.session(cv.ID)
	cv.Session.ReadOnly = !ok || delegated(session)
	edit, editing := r.conversationEdits[cv.ID]
	controls := x.pageControls()
	unassembled := r.localRuntime().worktreeActions.ForkTurn == nil
	shown := false
	connected := r.controller.Connected()
	for i := range cv.Turns {
		turn := &cv.Turns[i]
		turn.Editing = nil
		id, err := protocol.ParseTurnID(turn.ID)
		if err != nil {
			turn.Controls = conversation.Controls{ReadOnly: cv.Session.ReadOnly, NoEdit: true, NoFork: true, NoRewind: true, NoWorktree: true, HideWorktree: unassembled}
			continue
		}
		turn.Controls = controls(id)
		turn.Controls.NoExport = !connected
		turn.Controls.HideWorktree = unassembled
		if editing && edit.Turn == id {
			shown = true
			turn.Editing = &conversation.Editing{Text: edit.Input.Text, Pending: edit.pending}
		}
	}
	// A published document exports while its Node answers.
	for i := range cv.Turns {
		blocks := cv.Turns[i].Reply.Blocks
		for j := range blocks {
			files := blocks[j].Files
			for f := range files {
				files[f].Exportable = files[f].Document && connected
			}
		}
	}
	if editing && !shown && !edit.pending {
		delete(r.conversationEdits, cv.ID)
	}
}
