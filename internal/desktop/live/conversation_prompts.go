package live

import (
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// starterLimit is how many starters an empty conversation shows when its
// mount offers more, pinned ones aside.
const starterLimit = 3

// pickStarters keeps prompts as they are up to starterLimit. Beyond it, every
// pinned prompt shows first, in order, and the unpinned ones that seed
// selects fill the rest, in their own order.
func pickStarters(prompts []view.ConversationPrompt, seed uint64) []view.ConversationPrompt {
	if len(prompts) <= starterLimit {
		return prompts
	}
	var pinned, others []view.ConversationPrompt
	for _, prompt := range prompts {
		if prompt.Pinned {
			pinned = append(pinned, prompt)
		} else {
			others = append(others, prompt)
		}
	}
	room := max(starterLimit-len(pinned), 0)
	if room >= len(others) {
		return append(pinned, others...)
	}
	chosen := rand.New(rand.NewPCG(seed, seed)).Perm(len(others))[:room]
	slices.Sort(chosen)
	for _, index := range chosen {
		pinned = append(pinned, others[index])
	}
	return pinned
}

// latestFollowUps returns the suggestions of the conversation's latest run,
// with its turn, while that run is a completed task. Guidance a turn joined
// belongs to that turn.
func latestFollowUps(runs []protocol.ConversationRun) ([]string, string) {
	var latest *protocol.ConversationRun
	for i := range runs {
		if runs[i].Joined == nil && (latest == nil || runs[i].Sequence > latest.Sequence) {
			latest = &runs[i]
		}
	}
	if latest == nil || latest.Kind != protocol.ConversationRunKindTask || latest.Status != protocol.ConversationStatusCompleted || len(latest.Suggestions) == 0 {
		return nil, ""
	}
	return slices.Clone(latest.Suggestions), latest.Turn.String()
}

// followUpsShown reports whether the composer offers the latest reply's
// follow-ups: that reply ends the transcript, nothing runs, is queued or
// being sent, and the editor is empty.
func followUpsShown(cv *viewmodel.Conversation, comp *composer.State, ctx *composer.Context, sending bool) bool {
	if len(cv.FollowUps) == 0 || len(cv.Turns) == 0 || sending || ctx.Readonly || ctx.Child || ctx.Outgoing != nil || len(ctx.Queue) > 0 || cv.Running() {
		return false
	}
	if strings.TrimSpace(comp.Draft) != "" || len(comp.Attachments) > 0 {
		return false
	}
	last := cv.Turns[len(cv.Turns)-1]
	return last.ID == cv.FollowUpTurn && last.Reply.Status == conversation.Completed
}

// followUpSlot draws the follow-ups over the composer as the starters'
// capsules; choosing one fills the editor and never sends.
func (r *Runtime) followUpSlot(cv *viewmodel.Conversation, comp *composer.State, ctx *composer.Context) func(*ui.Context) {
	if !r.suggestionsEnabled() {
		return nil
	}
	sending := r.composerOutgoing[cv.ID] != nil || r.composerTrayOutgoing[cv.ID] != nil || r.draftSubmitted(cv)
	if !followUpsShown(cv, comp, ctx, sending) {
		return nil
	}
	prompts := make([]view.ConversationPrompt, len(cv.FollowUps))
	for i, text := range cv.FollowUps {
		prompts[i] = view.ConversationPrompt{Label: text}
	}
	return func(c *ui.Context) {
		promptCapsules(c, prompts, func(text string) {
			if comp.FillPrompt(text) {
				r.wake()
			}
		})
	}
}
