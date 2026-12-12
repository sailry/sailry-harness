package live

import (
	"slices"
	"testing"

	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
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
