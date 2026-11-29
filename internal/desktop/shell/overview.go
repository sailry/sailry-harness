package shell

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The overview takes one of three places by the pane's width, as a chat
// app's side card does:
//   - below overviewPairMin it is the header's popover, and the transcript
//     stays centered in the whole pane;
//   - from overviewPairMin the transcript and the card sit side by side,
//     centered together as one group; the transcript gives up width for
//     the card, down to overviewContentMin, before the card folds away;
//   - from overviewSideMin the transcript is centered in the pane and the
//     card has the pane's right margin to itself.
const (
	overviewSide       = composer.OverviewWidth + 2*overviewCardInset + 8
	overviewContentMin = 640
	overviewPairMin    = overviewContentMin + overviewSide
	overviewPairFull   = theme.ContentWidth + overviewSide
	overviewSideMin    = theme.ContentWidth + 2*overviewSide
)

func (a *App) overviewDocked(o *composer.Overview) bool {
	return a.panes.Displayed() == nil && a.mainLayoutWidth >= overviewPairMin && composer.OverviewCardShown(o)
}

// overviewPlace is where a docked card goes in a pane w wide: aside, the
// room the transcript keeps clear at its end so it centers beside the card,
// and right, the card's distance from the pane's end.
func overviewPlace(w float32) (aside, right float32) {
	right = overviewCardInset + 8
	if w >= overviewSideMin {
		return 0, right
	}
	// Side by side: the transcript's column and the card's band centered
	// as a group, the transcript centering in what the band leaves. Below
	// overviewPairFull the band sits at the pane's end and the transcript
	// narrows to what is left.
	margin := max(0, (w-overviewPairFull)/2)
	return overviewSide, margin + right
}

// overviewCardInset is the floating card's distance from the pane's top and
// end; overviewCardMax its greatest height, past which it scrolls within.
const (
	overviewCardInset = 12
	overviewCardMax   = 520
)

// conversationOverview is cv's overview with what its transcript tells:
// the current turn's status and elapsed time, and the files its turns
// changed, which act reviews.
func (a *App) conversationOverview(c *ui.Context, cv *preview.Conversation, act ConversationActions) *composer.Overview {
	o := a.sessionOverview(c, cv)
	if !o.Session && !a.sampled() {
		return o
	}
	if t := currentTurn(cv.Turns); t != nil {
		o.Turn, o.Status, o.Elapsed = true, t.Reply.Status, t.Reply.Elapsed
	}
	o.Changes = changedFiles(cv.Turns)
	if act != nil {
		o.OpenChange = act.Review
	}
	return o
}

// currentTurn is the turn running, else the last that started; nil for
// none. A compaction and a queued message are not turns of their own here.
func currentTurn(turns []conversation.Turn) *conversation.Turn {
	var last *conversation.Turn
	for i := len(turns) - 1; i >= 0; i-- {
		t := &turns[i]
		if t.Compaction != nil || t.Reply.Status == conversation.Queued {
			continue
		}
		if t.Reply.Status.Active() {
			return t
		}
		if last == nil {
			last = t
		}
	}
	return last
}

// changedFiles are the files the turns changed and did not undo, each once
// in the order first changed: the lines of every turn's change summed, and
// the last turn that changed it.
func changedFiles(turns []conversation.Turn) []composer.OverviewChange {
	var out []composer.OverviewChange
	at := map[string]int{}
	for _, t := range turns {
		ch := t.Reply.Changes
		if ch == nil || ch.Undone[""] {
			continue
		}
		for _, f := range ch.Files {
			if ch.Undone[f.Path] {
				continue
			}
			i, seen := at[f.Path]
			if !seen {
				i = len(out)
				at[f.Path] = i
				out = append(out, composer.OverviewChange{Path: f.Path})
			}
			out[i].Turn = t.ID
			out[i].Added += f.Added
			out[i].Removed += f.Removed
		}
	}
	return out
}
