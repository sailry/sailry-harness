package live

import (
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPickStarters(t *testing.T) {
	t.Parallel()
	labels := func(prompts []view.ConversationPrompt) []string {
		out := make([]string, len(prompts))
		for i, prompt := range prompts {
			out[i] = prompt.Label
		}
		return out
	}
	few := []view.ConversationPrompt{{Label: "A"}, {Label: "B", Pinned: true}, {Label: "C"}}
	if got := labels(pickStarters(few, 7)); !slices.Equal(got, []string{"A", "B", "C"}) {
		t.Fatalf("three starters became %q", got)
	}
	many := []view.ConversationPrompt{{Label: "A"}, {Label: "P1", Pinned: true}, {Label: "B"}, {Label: "C"}, {Label: "P2", Pinned: true}, {Label: "D"}, {Label: "E"}}
	seen := map[string]bool{}
	for seed := range uint64(64) {
		got := labels(pickStarters(many, seed))
		if len(got) != 3 || got[0] != "P1" || got[1] != "P2" {
			t.Fatalf("seed %d chose %q, want both pinned starters first and three in all", seed, got)
		}
		if !slices.Equal(got, labels(pickStarters(many, seed))) {
			t.Fatalf("seed %d chose differently twice", seed)
		}
		seen[got[2]] = true
	}
	if len(seen) < 2 {
		t.Fatalf("64 seeds always chose %v", seen)
	}
	pinned := []view.ConversationPrompt{{Label: "A"}, {Label: "P1", Pinned: true}, {Label: "P2", Pinned: true}, {Label: "P3", Pinned: true}, {Label: "P4", Pinned: true}}
	if got := labels(pickStarters(pinned, 1)); !slices.Equal(got, []string{"P1", "P2", "P3", "P4"}) {
		t.Fatalf("four pinned starters became %q", got)
	}
	unpinned := []view.ConversationPrompt{{Label: "A"}, {Label: "B"}, {Label: "C"}, {Label: "D"}, {Label: "E"}}
	for seed := range uint64(16) {
		got := labels(pickStarters(unpinned, seed))
		if len(got) != 3 || !slices.IsSortedFunc(got, func(a, b string) int { return slices.Index(labels(unpinned), a) - slices.Index(labels(unpinned), b) }) {
			t.Fatalf("seed %d chose %q, want three in their given order", seed, got)
		}
	}

	mounted := &windowDockedConversation{}
	first := labels(mounted.starters("draft/native/1", many))
	seed := mounted.starterSeed
	for range 8 {
		if got := labels(mounted.starters("draft/native/1", many)); !slices.Equal(got, first) || mounted.starterSeed != seed {
			t.Fatalf("the same draft chose %q after %q", got, first)
		}
	}
	mounted.starters("draft/native/2", many)
	if mounted.starterFor != "draft/native/2" {
		t.Fatal("a new draft kept the previous choice")
	}
}

func TestLatestFollowUps(t *testing.T) {
	t.Parallel()
	completed := func(sequence uint64, suggestions ...string) protocol.ConversationRun {
		run := protocol.DefaultConversationRun()
		run.Turn, run.Sequence, run.Kind, run.Status, run.Suggestions = protocol.NewTurnID(), sequence, protocol.ConversationRunKindTask, protocol.ConversationStatusCompleted, suggestions
		return run
	}
	older, latest := completed(1, "Old"), completed(2, "Next", "Other")
	if got, turn := latestFollowUps([]protocol.ConversationRun{latest, older}); !slices.Equal(got, []string{"Next", "Other"}) || turn != latest.Turn.String() {
		t.Fatalf("latest follow-ups = %q of %s", got, turn)
	}
	joined := completed(3)
	joined.Joined = &latest.Turn
	if got, _ := latestFollowUps([]protocol.ConversationRun{older, latest, joined}); !slices.Equal(got, []string{"Next", "Other"}) {
		t.Fatalf("guidance the turn joined hid its follow-ups: %q", got)
	}
	running := completed(3)
	running.Status = protocol.ConversationStatusRunning
	compaction := completed(3)
	compaction.Kind = protocol.ConversationRunKindCompaction
	for name, newer := range map[string]protocol.ConversationRun{"running": running, "compaction": compaction, "without suggestions": completed(3)} {
		if got, turn := latestFollowUps([]protocol.ConversationRun{older, latest, newer}); got != nil || turn != "" {
			t.Errorf("a newer %s run left %q of %s", name, got, turn)
		}
	}
}

func TestFollowUpsShown(t *testing.T) {
	t.Parallel()
	conversationWith := func() (*viewmodel.Conversation, *composer.State, *composer.Context) {
		cv := &viewmodel.Conversation{ID: "session", FollowUps: []string{"Next"}, FollowUpTurn: "latest", Turns: []conversation.Turn{
			{ID: "earlier", Reply: conversation.Reply{Status: conversation.Completed}},
			{ID: "latest", Reply: conversation.Reply{Status: conversation.Completed}},
		}}
		return cv, &composer.State{}, &composer.Context{}
	}
	if cv, comp, ctx := conversationWith(); !followUpsShown(cv, comp, ctx, false) {
		t.Fatal("an idle conversation with an empty editor hides its follow-ups")
	}
	for _, row := range []struct {
		name    string
		sending bool
		change  func(*viewmodel.Conversation, *composer.State, *composer.Context)
	}{
		{"typing", false, func(_ *viewmodel.Conversation, comp *composer.State, _ *composer.Context) { comp.Draft = "Wh" }},
		{"an attachment", false, func(_ *viewmodel.Conversation, comp *composer.State, _ *composer.Context) {
			comp.Attachments = []*composer.Attachment{{}}
		}},
		{"sending", true, func(*viewmodel.Conversation, *composer.State, *composer.Context) {}},
		{"an outgoing queue message", false, func(_ *viewmodel.Conversation, _ *composer.State, ctx *composer.Context) {
			ctx.Outgoing = &composer.Queued{}
		}},
		{"a queued message", false, func(_ *viewmodel.Conversation, _ *composer.State, ctx *composer.Context) {
			ctx.Queue = []composer.Queued{{}}
		}},
		{"a running reply", false, func(cv *viewmodel.Conversation, _ *composer.State, _ *composer.Context) {
			cv.Turns = append(cv.Turns, conversation.Turn{ID: "new", Reply: conversation.Reply{Status: conversation.Running}})
		}},
		{"a newer turn", false, func(cv *viewmodel.Conversation, _ *composer.State, _ *composer.Context) {
			cv.Turns = append(cv.Turns, conversation.Turn{ID: "new", Reply: conversation.Reply{Status: conversation.Completed}})
		}},
		{"a failed reply", false, func(cv *viewmodel.Conversation, _ *composer.State, _ *composer.Context) {
			cv.Turns[1].Reply.Status = conversation.Failed
		}},
		{"a read-only composer", false, func(_ *viewmodel.Conversation, _ *composer.State, ctx *composer.Context) { ctx.Readonly = true }},
		{"no suggestions", false, func(cv *viewmodel.Conversation, _ *composer.State, _ *composer.Context) { cv.FollowUps = nil }},
	} {
		cv, comp, ctx := conversationWith()
		row.change(cv, comp, ctx)
		if followUpsShown(cv, comp, ctx, row.sending) {
			t.Errorf("follow-ups show with %s", row.name)
		}
	}

	r := &Runtime{}
	r.suggestionSettings.known = true
	r.suggestionSettings.model.Saved.Enabled = false
	cv, comp, ctx := conversationWith()
	if r.suggestionsEnabled() {
		t.Fatal("suggestionsEnabled() returned true when saved setting is disabled")
	}
	if slot := r.followUpSlot(cv, comp, ctx); slot != nil {
		t.Fatal("followUpSlot returned a slot while suggestions are disabled")
	}
}
